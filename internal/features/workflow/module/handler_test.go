package module

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ekken/internal/db"
	"ekken/internal/features/workflow"
	"ekken/internal/features/workflow/node"

	"github.com/gin-gonic/gin"
)

type delayedSuccess struct {
	started chan struct{}
	release chan struct{}
}

func (n *delayedSuccess) Execute(*node.NodeContext) (node.NodeExecutionResult, error) {
	close(n.started)
	<-n.release
	return node.NodeExecutionResult{Handle: "success"}, nil
}

func TestStopDuringLastNode(t *testing.T) {
	const id = "stop-last"
	dir := t.TempDir()
	database, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	repo := workflow.NewRepository(database)
	if err := repo.SaveWorkflow(id, id, "{}", ""); err != nil {
		t.Fatal(err)
	}
	last := &delayedSuccess{started: make(chan struct{}), release: make(chan struct{})}
	meta := node.Meta{Type: "delayed-success", Tags: []string{"Trigger"}}
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec:            node.Spec{Meta: meta, Actions: []node.Action{{Type: "wait"}}},
		ExecutorFactory: func(node.Action) node.NodeExecutor { return last },
	})
	defer node.GlobalRegistry.Unregister(meta.Type)
	wf := workflow.Workflow{ID: id, Name: id, Nodes: []node.Node{
		{ID: "last", Meta: meta, Action: node.Action{Type: "wait"}},
	}}
	stream := workflow.NewWorkflowEventStream()
	sub, events := stream.Subscribe(id)
	defer stream.Unsubscribe(id, sub)
	globalSub, globalEvents := stream.SubscribeGlobal()
	defer stream.UnsubscribeGlobal(globalSub)
	runtime := workflow.NewRuntimeService(workflow.NewWorkflowService(nil), repo, stream, dir)
	handler := &WorkflowHandler{runtime: runtime}
	router := gin.New()
	router.POST("/api/workflows/:id/stop", handler.StopWorkflow)
	router.GET("/api/workflows/:id/status", handler.WorkflowStatus)

	done := make(chan error, 1)
	go func() {
		_, err := runtime.RunWorkflowAndWait(t.Context(), wf)
		done <- err
	}()
	select {
	case <-last.started:
	case err := <-done:
		t.Fatalf("workflow ended before reaching last node: %v", err)
	case <-time.After(3 * time.Second):
		close(last.release)
		t.Fatal("last node did not start")
	}

	// Both tabs request Stop while the executor is finishing a non-cancellable operation.
	var requests sync.WaitGroup
	for range 2 {
		requests.Go(func() {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest("POST", "/api/workflows/"+id+"/stop", nil))
			if response.Code != 200 {
				t.Errorf("stop returned %d: %s", response.Code, response.Body)
			}
		})
	}
	requests.Wait()
	checkStatus := func(want string) {
		t.Helper()
		info, err := repo.GetStatus(id)
		if err != nil || info.Status != want {
			t.Errorf("database status = %q, want %q (error %v)", info.Status, want, err)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest("GET", "/api/workflows/"+id+"/status", nil))
		var result struct{ Data workflow.WorkflowRunStatus }
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Data.Status != want {
			t.Errorf("status response = %s, want %q (error %v)", response.Body, want, err)
		}
	}
	checkStatus("running")
	if !runtime.IsRunning(id) || len(runtime.Running()) != 1 {
		t.Error("run disappeared before the executor returned")
	}
	close(last.release)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("run returned %v, want cancellation", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("workflow never finished")
	}
	checkStatus("stopped")
	if runtime.IsRunning(id) || len(runtime.Running()) != 0 {
		t.Error("run still listed after cancellation")
	}
	for name, ch := range map[string]<-chan workflow.SSEMessage{"workflow": events, "global": globalEvents} {
		var statuses []string
		for len(ch) > 0 {
			msg := <-ch
			if msg.Type == "status_update" {
				statuses = append(statuses, msg.Data.(map[string]any)["status"].(string))
			}
		}
		if !slices.Equal(statuses, []string{"running", "stopped"}) {
			t.Errorf("%s stream statuses = %v, want [running stopped]", name, statuses)
		}
	}
}

