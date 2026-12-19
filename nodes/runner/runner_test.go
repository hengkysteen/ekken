package runner

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ekken/internal/features/workflow"
	"ekken/internal/features/workflow/node"

	"github.com/gin-gonic/gin"
)

type mockRuntime struct {
	runByIDFunc        func(id string) error
	runByIDAndWaitFunc func(ctx context.Context, id string) (map[string]any, error)
}

func (m *mockRuntime) RunByID(id string) error {
	if m.runByIDFunc != nil {
		return m.runByIDFunc(id)
	}
	return nil
}

func (m *mockRuntime) RunByIDAndWait(ctx context.Context, id string) (map[string]any, error) {
	if m.runByIDAndWaitFunc != nil {
		return m.runByIDAndWaitFunc(ctx, id)
	}
	return map[string]any{}, nil
}

type mockCatalog struct {
	items     []workflow.WorkflowFile
	workflows map[string]workflow.Workflow
	listErr   error
}

func (m *mockCatalog) List() ([]workflow.WorkflowFile, error) {
	return m.items, m.listErr
}

func (m *mockCatalog) Get(id string) (workflow.Workflow, []byte, error) {
	if wf, ok := m.workflows[id]; ok {
		return wf, nil, nil
	}
	return workflow.Workflow{}, nil, workflow.ErrWorkflowNotFound
}

func setMockRuntime(t *testing.T, rt workflowRuntime) {
	t.Helper()
	runtimeMu.Lock()
	prev := overrideRuntime
	overrideRuntime = rt
	runtimeMu.Unlock()
	t.Cleanup(func() {
		runtimeMu.Lock()
		overrideRuntime = prev
		runtimeMu.Unlock()
	})
}

func setMockCatalog(t *testing.T, c workflowCatalog) {
	t.Helper()
	catalogMu.Lock()
	prev := overrideCatalog
	overrideCatalog = c
	catalogMu.Unlock()
	t.Cleanup(func() {
		catalogMu.Lock()
		overrideCatalog = prev
		catalogMu.Unlock()
	})
}

func TestRunnerSpecRegistration(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("runner")
	if !ok {
		t.Fatal("runner node spec is not registered")
	}
	if spec.Label != "Runner" {
		t.Fatalf("spec.Label = %q, want Runner", spec.Label)
	}
	if spec.DefaultAction != "run" {
		t.Fatalf("spec.DefaultAction = %q, want run", spec.DefaultAction)
	}
	if len(spec.Actions) != 1 || spec.Actions[0].Type != "run" {
		t.Fatalf("unexpected actions: %+v", spec.Actions)
	}

	act := spec.Actions[0]
	if !act.HasResponse {
		t.Fatal("expected run action HasResponse=true")
	}
	if act.ResponseVisibleIf == nil {
		t.Fatal("expected run action ResponseVisibleIf to be configured")
	}

	var hasWorkflowIDs, hasWait, hasMode, hasFailFast bool
	for _, f := range act.Fields {
		switch f.Key {
		case "workflow_ids":
			hasWorkflowIDs = f.Required && f.Type == "array"
		case "wait_for_completion":
			hasWait = f.Type == "boolean"
		case "mode":
			hasMode = f.Type == "string" && f.Default == modeParallel
		case "fail_fast":
			hasFailFast = f.Type == "boolean" && f.Default == false
		}
	}
	if !hasWorkflowIDs {
		t.Fatal("missing required array field workflow_ids")
	}
	if !hasWait {
		t.Fatal("missing boolean field wait_for_completion")
	}
	if !hasMode {
		t.Fatal("missing string field mode with default parallel")
	}
	if !hasFailFast {
		t.Fatal("missing boolean field fail_fast with default false")
	}

	if len(act.AutoLayout) != 3 || len(act.AutoLayout[0]) == 0 || len(act.AutoLayout[1]) != 3 || len(act.AutoLayout[2]) != 1 {
		t.Fatalf("unexpected auto_layout: %+v", act.AutoLayout)
	}
	if act.AutoLayout[2][0].Key != "child_outputs" || act.AutoLayout[2][0].Component != "remote_groups" {
		t.Fatalf("unexpected child_outputs layout item: %+v", act.AutoLayout[2][0])
	}
	opts, _ := act.AutoLayout[0][0].Options.(map[string]any)
	if mult, _ := opts["multiple"].(bool); !mult {
		t.Fatal("workflow_ids select must have multiple=true")
	}
	remoteSelect, _ := opts["remote_select"].(map[string]any)
	if remoteSelect["endpoint"] != "/api/runner/workflows" {
		t.Fatalf("remote_select endpoint = %#v, want /api/runner/workflows", remoteSelect["endpoint"])
	}
	if fetchOnOpen, _ := remoteSelect["fetch_on_open"].(bool); fetchOnOpen {
		t.Fatal("fetch_on_open must be false/omitted so saved workflow IDs resolve to their workflow label on modal open")
	}
	params, _ := remoteSelect["params"].(map[string]any)
	if params["exclude"] != "$workflow_id" {
		t.Fatalf("remote_select params.exclude = %#v, want $workflow_id", params["exclude"])
	}
}

