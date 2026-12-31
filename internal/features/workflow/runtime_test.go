package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"ekken/internal/features/credential"
	"ekken/internal/features/workflow/node"
)

type MockRuntimeDB struct {
	UpdateStatusFunc  func(id, status string, iteration int) error
	UpdateLastRunFunc func(id string, lastRunAt time.Time) error
	GetStatusFunc     func(id string) (WorkflowStatusInfo, error)
}

func (m *MockRuntimeDB) UpdateStatus(id, status string, iteration int) error {
	return m.UpdateStatusFunc(id, status, iteration)
}
func (m *MockRuntimeDB) UpdateLastRun(id string, lastRunAt time.Time) error {
	return m.UpdateLastRunFunc(id, lastRunAt)
}
func (m *MockRuntimeDB) GetStatus(id string) (WorkflowStatusInfo, error) {
	return m.GetStatusFunc(id)
}

type MockEventStreamer struct {
	SendFunc       func(id string, msg SSEMessage)
	SendGlobalFunc func(msg SSEMessage)
}

func (m *MockEventStreamer) Send(id string, msg SSEMessage) { m.SendFunc(id, msg) }
func (m *MockEventStreamer) SendGlobal(msg SSEMessage) {
	if m.SendGlobalFunc != nil {
		m.SendGlobalFunc(msg)
	}
}

func TestWorkflowLogoutRefresh(t *testing.T) {
	var events []string
	stream := &MockEventStreamer{
		SendFunc: func(string, SSEMessage) {},
		SendGlobalFunc: func(msg SSEMessage) {
			events = append(events, msg.Type)
		},
	}
	service := NewRuntimeService(nil, nil, stream, t.TempDir())
	executor := &MockExecutor{}
	service.runner.registry = &MockRegistry{Executors: map[string]node.NodeExecutor{"connector": executor}}
	def := node.Node{ID: "node", Meta: node.Meta{Type: "connector"}}
	for _, failure := range []error{
		context.DeadlineExceeded,
		errors.New("connection failed"),
		fmt.Errorf("wrapped: %w", credential.ErrConnectorSessionInvalidated),
	} {
		executor.ExecuteFunc = func(*node.NodeContext) (node.NodeExecutionResult, error) {
			return node.NodeExecutionResult{}, failure
		}
		ctx := node.NewRunnerContext(&node.NodeContext{Context: t.Context()})
		service.runner.executeSingleNode("workflow", def.ID, &def, ctx, 1)
	}
	if !slices.Equal(events, []string{"connector_session_invalidated"}) {
		t.Fatalf("unexpected global events: %v", events)
	}
}

func TestRuntimeService_Status(t *testing.T) {
	mockDB := &MockRuntimeDB{
		GetStatusFunc: func(id string) (WorkflowStatusInfo, error) {
			return WorkflowStatusInfo{Status: "done", Iteration: 5}, nil
		},
	}
	mockSSE := &MockEventStreamer{}
	// MockWorkflowStore is already defined in workflows_test.go (same package)
	// But I need a MockWorkflowService (which is WorkflowServicer)

	service := NewRuntimeService(nil, mockDB, mockSSE, "/tmp")
	status := service.Status("wf-1")

	if status.Status != "done" {
		t.Errorf("expected done, got %s", status.Status)
	}
	if status.Iteration != 5 {
		t.Errorf("expected 5, got %d", status.Iteration)
	}
}

func TestRuntimeService_ReconcilesStaleRunningStatus(t *testing.T) {
	storedStatus := "running"
	mockDB := &MockRuntimeDB{
		GetStatusFunc: func(id string) (WorkflowStatusInfo, error) {
			return WorkflowStatusInfo{Status: storedStatus, Iteration: 3}, nil
		},
		UpdateStatusFunc: func(id, status string, iteration int) error {
			storedStatus = status
			return nil
		},
	}
	mockSSE := &MockEventStreamer{
		SendFunc: func(id string, msg SSEMessage) {},
	}

	service := NewRuntimeService(nil, mockDB, mockSSE, t.TempDir())

	// Stop should reconcile stale "running" status in DB without returning an error.
	if err := service.Stop("wf-stale"); err != nil {
		t.Fatalf("expected stale Stop to succeed, got %v", err)
	}
	if storedStatus != "stopped" {
		t.Fatalf("expected storedStatus to be reconciled to stopped, got %q", storedStatus)
	}

	// Status should also reconcile stale "running" status when not active in memory.
	storedStatus = "running"
	st := service.Status("wf-stale")
	if st.Status != "stopped" {
		t.Fatalf("expected Status to return stopped for stale DB status, got %q", st.Status)
	}
	if storedStatus != "stopped" {
		t.Fatalf("expected Status to update DB to stopped, got %q", storedStatus)
	}
}