type mockRuntime struct {
	activityClosed chan struct{}
	workflow.RuntimeServicer
	status  func(id string) workflow.WorkflowRunStatus
	running func() []workflow.WorkflowRunStatus
}

func (m *mockRuntime) Status(id string) workflow.WorkflowRunStatus {
	return m.status(id)
}

func (m *mockRuntime) Running() []workflow.WorkflowRunStatus {
	return m.running()
}

type trackedStream struct {
	*workflow.WorkflowEventStream
	unsubscribed chan string
}

func (s *trackedStream) Unsubscribe(id, subID string) {
	s.WorkflowEventStream.Unsubscribe(id, subID)
	s.unsubscribed <- id
}

func (s *trackedStream) UnsubscribeGlobal(subID string) {
	s.WorkflowEventStream.UnsubscribeGlobal(subID)
	s.unsubscribed <- "global"
}

func TestWorkflowHandler_ReplaysOverflowBeforeTerminalStatus(t *testing.T) {
	const id = "slow-reader"
	stream := workflow.NewWorkflowEventStream()
	h := &WorkflowHandler{
		sse: stream,
		runtime: &mockRuntime{status: func(string) workflow.WorkflowRunStatus {
			// The subscription already exists, but the HTTP writer is still
			// preparing the snapshot. No further event can wake it after done.
			for i := range 2100 {
				stream.Send(id, workflow.SSEMessage{Type: "log_entry", Data: i})
			}
			stream.Send(id, workflow.SSEMessage{Type: "status_update", Data: map[string]any{
				"id": id, "status": "done",
			}})
			return workflow.WorkflowRunStatus{ID: id, Status: "running"}
		}},
	}
	router := gin.New()
	router.GET("/events/:id", h.SSEStream)
	server := httptest.NewServer(router)
	defer server.Close()
	client := server.Client()
	client.Timeout = 5 * time.Second
	resp, err := client.Get(server.URL + "/events/" + id)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewScanner(resp.Body)
	count := 0
	for reader.Scan() {
		data, ok := strings.CutPrefix(reader.Text(), "data:")
		if !ok {
			continue
		}
		if strings.HasPrefix(data, "{") {
			var status workflow.WorkflowRunStatus
			if err := json.Unmarshal([]byte(data), &status); err != nil {
				t.Fatal(err)
			}
			if status.Status == "done" {
				if count != 2100 {
					t.Fatalf("received done after %d logs", count)
				}
				return
			}
			continue
		}
		var index int
		if err := json.Unmarshal([]byte(data), &index); err != nil || index != count {
			t.Fatalf("log %d: got %q (error %v)", count, data, err)
		}
		count++
	}
	t.Fatalf("missing final status after %d logs: %v", count, reader.Err())
}