func TestRunnerNode_RejectsSelfAndDuplicateWorkflows(t *testing.T) {
	called := false
	setMockRuntime(t, &mockRuntime{
		runByIDFunc: func(id string) error {
			called = true
			return nil
		},
		runByIDAndWaitFunc: func(ctx context.Context, id string) (map[string]any, error) {
			called = true
			return nil, nil
		},
	})

	// Case 1: Self workflow in multi-select list
	execSelf := &RunnerNode{
		Action: node.Action{
			Type: actionRun,
			Fields: []node.NodeField{
				{Key: "workflow_ids", Value: []any{"wf-other", "{{ target }}"}},
				{Key: "wait_for_completion", Value: true},
			},
		},
	}

	res, err := execSelf.Execute(&node.NodeContext{
		Context:    context.Background(),
		Stop:       make(chan struct{}),
		WorkflowID: "wf-self",
		Variables:  map[string]any{"target": "wf-self"},
	})
	if err == nil || !strings.Contains(err.Error(), "cannot run current workflow") {
		t.Fatalf("expected self-workflow error, got %v", err)
	}
	if res.Handle != "error" {
		t.Fatalf("Handle = %q, want error", res.Handle)
	}

	// Case 2: Duplicate workflow ID
	execDup := &RunnerNode{
		Action: node.Action{
			Type: actionRun,
			Fields: []node.NodeField{
				{Key: "workflow_ids", Value: []string{"wf-1", "wf-1"}},
				{Key: "wait_for_completion", Value: true},
			},
		},
	}

	res, err = execDup.Execute(&node.NodeContext{
		Context:    context.Background(),
		Stop:       make(chan struct{}),
		WorkflowID: "wf-parent",
	})
	if err == nil || !strings.Contains(err.Error(), "duplicate workflow_id") {
		t.Fatalf("expected duplicate error, got %v", err)
	}
	if res.Handle != "error" {
		t.Fatalf("Handle = %q, want error", res.Handle)
	}
	if called {
		t.Fatal("runtime should not be invoked for invalid target lists")
	}
}

func TestRunnerNode_WaitForCompletionOn_ParallelReturnsStructuredResults(t *testing.T) {
	bothStarted := make(chan struct{})
	var startedCount atomic.Int32

	setMockRuntime(t, &mockRuntime{
		runByIDFunc: func(id string) error {
			t.Fatal("RunByID should not be called when wait_for_completion is true")
			return nil
		},
		runByIDAndWaitFunc: func(ctx context.Context, id string) (map[string]any, error) {
			if startedCount.Add(1) == 2 {
				close(bothStarted)
			}
			select {
			case <-bothStarted:
			case <-time.After(2 * time.Second):
				return nil, errors.New("timed out waiting for parallel execution")
			}
			return map[string]any{
				"node_out": "val-" + id,
			}, nil
		},
	})

	exec := &RunnerNode{
		Action: node.Action{
			Type: actionRun,
			Fields: []node.NodeField{
				{Key: "workflow_ids", Value: []any{"wf-a", "wf-b"}},
				{Key: "wait_for_completion", Value: true},
				{Key: "mode", Value: "parallel"},
			},
		},
	}

	res, err := exec.Execute(&node.NodeContext{
		Context:    context.Background(),
		Stop:       make(chan struct{}),
		WorkflowID: "wf-parent",
	})
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if res.Handle != "success" {
		t.Fatalf("Handle = %q, want success", res.Handle)
	}
	payload, ok := res.Response.(map[string]any)
	if !ok {
		t.Fatalf("Response type = %T, want map[string]any", res.Response)
	}
	if payload["ok"] != true || payload["mode"] != "parallel" {
		t.Fatalf("unexpected payload header: %#v", payload)
	}
	if !reflect.DeepEqual(payload["succeeded"], []string{"wf-a", "wf-b"}) {
		t.Fatalf("succeeded = %#v, want [wf-a wf-b]", payload["succeeded"])
	}
	if _, hasFailed := payload["failed"]; hasFailed {
		t.Fatalf("expected success payload to omit failed, got %#v", payload["failed"])
	}
	if _, hasErrors := payload["errors"]; hasErrors {
		t.Fatalf("expected success payload to omit errors, got %#v", payload["errors"])
	}
	results, _ := payload["results"].(map[string]any)
	resA, _ := results["wf-a"].(map[string]any)
	dataA, _ := resA["data"].(map[string]any)
	if dataA["node_out"] != "val-wf-a" {
		t.Fatalf("wf-a data = %#v", dataA)
	}
}