func TestRuntimeService_StaleStatusReadCannotStopNewRun(t *testing.T) {
	const id = "restart"
	readStarted := make(chan struct{})
	resume := make(chan struct{})
	db := &MockRuntimeDB{
		GetStatusFunc: func(string) (WorkflowStatusInfo, error) {
			close(readStarted)
			<-resume
			return WorkflowStatusInfo{Status: "running"}, nil
		},
		UpdateStatusFunc: func(_ string, status string, _ int) error {
			t.Errorf("stale read wrote %q over new run", status)
			return nil
		},
	}
	service := NewRuntimeService(nil, db, NewWorkflowEventStream(), t.TempDir())
	result := make(chan WorkflowRunStatus, 1)
	go func() { result <- service.Status(id) }()
	<-readStarted
	current := WorkflowRunStatus{ID: id, Name: "New run", Status: "running"}
	registered := &activeRun{snapshot: current}
	err := service.registerRun(registered)
	close(resume)
	if err != nil {
		t.Fatal(err)
	}
	if got := <-result; got != registered.snapshot {
		t.Fatalf("status = %+v, want %+v", got, current)
	}
}

func TestRuntimeService_DeleteLogs(t *testing.T) {
	tempDir := t.TempDir()
	mockDB := &MockRuntimeDB{}
	mockSSE := &MockEventStreamer{
		SendFunc: func(id string, msg SSEMessage) {},
	}

	service := NewRuntimeService(nil, mockDB, mockSSE, tempDir)
	wfID := "wf-test-delete"

	// 1. Create a dummy log file
	logFolder := filepath.Join(tempDir, "logs", "workflow")
	os.MkdirAll(logFolder, 0755)
	logFile := filepath.Join(logFolder, wfID+".txt")
	err := os.WriteFile(logFile, []byte("test log content"), 0644)
	if err != nil {
		t.Fatalf("failed to create test log file: %v", err)
	}

	// 2. Add to in-memory cache
	service.OnLog(wfID, "info", "test message", "")

	// 3. Verify file exists
	if _, err := os.Stat(logFile); os.IsNotExist(err) {
		t.Fatal("log file should exist before deletion")
	}

	// 4. Call DeleteLogs
	err = service.DeleteLogs(wfID)
	if err != nil {
		t.Errorf("DeleteLogs failed: %v", err)
	}

	// 5. Verify file is gone
	if _, err := os.Stat(logFile); err == nil {
		t.Error("log file should have been deleted")
	}

	// 6. Verify cache is cleared (check memory cache directly if possible, or via Logs() method)
	logs := service.Logs(wfID)
	if len(logs) > 0 {
		t.Error("cache should be empty after deletion")
	}
}

