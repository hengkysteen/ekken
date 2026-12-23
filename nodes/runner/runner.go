package runner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"ekken/internal/features/workflow"
	"ekken/internal/features/workflow/node"
)

const (
	actionRun      = "run"
	modeParallel   = "parallel"
	modeSequential = "sequential"
)

type workflowRuntime interface {
	RunByID(id string) error
	RunByIDAndWait(ctx context.Context, id string) (map[string]any, error)
}

var (
	runtimeMu       sync.RWMutex
	overrideRuntime workflowRuntime
)

func getRuntime() workflowRuntime {
	runtimeMu.RLock()
	rt := overrideRuntime
	runtimeMu.RUnlock()
	if rt != nil {
		return rt
	}
	if def := workflow.DefaultRuntime(); def != nil {
		return def
	}
	return nil
}

type RunnerNode struct {
	Action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "runner",
				Tags:        []string{"System"},
				Label:       "Runner",
				Icon:        "https://api.iconify.design/mdi/play-network-outline.svg",
				Description: "Run one or more workflows sequentially or in parallel.",
			},
			DefaultAction: actionRun,
			Actions: []node.Action{
				{
					Type:        actionRun,
					Label:       "Run",
					Description: "Execute one or more workflows by ID",
					HasResponse: true,
					ResponseVisibleIf: map[string]any{
						"field":  "wait_for_completion",
						"values": []any{true},
					},
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{
							Key:      "workflow_ids",
							Aliases:  []string{"workflow_id"},
							Type:     "array",
							Required: true,
							Label:    "Workflows",
						},
						{
							Key:      "wait_for_completion",
							Type:     "boolean",
							Required: false,
							Default:  true,
							Label:    "Wait for Completion",
						},
						{
							Key:      "mode",
							Type:     "string",
							Required: false,
							Default:  modeParallel,
							Label:    "Execution Mode",
							Options: []map[string]string{
								{"label": "Parallel", "value": modeParallel},
								{"label": "Sequential", "value": modeSequential},
							},
						},
						{
							Key:      "fail_fast",
							Type:     "boolean",
							Required: false,
							Default:  false,
							Label:    "Fail Fast",
						},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{
								Key:       "workflow_ids",
								Component: "select",
								Flex:      24,
								Options: map[string]any{
									"placeholder":  "Select one or more target workflows",
									"helper":       "Select other workflows to run (cannot invoke current workflow; supports {{ variable }})",
									"multiple":     true,
									"filterable":   true,
									"clearable":    true,
									"allow_create": true,
									"remote_select": map[string]any{
										"endpoint": "/api/runner/workflows",
										"method":   "GET",
										"params": map[string]any{
											"exclude": "$workflow_id",
										},
									},
								},
							},
						},
						{
							{
								Key:       "wait_for_completion",
								Component: "switch",
								Flex:      9,
								Options: map[string]any{
									"helper": "ON: wait for selected workflows and return structured per-workflow results. OFF: fire-and-forget all selected workflows without waiting or returning responses.",
								},
							},
							{
								Key:       "mode",
								Component: "select",
								Flex:      9,
								Options: map[string]any{
									"placeholder": "Select mode",
									"helper":      "Parallel runs all selected workflows concurrently; Sequential runs them in order.",
									"visible_if": []map[string]any{
										{"field": "wait_for_completion", "values": []any{true}},
										{"field": "workflow_ids", "min_length": 2},
									},
								},
							},
							{
								Key:       "fail_fast",
								Component: "switch",
								Flex:      6,
								Options: map[string]any{
									"helper": "ON: stop/cancel remaining workflows immediately on first error. OFF: finish all workflows and report all results and errors.",
									"visible_if": []map[string]any{
										{"field": "wait_for_completion", "values": []any{true}},
										{"field": "workflow_ids", "min_length": 2},
									},
								},
							},
						},
						{
							{
								Key:       "child_outputs",
								Component: "remote_groups",
								Flex:      24,
								Options: map[string]any{
									"label":          "Child Workflow Outputs",
									"helper":         "Response variables from nodes inside the selected workflows. Select any expression to use in downstream nodes.",
									"endpoint":       "/api/runner/workflows/outputs",
									"depend_field":   "workflow_ids",
									"query_param":    "ids",
									"value_template": "{{ $response_var.results.$group_id.data.$value }}",
									"loading_text":   "Loading workflow nodes...",
									"empty_text":     "No nodes with response_var in this workflow.",
									"visible_if": []map[string]any{
										{"field": "wait_for_completion", "values": []any{true}},
										{"field": "workflow_ids", "min_length": 1},
									},
								},
							},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &RunnerNode{Action: action}
		},
	})
}

func (n *RunnerNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	action := n.Action.Type
	if action == "" {
		action = actionRun
	}

	switch action {
	case actionRun:
		return n.executeRun(ctx)
	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown action: %s", action)
	}
}