func TestRunnerNode_ParallelFailFastOnCancelsSiblings(t *testing.T) {
	siblingCanceled := make(chan struct{})
	siblingStarted := make(chan struct{})

	setMockRuntime(t, &mockRuntime{
		runByIDAndWaitFunc: func(ctx context.Context, id string) (map[string]any, error) {
			if id == "wf-slow" {
				close(siblingStarted)
				<-ctx.Done()
				close(siblingCanceled)
				return nil, ctx.Err()
			}
			<-siblingStarted
			return nil, errors.New("boom")
		},
	})

	exec := &RunnerNode{
		Action: node.Action{
			Type: actionRun,
			Fields: []node.NodeField{
				{Key: "workflow_ids", Value: []string{"wf-slow", "wf-fail"}},
				{Key: "wait_for_completion", Value: true},
				{Key: "mode", Value: "parallel"},
				{Key: "fail_fast", Value: true},
			},
		},
	}

	res, err := exec.Execute(&node.NodeContext{
		Context:    context.Background(),
		Stop:       make(chan struct{}),
		WorkflowID: "wf-parent",
	})
	if err == nil {
		t.Fatal("expected error when a parallel child fails")
	}
	if errors.Is(err, node.ErrNodeStopped) || errors.Is(err, context.Canceled) {
		t.Fatalf("fail_fast must not propagate ErrNodeStopped/context.Canceled to parent: %v", err)
	}
	if res.Handle != "error" {
		t.Fatalf("Handle = %q, want error", res.Handle)
	}
	select {
	case <-siblingCanceled:
	case <-time.After(time.Second):
		t.Fatal("sibling workflow was not canceled on fail_fast")
	}

	payload, ok := res.Response.(map[string]any)
	if !ok {
		t.Fatalf("Response type = %T, want map[string]any", res.Response)
	}
	if payload["ok"] != false {
		t.Fatalf("ok = %#v, want false", payload["ok"])
	}
	errorsMap, _ := payload["errors"].(map[string]string)
	if !strings.Contains(errorsMap["wf-fail"], "boom") {
		t.Fatalf("wf-fail error = %q, want boom", errorsMap["wf-fail"])
	}
	if !strings.Contains(errorsMap["wf-slow"], "fail_fast") {
		t.Fatalf("wf-slow error = %q, want fail_fast cancellation message", errorsMap["wf-slow"])
	}
}

func TestRunnerNode_ParallelFailFastOffReportsPartialSuccessAndErrors(t *testing.T) {
	setMockRuntime(t, &mockRuntime{
		runByIDAndWaitFunc: func(ctx context.Context, id string) (map[string]any, error) {
			if id == "wf-bad" {
				return nil, errors.New("upstream 500")
			}
			time.Sleep(25 * time.Millisecond)
			return map[string]any{"res": "good-data"}, nil
		},
	})

	exec := &RunnerNode{
		Action: node.Action{
			Type: actionRun,
			Fields: []node.NodeField{
				{Key: "workflow_ids", Value: []string{"wf-good", "wf-bad"}},
				{Key: "wait_for_completion", Value: true},
				{Key: "mode", Value: "parallel"},
				{Key: "fail_fast", Value: false},
			},
		},
	}

	res, err := exec.Execute(&node.NodeContext{
		Context:    context.Background(),
		Stop:       make(chan struct{}),
		WorkflowID: "wf-parent",
	})
	if err == nil {
		t.Fatal("expected error when one workflow failed")
	}
	if res.Handle != "error" {
		t.Fatalf("Handle = %q, want error", res.Handle)
	}
	payload := res.Response.(map[string]any)
	if !reflect.DeepEqual(payload["succeeded"], []string{"wf-good"}) {
		t.Fatalf("succeeded = %#v, want [wf-good]", payload["succeeded"])
	}
	if !reflect.DeepEqual(payload["failed"], []string{"wf-bad"}) {
		t.Fatalf("failed = %#v, want [wf-bad]", payload["failed"])
	}
	results := payload["results"].(map[string]any)
	goodEntry := results["wf-good"].(map[string]any)
	if goodEntry["ok"] != true {
		t.Fatalf("wf-good entry = %#v", goodEntry)
	}
	badEntry := results["wf-bad"].(map[string]any)
	if badEntry["ok"] != false || !strings.Contains(badEntry["error"].(string), "upstream 500") {
		t.Fatalf("wf-bad entry = %#v", badEntry)
	}
}