func TestRuntimeService_LogsReturnsLast500FromFile(t *testing.T) {
	tempDir := t.TempDir()
	service := NewRuntimeService(nil, &MockRuntimeDB{}, &MockEventStreamer{}, tempDir)
	wfID := "wf-log-window"

	var b strings.Builder
	for i := 0; i < 600; i++ {
		entry := LogEntry{
			Time:    time.Date(2026, 5, 24, 10, 0, i%60, 0, time.UTC),
			Level:   "info",
			Message: fmt.Sprintf("entry-%03d", i),
		}
		data, err := json.Marshal(entry)
		if err != nil {
			t.Fatalf("failed to marshal log entry: %v", err)
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	writeWorkflowLogFile(t, tempDir, wfID, b.String())

	logs := service.Logs(wfID)
	if len(logs) != 500 {
		t.Fatalf("len(logs) = %d, want 500", len(logs))
	}
	if logs[0].Message != "entry-100" {
		t.Fatalf("first returned log = %q, want entry-100", logs[0].Message)
	}
	if logs[len(logs)-1].Message != "entry-599" {
		t.Fatalf("last returned log = %q, want entry-599", logs[len(logs)-1].Message)
	}
}

func TestRuntimeService_LogsReadsLineLargerThanScannerLimit(t *testing.T) {
	tempDir := t.TempDir()
	service := NewRuntimeService(nil, &MockRuntimeDB{}, &MockEventStreamer{}, tempDir)
	wfID := "wf-large-log-line"
	largeRaw := strings.Repeat("x", 70*1024)
	entry := LogEntry{
		Time:    time.Date(2026, 5, 24, 10, 0, 0, 0, time.UTC),
		Level:   "debug",
		Message: "large raw",
		Raw:     largeRaw,
	}
	data, err := json.Marshal(entry)
	if err != nil {
		t.Fatalf("failed to marshal log entry: %v", err)
	}
	writeWorkflowLogFile(t, tempDir, wfID, string(data)+"\n")

	logs := service.Logs(wfID)
	if len(logs) != 1 {
		t.Fatalf("len(logs) = %d, want 1", len(logs))
	}
	if logs[0].Raw != largeRaw {
		t.Fatalf("raw length = %d, want %d", len(logs[0].Raw), len(largeRaw))
	}
}

func TestRuntimeService_LogsParsesJSONLAndOldTextFormatAndSkipsEmptyLines(t *testing.T) {
	tempDir := t.TempDir()
	service := NewRuntimeService(nil, &MockRuntimeDB{}, &MockEventStreamer{}, tempDir)
	wfID := "wf-mixed-log-format"
	jsonEntry := LogEntry{
		Time:    time.Date(2026, 5, 24, 10, 0, 0, 0, time.UTC),
		Level:   "info",
		Message: "json line",
	}
	data, err := json.Marshal(jsonEntry)
	if err != nil {
		t.Fatalf("failed to marshal log entry: %v", err)
	}
	content := "\n" +
		string(data) + "\n" +
		"[2026-04-26 13:09:47.763] [INFO] old line | RAW: old raw\n" +
		"   \n"
	writeWorkflowLogFile(t, tempDir, wfID, content)

	logs := service.Logs(wfID)
	if len(logs) != 2 {
		t.Fatalf("len(logs) = %d, want 2", len(logs))
	}
	if logs[0].Message != "json line" {
		t.Fatalf("first message = %q, want json line", logs[0].Message)
	}
	if logs[1].Level != "info" || logs[1].Message != "old line" || logs[1].Raw != "old raw" {
		t.Fatalf("old format log parsed as %+v", logs[1])
	}
}

func writeWorkflowLogFile(t *testing.T, dataDir, wfID, content string) {
	t.Helper()
	logFolder := filepath.Join(dataDir, "logs", "workflow")
	if err := os.MkdirAll(logFolder, 0755); err != nil {
		t.Fatalf("failed to create log folder: %v", err)
	}
	logFile := filepath.Join(logFolder, wfID+".txt")
	if err := os.WriteFile(logFile, []byte(content), 0644); err != nil {
		t.Fatalf("failed to write log file: %v", err)
	}
}

type mockRuntimeWorkflowService struct {
	WorkflowService
	items map[string]Workflow
}

func (m *mockRuntimeWorkflowService) Get(id string) (Workflow, []byte, error) {
	wf, ok := m.items[id]
	if !ok {
		return Workflow{}, nil, ErrWorkflowNotFound
	}
	return wf, nil, nil
}

func (m *mockRuntimeWorkflowService) ValidateForRun(wf Workflow) node.ValidationResult {
	return node.ValidationResult{Valid: true}
}

func TestRuntimeService_StreamSurvivesImmediateRestart(t *testing.T) {
	dataDir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		db := &MockRuntimeDB{
			UpdateStatusFunc:  func(string, string, int) error { return nil },
			UpdateLastRunFunc: func(string, time.Time) error { return nil },
		}
		stream := NewWorkflowEventStream()
		service := NewRuntimeService(&mockRuntimeWorkflowService{}, db, stream, dataDir)
		service.runner.registry = &MockRegistry{Executors: map[string]node.NodeExecutor{
			"wait": &MockExecutor{ExecuteFunc: func(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
				// Advance past the old run's two-second cleanup deadline.
				time.Sleep(3 * time.Second)
				return node.NodeExecutionResult{Handle: "success"}, nil
			}},
		}}
		wf := Workflow{ID: "restart"}
		if _, err := service.RunWorkflowAndWait(t.Context(), wf); err != nil {
			t.Fatal(err)
		}
		subID, events := stream.Subscribe(wf.ID)
		defer stream.Unsubscribe(wf.ID, subID)
		wf.Nodes = []node.Node{{ID: "second", Meta: node.Meta{Type: "wait"}}}
		if _, err := service.RunWorkflowAndWait(t.Context(), wf); err != nil {
			t.Fatal(err)
		}

		var sawOutput, sawDone bool
		for len(events) > 0 {
			msg := <-events
			switch msg.Type {
			case "log_entry":
				if msg.Data.(LogEntry).Message == "[Node] Output handle: success" {
					sawOutput = true
				}
			case "status_update":
				if msg.Data.(map[string]any)["status"] == "done" {
					sawDone = true
				}
			}
		}
		if !sawOutput || !sawDone {
			t.Fatalf("missing events after restart: output=%t done=%t", sawOutput, sawDone)
		}
	})
}