func (n *RunnerNode) executeRun(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	var vars map[string]any
	currentWorkflowID := ""
	if ctx != nil {
		vars = ctx.Variables
		currentWorkflowID = strings.TrimSpace(ctx.WorkflowID)
	}

	targetIDs, err := resolveTargetWorkflowIDs(n.Action, vars, currentWorkflowID)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	rt := getRuntime()
	if rt == nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("workflow runtime is not initialized")
	}

	waitForCompletion := boolField(n.Action, "wait_for_completion", true)
	if !waitForCompletion {
		return n.executeFireAndForget(ctx, rt, targetIDs)
	}

	mode := strings.ToLower(strings.TrimSpace(stringField(n.Action, "mode", modeParallel)))
	if mode == "" {
		mode = modeParallel
	}
	if mode != modeParallel && mode != modeSequential {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("invalid execution mode %q: expected %q or %q", mode, modeParallel, modeSequential)
	}

	failFast := boolField(n.Action, "fail_fast", false)
	if mode == modeSequential {
		return n.executeSequential(ctx, rt, targetIDs, failFast)
	}
	return n.executeParallel(ctx, rt, targetIDs, failFast)
}

func (n *RunnerNode) executeFireAndForget(ctx *node.NodeContext, rt workflowRuntime, targetIDs []string) (node.NodeExecutionResult, error) {
	var succeeded []string
	var failed []string
	errMap := make(map[string]string)
	results := make(map[string]any, len(targetIDs))

	for _, id := range targetIDs {
		if isStopped(ctx) {
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		}
		if err := rt.RunByID(id); err != nil {
			if isStopped(ctx) {
				return node.NodeExecutionResult{}, node.ErrNodeStopped
			}
			errMsg := fmt.Sprintf("failed to start workflow %q: %v", id, err)
			failed = append(failed, id)
			errMap[id] = errMsg
			results[id] = map[string]any{
				"ok":    false,
				"error": errMsg,
			}
			continue
		}
		succeeded = append(succeeded, id)
		results[id] = map[string]any{
			"ok": true,
		}
	}

	if len(failed) > 0 {
		if succeeded == nil {
			succeeded = []string{}
		}
		payload := map[string]any{
			"ok":        false,
			"mode":      "fire_and_forget",
			"succeeded": succeeded,
			"failed":    failed,
			"errors":    errMap,
			"results":   results,
		}
		return node.NodeExecutionResult{
			Handle:   "error",
			Response: payload,
			Type:     jsonResponseType(),
		}, formatAggregateError(failed, errMap)
	}

	return node.NodeExecutionResult{
		Handle:   "success",
		Response: nil,
	}, nil
}

type childOutcome struct {
	id     string
	ran    bool
	ok     bool
	data   map[string]any
	errMsg string
}

func (n *RunnerNode) executeSequential(ctx *node.NodeContext, rt workflowRuntime, targetIDs []string, failFast bool) (node.NodeExecutionResult, error) {
	runCtx, cancel := newStoppableContext(ctx)
	defer cancel()

	outcomes := make([]childOutcome, len(targetIDs))
	for i, id := range targetIDs {
		if isStopped(ctx) {
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		}

		childVars, err := rt.RunByIDAndWait(runCtx, id)
		if err != nil {
			if isStopped(ctx) {
				return node.NodeExecutionResult{}, node.ErrNodeStopped
			}
			outcomes[i] = childOutcome{
				id:     id,
				ran:    true,
				ok:     false,
				errMsg: formatChildError(id, err, false),
			}
			if failFast {
				break
			}
			continue
		}

		if childVars == nil {
			childVars = map[string]any{}
		}
		outcomes[i] = childOutcome{
			id:   id,
			ran:  true,
			ok:   true,
			data: childVars,
		}
	}

	return finalizeWaitResult(modeSequential, outcomes)
}

func (n *RunnerNode) executeParallel(ctx *node.NodeContext, rt workflowRuntime, targetIDs []string, failFast bool) (node.NodeExecutionResult, error) {
	runCtx, cancel := newStoppableContext(ctx)
	defer cancel()

	groupCtx, groupCancel := context.WithCancel(runCtx)
	defer groupCancel()

	outcomes := make([]childOutcome, len(targetIDs))
	var (
		wg            sync.WaitGroup
		failFastMu    sync.Mutex
		failFastFired bool
	)

	for i, id := range targetIDs {
		wg.Add(1)
		go func(idx int, wfID string) {
			defer wg.Done()

			childVars, err := rt.RunByIDAndWait(groupCtx, wfID)
			if err != nil {
				canceledByFailFast := false
				if failFast && !isStopped(ctx) {
					failFastMu.Lock()
					if failFastFired && (errors.Is(err, context.Canceled) || errors.Is(err, node.ErrNodeStopped)) {
						canceledByFailFast = true
					} else if !failFastFired {
						failFastFired = true
						groupCancel()
					}
					failFastMu.Unlock()
				}
				outcomes[idx] = childOutcome{
					id:     wfID,
					ran:    true,
					ok:     false,
					errMsg: formatChildError(wfID, err, canceledByFailFast),
				}
				return
			}

			if childVars == nil {
				childVars = map[string]any{}
			}
			outcomes[idx] = childOutcome{
				id:   wfID,
				ran:  true,
				ok:   true,
				data: childVars,
			}
		}(i, id)
	}

	wg.Wait()

	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	return finalizeWaitResult(modeParallel, outcomes)
}