func TestRunnerNode_SequentialModeRespectsOrderAndFailFast(t *testing.T) {
	var order []string
	setMockRuntime(t, &mockRuntime{
		runByIDAndWaitFunc: func(ctx context.Context, id string) (map[string]any, error) {
			order = append(order, id)
			if id == "wf-2" {
				return nil, errors.New("step 2 failed")
			}
			return map[string]any{"step": id}, nil
		},
	})

	// fail_fast = true: wf-3 must not run
	execFast := &RunnerNode{
		Action: node.Action{
			Type: actionRun,
			Fields: []node.NodeField{
				{Key: "workflow_ids", Value: []string{"wf-1", "wf-2", "wf-3"}},
				{Key: "wait_for_completion", Value: true},
				{Key: "mode", Value: "sequential"},
				{Key: "fail_fast", Value: true},
			},
		},
	}

	res, err := execFast.Execute(&node.NodeContext{
		Context:    context.Background(),
		Stop:       make(chan struct{}),
		WorkflowID: "wf-parent",
	})
	if err == nil || res.Handle != "error" {
		t.Fatalf("expected error result, got handle=%q err=%v", res.Handle, err)
	}
	if !reflect.DeepEqual(order, []string{"wf-1", "wf-2"}) {
		t.Fatalf("order with fail_fast=true = %#v, want [wf-1 wf-2]", order)
	}

	// fail_fast = false: wf-3 must run after wf-2 fails
	order = nil
	execContinue := &RunnerNode{
		Action: node.Action{
			Type: actionRun,
			Fields: []node.NodeField{
				{Key: "workflow_ids", Value: []string{"wf-1", "wf-2", "wf-3"}},
				{Key: "wait_for_completion", Value: true},
				{Key: "mode", Value: "sequential"},
				{Key: "fail_fast", Value: false},
			},
		},
	}

	res, err = execContinue.Execute(&node.NodeContext{
		Context:    context.Background(),
		Stop:       make(chan struct{}),
		WorkflowID: "wf-parent",
	})
	if err == nil || res.Handle != "error" {
		t.Fatalf("expected error result, got handle=%q err=%v", res.Handle, err)
	}
	if !reflect.DeepEqual(order, []string{"wf-1", "wf-2", "wf-3"}) {
		t.Fatalf("order with fail_fast=false = %#v, want [wf-1 wf-2 wf-3]", order)
	}
	payload := res.Response.(map[string]any)
	if !reflect.DeepEqual(payload["succeeded"], []string{"wf-1", "wf-3"}) {
		t.Fatalf("succeeded = %#v, want [wf-1 wf-3]", payload["succeeded"])
	}
	if !reflect.DeepEqual(payload["failed"], []string{"wf-2"}) {
		t.Fatalf("failed = %#v, want [wf-2]", payload["failed"])
	}
}

func TestRunnerNode_WaitForCompletionOffFireAndForgetMulti(t *testing.T) {
	var started []string
	setMockRuntime(t, &mockRuntime{
		runByIDFunc: func(id string) error {
			started = append(started, id)
			return nil
		},
		runByIDAndWaitFunc: func(ctx context.Context, id string) (map[string]any, error) {
			t.Fatal("RunByIDAndWait should not be called when wait_for_completion is false")
			return nil, nil
		},
	})

	exec := &RunnerNode{
		Action: node.Action{
			Type: actionRun,
			Fields: []node.NodeField{
				{Key: "workflow_ids", Value: []string{"wf-1", "wf-2"}},
				{Key: "wait_for_completion", Value: false},
			},
		},
	}

	res, err := exec.Execute(&node.NodeContext{
		Context:    context.Background(),
		Stop:       make(chan struct{}),
		WorkflowID: "wf-parent",
	})
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if !reflect.DeepEqual(started, []string{"wf-1", "wf-2"}) {
		t.Fatalf("started = %#v, want [wf-1 wf-2]", started)
	}
	if res.Handle != "success" {
		t.Fatalf("Handle = %q, want success", res.Handle)
	}
	if res.Response != nil {
		t.Fatalf("Response = %#v, want nil when wait_for_completion is false", res.Response)
	}
}

