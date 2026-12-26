package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
)

type WorkflowObserver interface {
	OnStatusUpdate(id, status string, iteration int)
	OnLog(id, level, message, raw string)
}

// WorkflowMediaLogObserver is an optional extension of WorkflowObserver that captures
// renderable media attachments alongside raw log entries.
type WorkflowMediaLogObserver interface {
	OnLogWithMedia(id, level, message, raw string, media *LogMedia)
	CaptureLogMedia(wfID string, val any, responseType *node.NodeResponseType) *LogMedia
}

type activityObserver interface {
	OnNodeActivity(workflowID, nodeID string)
}

type Runner struct {
	observer WorkflowObserver
	registry node.NodeProvider
}

func New(observer WorkflowObserver, registry node.NodeProvider) *Runner {
	return &Runner{
		observer: observer,
		registry: registry,
	}
}

func (e *Runner) Run(ctx context.Context, wf Workflow) error {
	_, err := e.RunWithResult(ctx, wf)
	return err
}

const defaultMaxIterations = 30

func (e *Runner) RunWithResult(ctx context.Context, wf Workflow) (map[string]any, error) {
	wfCtx := node.NewRunnerContext(&node.NodeContext{
		Stop:              ctx.Done(),
		Context:           ctx,
		Variables:         make(map[string]interface{}),
		InternalVariables: make(map[string]interface{}),
		Metadata:          make(map[string]interface{}),
		OnCleanup:         make([]func(), 0),
		WorkflowID:        wf.ID,
	})

	defer func() {
		for _, cleanup := range wfCtx.OnCleanup {
			if cleanup != nil {
				cleanup()
			}
		}
	}()

	maxIterations := wf.MaxIterations
	if maxIterations <= 0 {
		maxIterations = defaultMaxIterations
	}
	remaining := maxIterations
	startIteration := func() bool {
		if remaining == 0 {
			e.logInfo(wf.ID, "[Loop Protection] Reached the workflow limit of %d iterations.", maxIterations)
			return false
		}
		remaining--
		return true
	}

	for iteration := 0; ; iteration++ {
		wfCtx.IsLooping = false
		if err := checkContextDone(ctx); err != nil {
			return cloneVariables(wfCtx.Variables), err
		}

		if !startIteration() {
			e.updateStatus(wf.ID, iteration-1, "done")
			break
		}

		if err := e.executeGraph(wf, wfCtx, iteration, startIteration); err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, node.ErrNodeStopped) {
				return cloneVariables(wfCtx.Variables), err
			}
			if errors.Is(err, node.ErrWorkflowComplete) {
				e.updateStatus(wf.ID, iteration, "done")
				return cloneVariables(wfCtx.Variables), nil
			}
			e.updateStatus(wf.ID, iteration, "error")
			return cloneVariables(wfCtx.Variables), err
		}

		if !wfCtx.IsLooping {
			e.updateStatus(wf.ID, iteration, "done")
			break
		}
	}

	return cloneVariables(wfCtx.Variables), nil
}