func finalizeWaitResult(mode string, outcomes []childOutcome) (node.NodeExecutionResult, error) {
	succeeded := make([]string, 0, len(outcomes))
	failed := make([]string, 0)
	errMap := make(map[string]string)
	results := make(map[string]any, len(outcomes))

	for _, o := range outcomes {
		if !o.ran {
			continue
		}
		if o.ok {
			succeeded = append(succeeded, o.id)
			results[o.id] = map[string]any{
				"ok":   true,
				"data": o.data,
			}
			continue
		}
		failed = append(failed, o.id)
		errMap[o.id] = o.errMsg
		results[o.id] = map[string]any{
			"ok":    false,
			"error": o.errMsg,
		}
	}

	payload := map[string]any{
		"ok":        len(failed) == 0,
		"mode":      mode,
		"succeeded": succeeded,
		"results":   results,
	}

	if len(failed) > 0 {
		payload["failed"] = failed
		payload["errors"] = errMap
		return node.NodeExecutionResult{
			Handle:   "error",
			Response: payload,
			Type:     jsonResponseType(),
		}, formatAggregateError(failed, errMap)
	}

	return node.NodeExecutionResult{
		Handle:   "success",
		Response: payload,
		Type:     jsonResponseType(),
	}, nil
}

func resolveTargetWorkflowIDs(action node.Action, vars map[string]any, currentWorkflowID string) ([]string, error) {
	var rawEntries []string

	if val := node.FieldValue(action, "workflow_ids"); val != nil {
		rawEntries = extractStringList(val)
	}
	// Backwards compatibility with single workflow_id configurations.
	if len(rawEntries) == 0 {
		if legacy, ok := node.FieldValue(action, "workflow_id").(string); ok && strings.TrimSpace(legacy) != "" {
			rawEntries = []string{legacy}
		}
	}

	seen := make(map[string]struct{}, len(rawEntries))
	resolved := make([]string, 0, len(rawEntries))
	for _, raw := range rawEntries {
		id := strings.TrimSpace(node.ParseTemplate(raw, vars))
		if id == "" {
			continue
		}
		if currentWorkflowID != "" && id == currentWorkflowID {
			return nil, fmt.Errorf("cannot run current workflow (%s) from itself", id)
		}
		if _, dup := seen[id]; dup {
			return nil, fmt.Errorf("duplicate workflow_id %q is not allowed", id)
		}
		seen[id] = struct{}{}
		resolved = append(resolved, id)
	}

	if len(resolved) == 0 {
		return nil, fmt.Errorf("workflow_ids is required")
	}
	return resolved, nil
}

func extractStringList(val any) []string {
	switch v := val.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if item == nil {
				continue
			}
			out = append(out, fmt.Sprint(item))
		}
		return out
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil
		}
		parts := strings.Split(trimmed, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if s := strings.TrimSpace(p); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func formatChildError(id string, err error, canceledByFailFast bool) string {
	if canceledByFailFast {
		return fmt.Sprintf("child workflow %q canceled due to fail_fast", id)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, node.ErrNodeStopped) {
		return fmt.Sprintf("child workflow %q stopped before completion", id)
	}
	return fmt.Sprintf("child workflow %q failed: %v", id, err)
}

func formatAggregateError(failed []string, errMap map[string]string) error {
	if len(failed) == 1 {
		return errors.New(errMap[failed[0]])
	}
	return fmt.Errorf("%d workflow(s) failed (%s)", len(failed), strings.Join(failed, ", "))
}

func jsonResponseType() *node.NodeResponseType {
	return &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"}
}

func stringField(action node.Action, key string, fallback string) string {
	val := node.FieldValue(action, key)
	if val == nil {
		return fallback
	}
	if s, ok := val.(string); ok {
		return s
	}
	return fallback
}

func boolField(action node.Action, key string, fallback bool) bool {
	val := node.FieldValue(action, key)
	if val == nil {
		return fallback
	}
	if b, ok := val.(bool); ok {
		return b
	}
	return fallback
}

func isStopped(ctx *node.NodeContext) bool {
	if ctx == nil {
		return false
	}
	if ctx.Stop != nil {
		select {
		case <-ctx.Stop:
			return true
		default:
		}
	}
	if ctx.Context != nil && ctx.Context.Err() != nil {
		return true
	}
	return false
}

func newStoppableContext(ctx *node.NodeContext) (context.Context, context.CancelFunc) {
	parent := context.Background()
	if ctx != nil && ctx.Context != nil {
		parent = ctx.Context
	}
	if ctx != nil && strings.TrimSpace(ctx.WorkflowID) != "" {
		parent = node.WithParentWorkflowID(parent, strings.TrimSpace(ctx.WorkflowID))
	}

	runCtx, cancel := context.WithCancel(parent)
	if ctx == nil || ctx.Stop == nil {
		return runCtx, cancel
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Stop:
			cancel()
		case <-runCtx.Done():
		case <-done:
		}
	}()

	return runCtx, func() {
		close(done)
		cancel()
	}
}