func TestRunnerNode_LegacyWorkflowIDStillSupported(t *testing.T) {
	setMockRuntime(t, &mockRuntime{
		runByIDAndWaitFunc: func(ctx context.Context, id string) (map[string]any, error) {
			return map[string]any{"x": id}, nil
		},
	})

	exec := &RunnerNode{
		Action: node.Action{
			Type: actionRun,
			Fields: []node.NodeField{
				{Key: "workflow_id", Value: "wf-legacy"},
				{Key: "wait_for_completion", Value: true},
			},
		},
	}

	res, err := exec.Execute(&node.NodeContext{
		Context:    context.Background(),
		Stop:       make(chan struct{}),
		WorkflowID: "wf-parent",
	})
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	payload := res.Response.(map[string]any)
	if !reflect.DeepEqual(payload["succeeded"], []string{"wf-legacy"}) {
		t.Fatalf("succeeded = %#v, want [wf-legacy]", payload["succeeded"])
	}
}

func TestRunnerNode_RespectsStopBeforeAndDuringExecution(t *testing.T) {
	stopBefore := make(chan struct{})
	close(stopBefore)

	exec := &RunnerNode{
		Action: node.Action{
			Type: actionRun,
			Fields: []node.NodeField{
				{Key: "workflow_ids", Value: []string{"wf-1", "wf-2"}},
				{Key: "wait_for_completion", Value: true},
			},
		},
	}
	_, err := exec.Execute(&node.NodeContext{
		Context:    context.Background(),
		Stop:       stopBefore,
		WorkflowID: "wf-parent",
	})
	if !errors.Is(err, node.ErrNodeStopped) {
		t.Fatalf("expected ErrNodeStopped before start, got %v", err)
	}

	var started atomic.Int32
	var canceled atomic.Int32
	allStarted := make(chan struct{})
	allCanceled := make(chan struct{})

	setMockRuntime(t, &mockRuntime{
		runByIDAndWaitFunc: func(ctx context.Context, id string) (map[string]any, error) {
			if started.Add(1) == 2 {
				close(allStarted)
			}
			<-ctx.Done()
			if canceled.Add(1) == 2 {
				close(allCanceled)
			}
			return nil, ctx.Err()
		},
	})

	stopDuring := make(chan struct{})
	errCh := make(chan error, 1)
	go func() {
		_, runErr := exec.Execute(&node.NodeContext{
			Context:    context.Background(),
			Stop:       stopDuring,
			WorkflowID: "wf-parent",
		})
		errCh <- runErr
	}()

	<-allStarted
	close(stopDuring)

	select {
	case <-allCanceled:
	case <-time.After(2 * time.Second):
		t.Fatal("parallel child wait contexts were not canceled when parent Stop closed")
	}

	select {
	case runErr := <-errCh:
		if !errors.Is(runErr, node.ErrNodeStopped) {
			t.Fatalf("expected ErrNodeStopped during wait, got %v", runErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Execute did not exit after parent Stop closed")
	}
}

func TestRunnerNode_ChildExternallyStoppedReturnsRecoverableError(t *testing.T) {
	setMockRuntime(t, &mockRuntime{
		runByIDAndWaitFunc: func(ctx context.Context, id string) (map[string]any, error) {
			return nil, node.ErrNodeStopped
		},
	})

	exec := &RunnerNode{
		Action: node.Action{
			Type: actionRun,
			Fields: []node.NodeField{
				{Key: "workflow_ids", Value: []string{"wf-child"}},
				{Key: "wait_for_completion", Value: true},
			},
		},
	}

	res, err := exec.Execute(&node.NodeContext{
		Context:    context.Background(),
		Stop:       make(chan struct{}),
		WorkflowID: "wf-parent",
	})
	if err == nil {
		t.Fatal("expected error when child was externally stopped")
	}
	if errors.Is(err, node.ErrNodeStopped) || errors.Is(err, context.Canceled) {
		t.Fatalf("child external stop should not propagate ErrNodeStopped/context.Canceled to parent: %v", err)
	}
	if res.Handle != "error" {
		t.Fatalf("Handle = %q, want error", res.Handle)
	}
	if res.Response == nil {
		t.Fatal("expected structured error response payload")
	}
}

func TestRunnerAPI_ListWorkflowsAndOutputs(t *testing.T) {
	gin.SetMode(gin.TestMode)
	setMockCatalog(t, &mockCatalog{
		items: []workflow.WorkflowFile{
			{ID: "wf-1", Name: "Alpha"},
			{ID: "wf-2", Name: "Beta"},
			{ID: "wf-3", Name: ""},
		},
		workflows: map[string]workflow.Workflow{
			"wf-1": {
				ID:   "wf-1",
				Name: "Alpha",
				Nodes: []node.Node{
					{Meta: node.Meta{Type: "manual", Label: "Manual Trigger"}, ID: "n1", Action: node.Action{Type: "trigger"}},
					{Meta: node.Meta{Type: "http", Label: "Fetch Users"}, ID: "n2", Action: node.Action{Type: "request", ResponseVar: "http.request_1"}},
					{Meta: node.Meta{Type: "llm", Label: ""}, ID: "n3", Action: node.Action{Type: "chat", ResponseVar: "{{ llm.chat_1 }}"}},
				},
			},
		},
	})

	r := gin.New()
	api := r.Group("/api")
	(&Module{}).RegisterRoutes(api)

	// 1. List workflows with exclude
	req := httptest.NewRequest(http.MethodGet, "/api/runner/workflows?exclude=wf-2", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var options []workflowSelectOption
	if err := json.Unmarshal(rec.Body.Bytes(), &options); err != nil {
		t.Fatalf("failed to unmarshal options: %v", err)
	}
	if len(options) != 2 || options[0].Value != "wf-1" || options[0].Label != "Alpha (wf-1)" || options[1].Value != "wf-3" {
		t.Fatalf("unexpected options: %+v", options)
	}

	// 2. List workflow outputs
	reqOut := httptest.NewRequest(http.MethodGet, "/api/runner/workflows/outputs?ids=wf-1,wf-missing,wf-1", nil)
	recOut := httptest.NewRecorder()
	r.ServeHTTP(recOut, reqOut)

	if recOut.Code != http.StatusOK {
		t.Fatalf("outputs status = %d, want 200", recOut.Code)
	}
	var groups []workflowOutputGroup
	if err := json.Unmarshal(recOut.Body.Bytes(), &groups); err != nil {
		t.Fatalf("failed to unmarshal outputs: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("len(groups) = %d, want 2 (%+v)", len(groups), groups)
	}
	if groups[0].ID != "wf-1" || groups[0].Title != "Alpha" || groups[0].Badge != "2 vars" || len(groups[0].Items) != 2 {
		t.Fatalf("groups[0] = %+v", groups[0])
	}
	if groups[0].Items[0].Value != "http.request_1" || groups[0].Items[0].Label != "Fetch Users" {
		t.Fatalf("groups[0].Items[0] = %+v", groups[0].Items[0])
	}
	if groups[0].Items[1].Value != "llm.chat_1" || groups[0].Items[1].Label != "llm" {
		t.Fatalf("groups[0].Items[1] = %+v", groups[0].Items[1])
	}
	if groups[1].ID != "wf-missing" || groups[1].Status != "warning" || len(groups[1].Items) != 0 {
		t.Fatalf("groups[1] = %+v", groups[1])
	}
}

type integrationWorkflowService struct {
	workflow.WorkflowService
	mu    sync.RWMutex
	items map[string]workflow.Workflow
}

func (s *integrationWorkflowService) Get(id string) (workflow.Workflow, []byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	wf, ok := s.items[id]
	if !ok {
		return workflow.Workflow{}, nil, workflow.ErrWorkflowNotFound
	}
	return wf, nil, nil
}

func (s *integrationWorkflowService) ValidateForRun(wf workflow.Workflow) node.ValidationResult {
	return node.ValidationResult{Valid: true}
}

type noopRuntimeDB struct{}

func (noopRuntimeDB) UpdateStatus(id, status string, iteration int) error { return nil }
func (noopRuntimeDB) UpdateLastRun(id string, lastRunAt time.Time) error  { return nil }
func (noopRuntimeDB) GetStatus(id string) (workflow.WorkflowStatusInfo, error) {
	return workflow.WorkflowStatusInfo{Status: "idle"}, nil
}

type noopSSE struct{}

func (noopSSE) Send(id string, msg workflow.SSEMessage) {}
func (noopSSE) Create(id string)                        {}
func (noopSSE) Finish(id string)                        {}
func (noopSSE) SendGlobal(msg workflow.SSEMessage)      {}

type fnExecutor struct {
	fn func(ctx *node.NodeContext) (node.NodeExecutionResult, error)
}

func (f fnExecutor) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	return f.fn(ctx)
}

func TestRunnerNode_IntegrationParallelChildrenAndErrorEdge(t *testing.T) {
	var observedSuccess string
	var observedError string

	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta:          node.Meta{Type: "test-runner-trigger", Tags: []string{"Trigger"}},
			DefaultAction: "start",
			Actions:       []node.Action{{Type: "start"}},
			OutputHandles: []string{"success"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return fnExecutor{fn: func(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
				return node.NodeExecutionResult{Handle: "success"}, nil
			}}
		},
	})
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta:          node.Meta{Type: "test-runner-producer"},
			DefaultAction: "produce",
			Actions: []node.Action{
				{
					Type:         "produce",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "payload", Type: "string"},
						{Key: "fail", Type: "boolean"},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return fnExecutor{fn: func(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
				if fail, _ := node.FieldValue(action, "fail").(bool); fail {
					return node.NodeExecutionResult{Handle: "error"}, errors.New("child exploded")
				}
				payload, _ := node.FieldValue(action, "payload").(string)
				return node.NodeExecutionResult{
					Handle:   "success",
					Response: map[string]any{"body": payload, "code": 200},
					Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
				}, nil
			}}
		},
	})
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta:          node.Meta{Type: "test-runner-consumer"},
			DefaultAction: "consume",
			Actions: []node.Action{
				{
					Type: "consume",
					Fields: []node.NodeField{
						{Key: "target", Type: "string"},
						{Key: "template", Type: "string"},
					},
				},
			},
			OutputHandles: []string{"success"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return fnExecutor{fn: func(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
				raw, _ := node.FieldValue(action, "template").(string)
				val := node.ParseTemplate(raw, ctx.Variables)
				if target, _ := node.FieldValue(action, "target").(string); target == "error" {
					observedError = val
				} else {
					observedSuccess = val
				}
				return node.NodeExecutionResult{Handle: "success"}, nil
			}}
		},
	})
	defer node.GlobalRegistry.Unregister("test-runner-trigger")
	defer node.GlobalRegistry.Unregister("test-runner-producer")
	defer node.GlobalRegistry.Unregister("test-runner-consumer")

	childA := workflow.Workflow{
		ID:   "wf-child-a",
		Name: "Child A",
		Nodes: []node.Node{
			{Meta: node.Meta{Type: "test-runner-trigger"}, ID: "a1", Action: node.Action{Type: "start"}},
			{Meta: node.Meta{Type: "test-runner-producer"}, ID: "a2", Action: node.Action{
				Type:        "produce",
				ResponseVar: "http.request_1",
				Fields:      []node.NodeField{{Key: "payload", Value: "from-A"}},
			}},
		},
		Edges: []node.Edge{{Source: "a1", SourceHandle: "success", Target: "a2"}},
	}
	childB := workflow.Workflow{
		ID:   "wf-child-b",
		Name: "Child B",
		Nodes: []node.Node{
			{Meta: node.Meta{Type: "test-runner-trigger"}, ID: "b1", Action: node.Action{Type: "start"}},
			{Meta: node.Meta{Type: "test-runner-producer"}, ID: "b2", Action: node.Action{
				Type:        "produce",
				ResponseVar: "llm.chat_1",
				Fields:      []node.NodeField{{Key: "payload", Value: "from-B"}},
			}},
		},
		Edges: []node.Edge{{Source: "b1", SourceHandle: "success", Target: "b2"}},
	}
	childFail := workflow.Workflow{
		ID:   "wf-child-fail",
		Name: "Child Fail",
		Nodes: []node.Node{
			{Meta: node.Meta{Type: "test-runner-trigger"}, ID: "f1", Action: node.Action{Type: "start"}},
			{Meta: node.Meta{Type: "test-runner-producer"}, ID: "f2", Action: node.Action{
				Type:   "produce",
				Fields: []node.NodeField{{Key: "fail", Value: true}},
			}},
		},
		Edges: []node.Edge{{Source: "f1", SourceHandle: "success", Target: "f2"}},
	}

	parentSuccess := workflow.Workflow{
		ID:   "wf-parent-ok",
		Name: "Parent OK",
		Nodes: []node.Node{
			{Meta: node.Meta{Type: "test-runner-trigger"}, ID: "p1", Action: node.Action{Type: "start"}},
			{Meta: node.Meta{Type: "runner"}, ID: "p2", Action: node.Action{
				Type:        "run",
				ResponseVar: "runner.run_1",
				Fields: []node.NodeField{
					{Key: "workflow_ids", Value: []any{"wf-child-a", "wf-child-b"}},
					{Key: "wait_for_completion", Value: true},
					{Key: "mode", Value: "parallel"},
				},
			}},
			{Meta: node.Meta{Type: "test-runner-consumer"}, ID: "p3", Action: node.Action{
				Type: "consume",
				Fields: []node.NodeField{
					{Key: "target", Value: "success"},
					{Key: "template", Value: "{{ runner.run_1.results.wf-child-a.data.http.request_1.body }}+{{ runner.run_1.results.wf-child-b.data.llm.chat_1.body }}"},
				},
			}},
		},
		Edges: []node.Edge{
			{Source: "p1", SourceHandle: "success", Target: "p2"},
			{Source: "p2", SourceHandle: "success", Target: "p3"},
		},
	}

	parentPartialErr := workflow.Workflow{
		ID:   "wf-parent-err",
		Name: "Parent Err",
		Nodes: []node.Node{
			{Meta: node.Meta{Type: "test-runner-trigger"}, ID: "e1", Action: node.Action{Type: "start"}},
			{Meta: node.Meta{Type: "runner"}, ID: "e2", Action: node.Action{
				Type:        "run",
				ResponseVar: "runner.run_1",
				Fields: []node.NodeField{
					{Key: "workflow_ids", Value: []any{"wf-child-a", "wf-child-fail"}},
					{Key: "wait_for_completion", Value: true},
					{Key: "mode", Value: "parallel"},
					{Key: "fail_fast", Value: false},
				},
			}},
			{Meta: node.Meta{Type: "test-runner-consumer"}, ID: "e3", Action: node.Action{
				Type: "consume",
				Fields: []node.NodeField{
					{Key: "target", Value: "error"},
					{Key: "template", Value: "ok={{ runner.run_1.results.wf-child-a.data.http.request_1.body }}|failed={{ runner.run_1.failed[0] }}|err={{ runner.run_1.results.wf-child-fail.error }}"},
				},
			}},
		},
		Edges: []node.Edge{
			{Source: "e1", SourceHandle: "success", Target: "e2"},
			{Source: "e2", SourceHandle: "error", Target: "e3"},
		},
	}

	wfSvc := &integrationWorkflowService{
		items: map[string]workflow.Workflow{
			childA.ID:           childA,
			childB.ID:           childB,
			childFail.ID:        childFail,
			parentSuccess.ID:    parentSuccess,
			parentPartialErr.ID: parentPartialErr,
		},
	}
	rt := workflow.NewRuntimeService(wfSvc, noopRuntimeDB{}, noopSSE{}, t.TempDir())
	setMockRuntime(t, rt)

	if _, err := rt.RunByIDAndWait(context.Background(), parentSuccess.ID); err != nil {
		t.Fatalf("parentSuccess failed: %v", err)
	}
	if observedSuccess != "from-A+from-B" {
		t.Fatalf("observedSuccess = %q, want from-A+from-B", observedSuccess)
	}

	if _, err := rt.RunByIDAndWait(context.Background(), parentPartialErr.ID); err != nil {
		t.Fatalf("parentPartialErr should recover via error edge, got %v", err)
	}
	if !strings.Contains(observedError, "ok=from-A|failed=wf-child-fail|err=") || !strings.Contains(observedError, "child exploded") {
		t.Fatalf("observedError = %q", observedError)
	}
}