func cloneVariables(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func (e *Runner) updateStatus(name string, iteration int, status string) {
	if e.observer != nil {
		e.observer.OnStatusUpdate(name, status, iteration)
	}
}

func (e *Runner) executeGraph(wf Workflow, ctx *node.RunnerContext, iteration int, startIteration func() bool) error {
	e.updateStatus(wf.ID, iteration, "running")
	ctx.Iteration = iteration
	e.logInfo(wf.ID, "[Graph] Starting iteration %d", iteration)

	nodeIndex := make(map[string]int)
	var currentID string
	for i, n := range wf.Nodes {
		id := n.ID
		if id == "" {
			id = fmt.Sprintf("node-%d", i)
		}
		nodeIndex[id] = i

		// Identify the trigger node as the entry point
		if currentID == "" {
			spec, ok := e.registry.GetSpec(n.Type)
			if ok {
				for _, tag := range spec.Tags {
					if strings.EqualFold(tag, "trigger") {
						currentID = id
						break
					}
				}
			}
		}
	}
	if currentID == "" {
		if len(wf.Nodes) > 0 {
			return fmt.Errorf("no trigger node found in workflow")
		}
		return nil
	}

	edgeMap := make(map[string]string)
	for _, edge := range wf.Edges {
		key := edge.Source + ":" + edge.SourceHandle
		edgeMap[key] = edge.Target
	}

	visited := make(map[string]bool)

	for {
		if err := checkContextDone(ctx.Context); err != nil {
			return err
		}
		if currentID == "" {
			e.logInfo(wf.ID, "[Finished] End of path.")
			break
		}

		idx, ok := nodeIndex[currentID]
		if !ok {
			return fmt.Errorf("Node ID '%s' not found in node registry", currentID)
		}

		nodeDef := &wf.Nodes[idx]

		// Returning to a node in this pass starts another iteration without
		// re-running the trigger or resetting workflow variables.
		if visited[currentID] {
			if !startIteration() {
				return node.ErrWorkflowComplete
			}
			clear(visited)
		}
		visited[currentID] = true

		handle, response, responseType, err := e.executeSingleNode(wf.ID, currentID, nodeDef, ctx, iteration)
		if err != nil {
			if errors.Is(err, node.ErrNodeStopped) {
				e.logInfo(wf.ID, "[Node] %s: Stopped by user", nodeDef.Label)
				return err
			}
			if errors.Is(err, node.ErrWorkflowComplete) {
				e.logInfo(wf.ID, "[Node] %s: %v", nodeDef.Label, err)
				return err
			}
			if errors.Is(err, context.Canceled) {
				return err
			}
			errorKey := currentID + ":error"
			nextID, hasErrorEdge := edgeMap[errorKey]
			if !hasErrorEdge {
				errorKey = currentID + ":failure"
				nextID, hasErrorEdge = edgeMap[errorKey]
			}

			if hasErrorEdge {
				nextLabel := e.getNodeLabel(wf, nextID)
				e.logInfo(wf.ID, "[Recovery] Node '%s' error. Following recovery edge to '%s'.", nodeDef.Label, nextLabel)
				e.updateStatus(wf.ID, iteration, "running")
				ctx.OutputHandle = "error"
				if response == nil {
					response = err.Error()
				}
				e.saveNodeOutput(wf.ID, nodeDef, ctx.NodeContext, response, responseType)
				currentID = nextID
				continue
			}

			onErrorAction := getOnErrorAction(nodeDef)
			if onErrorAction == "stop" {
				e.updateStatus(wf.ID, iteration, "error")
				return err
			}
			handle = "success"
		}

		ctx.OutputHandle = handle
		e.saveNodeOutput(wf.ID, nodeDef, ctx.NodeContext, response, responseType)

		key := currentID + ":" + handle
		nextID, hasEdge := edgeMap[key]
		if !hasEdge {
			key = currentID + ":next"
			nextID, hasEdge = edgeMap[key]
		}

		if !hasEdge {
			e.logInfo(wf.ID, "[Finished] No edges from '%s' (handle: %s). Path complete.", e.getNodeLabel(wf, currentID), handle)
			break
		}

		nextLabel := e.getNodeLabel(wf, nextID)
		e.logInfo(wf.ID, "[Transition] %s: '%s' -> '%s'", handle, nodeDef.Label, nextLabel)
		currentID = nextID
	}
	return nil
}

func (e *Runner) executeSingleNode(wfID, nodeID string, nodeDef *node.Node, ctx *node.RunnerContext, iteration int) (string, interface{}, *node.NodeResponseType, error) {
	// Keep the same card active across retries, including the backoff.
	if observer, ok := e.observer.(activityObserver); ok {
		observer.OnNodeActivity(wfID, nodeID)
		defer observer.OnNodeActivity(wfID, "")
	}
	nodeType := nodeDef.Type

	spec, hasSpec := e.registry.GetSpec(nodeType)

	var allDeps []node.DependsOn
	if hasSpec && len(spec.DependsOn) > 0 {
		allDeps = append(allDeps, spec.DependsOn...)
	}
	if len(nodeDef.DependsOn) > 0 {
		allDeps = append(allDeps, nodeDef.DependsOn...)
	}

	if len(allDeps) > 0 {
		if err := node.GlobalTracker.CheckDependsOn(wfID, allDeps); err != nil {
			e.logError(wfID, "Dependency check failed for node %s (%s): %v", nodeDef.ID, nodeType, err)
			return "error", nil, nil, err
		}
	}

	// Keep status as 'running' (already set at start of Run)

	label := nodeDef.Label
	if label == "" {
		label = nodeType
	}
	action := nodeDef.Action.Type
	display := label
	if action != "" {
		display = fmt.Sprintf("%s (%s)", label, action)
	}

	e.logInfo(wfID, "[Node] Executing: %s", display)

	executor := e.registry.GetExecutor(nodeDef.Type, nodeDef.Action)
	if executor == nil {
		return "", nil, nil, fmt.Errorf("unknown node type: %s", nodeDef.Type)
	}

	retryCount := 0
	if rc, ok := node.FieldValue(nodeDef.Action, "retry_count").(float64); ok {
		retryCount = int(rc)
	}
	retryDelay := 2.0
	if rd, ok := node.FieldValue(nodeDef.Action, "retry_delay").(float64); ok && rd > 0 {
		retryDelay = rd
	}

	var err error
	var lastResult node.NodeExecutionResult
	for attempt := 0; attempt <= retryCount; attempt++ {
		if attempt > 0 {
			e.logInfo(wfID, "[Retry] Attempt %d/%d (delay %.1fs) for node %s", attempt, retryCount, retryDelay, nodeDef.Type)
			e.updateStatus(wfID, iteration, fmt.Sprintf("Retry %d", attempt))
			select {
			case <-ctx.Context.Done():
				return "", nil, nil, ctx.Context.Err()
			case <-time.After(time.Duration(retryDelay * float64(time.Second))):
			}
		}
		var result node.NodeExecutionResult
		result, err = safeExecute(executor, ctx.NodeContext)
		lastResult = result
		if err == nil {
			handle := result.Handle
			if handle == "" {
				handle = "success"
			}

			node.GlobalTracker.RecordExecuted(wfID, nodeDef.Type, nodeDef.Action.Type)
			// Status remains 'running' globally

			hasResponse := e.checkActionHasResponse(nodeDef.Type, nodeDef.Action.Type)
			if hasResponse && result.Response != nil && result.Type == nil {
				return "", nil, nil, fmt.Errorf("node '%s' action '%s': kontrak memiliki response, dan node memberikan response, tetapi response type (Mime/Charset) tidak diatur", nodeDef.Type, nodeDef.Action.Type)
			}

			e.logInfo(wfID, "[Node] Output handle: %s", handle)
			return handle, result.Response, result.Type, nil
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, node.ErrNodeStopped) || errors.Is(err, node.ErrWorkflowComplete) {
			return "", nil, nil, err
		}
	}

	if err != nil {
		e.logError(wfID, "Error in Node %s: %v", display, err)
		e.logInfo(wfID, "[Node] Output handle: error")
		if lastResult.Response != nil {
			return "error", lastResult.Response, lastResult.Type, err
		}
		return "error", err.Error(), nil, err
	}

	return "", nil, nil, nil
}

func getOnErrorAction(nodeDef *node.Node) string {
	if nodeDef.OnError != "" {
		return nodeDef.OnError
	}
	if nodeDef.ContinueOnError {
		return "continue"
	}
	return "stop"
}

func (e *Runner) saveNodeOutput(wfID string, nodeDef *node.Node, ctx *node.NodeContext, response interface{}, responseType *node.NodeResponseType) {
	if nodeDef.Action.ResponseVar == "" || response == nil {
		return
	}

	val := response

	// Normalize variable name: strip {{ }} if user typed {{varName}}, consistent with UI convention
	varName := strings.TrimSpace(nodeDef.Action.ResponseVar)
	varName = strings.TrimPrefix(varName, "{{")
	varName = strings.TrimSuffix(varName, "}}")
	varName = strings.TrimSpace(varName)

	ctx.Variables[varName] = val

	// Prepare display name for the node
	label := nodeDef.Label
	if label == "" {
		label = nodeDef.Type
	}
	action := nodeDef.Action.Type
	display := label
	if action != "" {
		display = fmt.Sprintf("%s (%s)", label, action)
	}

	msg := fmt.Sprintf("[Node] Response %s variable saved as '%s'", display, varName)
	raw := responseLogRaw(val, responseType)
	if mediaObs, ok := e.observer.(WorkflowMediaLogObserver); ok {
		media := mediaObs.CaptureLogMedia(wfID, val, responseType)
		e.writeToConsole(e.formatConsoleLog(wfID, "DEBUG", msg+" (with raw data)"))
		mediaObs.OnLogWithMedia(wfID, "debug", msg, raw, media)
		return
	}
	e.logRaw(wfID, "debug", msg, raw)
}

func responseLogRaw(val interface{}, responseType *node.NodeResponseType) string {
	if responseType != nil && strings.EqualFold(strings.TrimSpace(responseType.Encoding), "base64") {
		return "BASE64"
	}

	fullVal, err := json.MarshalIndent(val, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", val)
	}
	return string(fullVal)
}

func checkContextDone(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return context.Canceled
	default:
		return nil
	}
}