func TestRuntimeService_PublishesOneTerminalStatus(t *testing.T) {
	for _, tc := range []struct {
		name     string
		failures int
		want     string
	}{
		{"success", 0, "done"},
		{"retry succeeds", 1, "done"},
		{"retry exhausted", 2, "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var writes []string
			db := &MockRuntimeDB{
				UpdateStatusFunc: func(_ string, status string, _ int) error {
					writes = append(writes, status)
					return nil
				},
				UpdateLastRunFunc: func(string, time.Time) error { return nil },
			}
			stream := NewWorkflowEventStream()
			service := NewRuntimeService(&mockRuntimeWorkflowService{}, db, stream, t.TempDir())
			attempts := 0
			service.runner.registry = &MockRegistry{Executors: map[string]node.NodeExecutor{
				"test": &MockExecutor{ExecuteFunc: func(*node.NodeContext) (node.NodeExecutionResult, error) {
					attempts++
					if attempts <= tc.failures {
						return node.NodeExecutionResult{}, errors.New("test failure")
					}
					return node.NodeExecutionResult{Handle: "success"}, nil
				}},
			}}
			wf := Workflow{ID: "status", Nodes: []node.Node{{
				ID: "last", Meta: node.Meta{Type: "test"},
				Action: node.Action{Fields: []node.NodeField{
					{Key: "retry_count", Value: 1.0},
					{Key: "retry_delay", Value: 0.001},
				}},
			}}}
			_, err := service.RunWorkflowAndWait(t.Context(), wf)
			if (err != nil) != (tc.want == "error") {
				t.Fatalf("run returned %v, expected status %q", err, tc.want)
			}
			if !slices.Equal(writes, []string{"running", tc.want}) {
				t.Fatalf("status writes = %v, want [running %s]", writes, tc.want)
			}
		})
	}
}

func TestRuntimeService_RunByIDAndWaitReturnsVariablesAndCleansUp(t *testing.T) {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta:          node.Meta{Type: "test-wait-trigger", Tags: []string{"Trigger"}},
			DefaultAction: "emit",
			Actions: []node.Action{
				{
					Type:         "emit",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
				},
			},
			OutputHandles: []string{"success"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &MockExecutor{
				ExecuteFunc: func(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
					return node.NodeExecutionResult{
						Handle:   "success",
						Response: map[string]any{"ok": true, "msg": "from-child"},
						Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					}, nil
				},
			}
		},
	})
	defer node.GlobalRegistry.Unregister("test-wait-trigger")

	wf := Workflow{
		ID:   "wf-child-wait",
		Name: "Child Wait",
		Nodes: []node.Node{
			{
				Meta:   node.Meta{Type: "test-wait-trigger"},
				ID:     "n1",
				Action: node.Action{Type: "emit", ResponseVar: "child.emit_1"},
			},
		},
	}

	mockDB := &MockRuntimeDB{
		UpdateStatusFunc:  func(id, status string, iteration int) error { return nil },
		UpdateLastRunFunc: func(id string, lastRunAt time.Time) error { return nil },
		GetStatusFunc:     func(id string) (WorkflowStatusInfo, error) { return WorkflowStatusInfo{Status: "idle"}, nil },
	}
	mockSSE := &MockEventStreamer{
		SendFunc:       func(id string, msg SSEMessage) {},
		SendGlobalFunc: func(msg SSEMessage) {},
	}
	wfSvc := &mockRuntimeWorkflowService{items: map[string]Workflow{wf.ID: wf}}
	service := NewRuntimeService(wfSvc, mockDB, mockSSE, t.TempDir())

	vars, err := service.RunByIDAndWait(context.Background(), wf.ID)
	if err != nil {
		t.Fatalf("RunByIDAndWait failed: %v", err)
	}
	emitted, ok := vars["child.emit_1"].(map[string]any)
	if !ok || emitted["msg"] != "from-child" {
		t.Fatalf("child.emit_1 = %#v, want map with msg=from-child", vars["child.emit_1"])
	}
	if service.IsRunning(wf.ID) {
		t.Fatal("expected workflow to be cleaned up from active runs after RunByIDAndWait returns")
	}

	// Verify immediate re-run works without "already running" race.
	if _, err := service.RunByIDAndWait(context.Background(), wf.ID); err != nil {
		t.Fatalf("second RunByIDAndWait failed: %v", err)
	}
}