func TestRunnerValidation_EmptyArrayAndLegacyWorkflowID(t *testing.T) {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta:          node.Meta{Type: "test-val-trigger", Tags: []string{"Trigger"}},
			DefaultAction: "start",
			Actions:       []node.Action{{Type: "start"}},
			OutputHandles: []string{"success"},
		},
	})
	defer node.GlobalRegistry.Unregister("test-val-trigger")

	triggerNode := node.Node{
		Meta:   node.Meta{Type: "test-val-trigger", Label: "Start"},
		ID:     "t1",
		Action: node.Action{Type: "start"},
	}

	emptyWf := workflow.Workflow{
		ID:   "wf-empty-runner",
		Name: "Empty Runner",
		Nodes: []node.Node{
			triggerNode,
			{
				Meta: node.Meta{Type: "runner", Label: "Runner"},
				ID:   "r1",
				Action: node.Action{
					Type: actionRun,
					Fields: []node.NodeField{
						{Key: "workflow_ids", Value: []any{}},
					},
				},
			},
		},
		Edges: []node.Edge{{Source: "t1", SourceHandle: "success", Target: "r1"}},
	}
	resEmpty := workflow.Validate(emptyWf)
	if resEmpty.Valid {
		t.Fatal("expected workflow.Validate to reject empty workflow_ids slice")
	}
	if !strings.Contains(strings.Join(resEmpty.Errors, "; "), `field "workflow_ids" is required`) {
		t.Fatalf("expected workflow_ids required error, got: %v", resEmpty.Errors)
	}

	legacyWf := workflow.Workflow{
		ID:   "wf-legacy-runner",
		Name: "Legacy Runner",
		Nodes: []node.Node{
			triggerNode,
			{
				Meta: node.Meta{Type: "runner", Label: "Runner"},
				ID:   "r1",
				Action: node.Action{
					Type: actionRun,
					Fields: []node.NodeField{
						{Key: "workflow_id", Value: "wf-target-1"},
						{Key: "wait_for_completion", Value: true},
					},
				},
			},
		},
		Edges: []node.Edge{{Source: "t1", SourceHandle: "success", Target: "r1"}},
	}
	resLegacy := workflow.Validate(legacyWf)
	if !resLegacy.Valid {
		t.Fatalf("expected workflow.Validate to accept legacy workflow_id, got errors: %v", resLegacy.Errors)
	}
}