func TestWorkflowHandler_SSEInitialSyncAndDisconnect(t *testing.T) {
	gin.SetMode(gin.TestMode)
	running := []workflow.WorkflowRunStatus{
		{ID: "wf-1", Status: "running"},
		{ID: "wf-2", Status: "running"},
	}
	stream := &trackedStream{workflow.NewWorkflowEventStream(), make(chan string, 2)}
	h := &WorkflowHandler{
		runtime: &mockRuntime{
			status:  func(id string) workflow.WorkflowRunStatus { return running[0] },
			running: func() []workflow.WorkflowRunStatus { return running },
		},
		sse: stream,
	}
	router := gin.New()
	router.GET("/api/workflows/:id/events", h.SSEStream)
	router.GET("/api/workflows/status", h.WorkflowsStatus)
	server := httptest.NewServer(router)
	defer server.Close()

	// No live messages are sent. Both snapshots must arrive before the 30s heartbeat.
	client := server.Client()
	client.Timeout = 3 * time.Second
	for _, tc := range []struct {
		path string
		id   string
		want []workflow.WorkflowRunStatus
	}{
		{"/api/workflows/wf-1/events", "wf-1", running[:1]},
		{"/api/workflows/status", "global", running},
	} {
		t.Run(tc.id, func(t *testing.T) {
			resp, err := client.Get(server.URL + tc.path)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			scanner := bufio.NewScanner(resp.Body)
			for _, status := range tc.want {
				data, err := json.Marshal(status)
				if err != nil {
					t.Fatal(err)
				}
				for _, line := range []string{"event:status_update", "data:" + string(data), ""} {
					if !scanner.Scan() || strings.TrimSpace(scanner.Text()) != line {
						t.Fatalf("expected %q, received %q (error %v)", line, scanner.Text(), scanner.Err())
					}
				}
			}
			resp.Body.Close()
			select {
			case id := <-stream.unsubscribed:
				if id != tc.id {
					t.Fatalf("unsubscribed %q, want %q", id, tc.id)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("subscriber still registered after disconnect")
			}
		})
	}
}

func (m *mockRuntime) Snapshots() []workflow.WorkflowRunStatus { return m.running() }

func (m *mockRuntime) SubscribeActivity(id string) (<-chan workflow.NodeActivity, func()) {
	ch := make(chan workflow.NodeActivity, 1)
	ch <- workflow.NodeActivity{ID: id, RunID: "current", Seq: 9, NodeID: "waiting-" + id}
	return ch, func() { close(m.activityClosed) }
}

func TestCombinedStreamIsolatesEditorLogs(t *testing.T) {
	closed := make(chan struct{})
	stream := &trackedStream{workflow.NewWorkflowEventStream(), make(chan string, 2)}
	h := &WorkflowHandler{runtime: &mockRuntime{activityClosed: closed, running: func() []workflow.WorkflowRunStatus {
		return []workflow.WorkflowRunStatus{{ID: "a", Status: "running", RunID: "current", Seq: 8}}
	}}, sse: stream}
	router := gin.New()
	router.GET("/status", h.WorkflowsStatus)
	server := httptest.NewServer(router)
	defer server.Close()
	client := server.Client()
	client.Timeout = 3 * time.Second
	resp, err := client.Get(server.URL + "/status?snapshot=1&workflow_id=a&activity=1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	reader := bufio.NewScanner(resp.Body)
	check := func(event, data string) {
		t.Helper()
		if !reader.Scan() || reader.Text() != "event:"+event || !reader.Scan() || !strings.Contains(reader.Text(), data) || !reader.Scan() || reader.Text() != "" {
			t.Fatalf("want %s with %s, got %q (%v)", event, data, reader.Text(), reader.Err())
		}
	}
	check("status_snapshot", "current")
	check("node_activity", "waiting-a")
	stream.Send("b", workflow.SSEMessage{Type: "log_entry", Data: "foreign"})
	stream.Send("a", workflow.SSEMessage{Type: "status_update", Data: "redundant"})
	stream.Send("a", workflow.SSEMessage{Type: "log_entry", Data: "local"})
	check("log_entry", "local")
	stream.SendGlobal(workflow.SSEMessage{Type: "status_update", Data: "global"})
	check("status_update", "global")
	resp.Body.Close()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("activity subscription leaked")
	}
	for range 2 {
		select {
		case <-stream.unsubscribed:
		case <-time.After(3 * time.Second):
			t.Fatal("subscription leaked")
		}
	}
}

func TestBuiltinVariablesHandler(t *testing.T) {
	h := &WorkflowHandler{}
	router := gin.New()
	router.GET("/api/nodes/variables", h.BuiltinVariables)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/nodes/variables", nil))
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		OK   bool                       `json:"ok"`
		Data []node.BuiltinVariableSpec `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if !resp.OK || len(resp.Data) < 2 {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp.Data[0].Name != "ek_datetime" {
		t.Fatalf("first variable = %q, want %q", resp.Data[0].Name, "ek_datetime")
	}
	if resp.Data[1].Name != "ek_random" {
		t.Fatalf("second variable = %q, want %q", resp.Data[1].Name, "ek_random")
	}
}