func TestRuntimeService_RunByIDAndWaitRespectsContextCancel(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})

	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta:          node.Meta{Type: "test-blocking-trigger", Tags: []string{"Trigger"}},
			DefaultAction: "block",
			Actions:       []node.Action{{Type: "block"}},
			OutputHandles: []string{"success"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &MockExecutor{
				ExecuteFunc: func(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
					close(started)
					<-ctx.Stop
					close(stopped)
					return node.NodeExecutionResult{}, node.ErrNodeStopped
				},
			}
		},
	})
	defer node.GlobalRegistry.Unregister("test-blocking-trigger")

	wf := Workflow{
		ID:   "wf-child-cancel",
		Name: "Child Cancel",
		Nodes: []node.Node{
			{Meta: node.Meta{Type: "test-blocking-trigger"}, ID: "n1", Action: node.Action{Type: "block"}},
		},
	}

	mockDB := &MockRuntimeDB{
		UpdateStatusFunc:  func(id, status string, iteration int) error { return nil },
		UpdateLastRunFunc: func(id string, lastRunAt time.Time) error { return nil },
		GetStatusFunc:     func(id string) (WorkflowStatusInfo, error) { return WorkflowStatusInfo{Status: "idle"}, nil },
	}
	mockSSE := &MockEventStreamer{
		SendFunc:       func(id string, msg SSEMessage) {},
		SendGlobalFunc: func(msg SSEMessage) {},
	}
	wfSvc := &mockRuntimeWorkflowService{items: map[string]Workflow{wf.ID: wf}}
	service := NewRuntimeService(wfSvc, mockDB, mockSSE, t.TempDir())

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := service.RunByIDAndWait(ctx, wf.ID)
		errCh <- err
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("child workflow did not start in time")
	}

	cancel()

	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RunByIDAndWait did not return after context cancel")
	}

	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("child workflow was not stopped when parent context was canceled")
	}

	if service.IsRunning(wf.ID) {
		t.Fatal("expected child workflow to be cleaned up from active runs before RunByIDAndWait returned on cancel")
	}
}

func TestRunIdentityAndDelayedStop(t *testing.T) {
	dir := t.TempDir()
	synctest.Test(t, func(t *testing.T) {
		db := &MockRuntimeDB{
			UpdateStatusFunc:  func(string, string, int) error { return nil },
			UpdateLastRunFunc: func(string, time.Time) error { return nil },
		}
		stream := NewWorkflowEventStream()
		service := NewRuntimeService(&mockRuntimeWorkflowService{}, db, stream, dir)
		const id = "repeat"
		wf := Workflow{ID: id}
		var previous WorkflowRunStatus
		for range 100 {
			sub, events := stream.Subscribe(id)
			run, err := service.startWorkflow(wf)
			if err != nil {
				t.Fatal(err)
			}
			active := service.Status(id)
			if active.RunID == "" || active.RunID == previous.RunID || active.Seq <= previous.Seq {
				t.Fatalf("invalid new run %+v after %+v", active, previous)
			}
			if err := service.RunWorkflow(wf); err == nil {
				t.Fatal("duplicate Run accepted")
			}
			if previous.RunID != "" && service.StopRun(id, previous.RunID) == nil {
				t.Fatal("late Stop accepted for a different run")
			}
			if err := service.StopRun(id, active.RunID); err != nil {
				t.Fatal(err)
			}
			<-run.done
			final := service.Status(id)
			if final.Status != "stopped" || final.RunID != active.RunID || final.Seq <= active.Seq {
				t.Fatalf("invalid final state %+v", final)
			}
			if got := service.Snapshots(); len(got) != 1 || got[0] != final {
				t.Fatalf("snapshot %+v", got)
			}
			seq := active.Seq
			for len(events) > 0 {
				event := <-events
				var runID string
				var next int64
				switch data := event.Data.(type) {
				case LogEntry:
					runID, next = data.RunID, data.Seq
				case map[string]any:
					runID, next = data["run_id"].(string), data["seq"].(int64)
				}
				if runID != active.RunID || next <= seq {
					t.Fatalf("out of order event %+v", event)
				}
				seq = next
			}
			if seq != final.Seq {
				t.Fatal("terminal event missing")
			}
			stream.Unsubscribe(id, sub)
			if len(stream.workflows) != 0 {
				t.Fatal("leaked subscription")
			}
			previous = final
		}
	})
}