func (e *Runner) getActionTypeFromSpec(nodeType string) string {
	spec, ok := e.registry.GetSpec(nodeType)
	if !ok {
		return ""
	}
	if spec.DefaultAction != "" {
		return spec.DefaultAction
	}
	if len(spec.Actions) > 0 {
		return spec.Actions[0].Type
	}
	return ""
}

func (e *Runner) checkActionHasResponse(nodeType, actionType string) bool {
	spec, ok := e.registry.GetSpec(nodeType)
	if !ok {
		return false
	}
	for _, action := range spec.Actions {
		if action.Type == actionType {
			return action.HasResponse
		}
	}
	return false
}

func (e *Runner) getNodeLabel(wf Workflow, id string) string {
	for _, n := range wf.Nodes {
		if n.ID == id {
			label := n.Label
			if label == "" {
				label = n.Type
			}
			action := n.Action.Type
			if action != "" {
				return fmt.Sprintf("%s (%s)", label, action)
			}
			return label
		}
	}
	return id
}

// safeExecute wraps an executor call with panic recovery.
// If the executor panics (e.g. nil pointer, slice out of bounds),
// the panic is caught and returned as a regular error instead of
// crashing the entire server.
func safeExecute(executor node.NodeExecutor, ctx *node.NodeContext) (result node.NodeExecutionResult, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("node panic recovered: %v", r)
		}
	}()
	return executor.Execute(ctx)
}
