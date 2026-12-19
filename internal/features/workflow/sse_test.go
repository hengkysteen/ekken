package workflow

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ekken/internal/features/workflow/node"
)

func TestWorkflowStream_ReplayAfterOverflow(t *testing.T) {
	const id = "slow-editor"
	stream := NewWorkflowEventStream()
	slowID, slow := stream.Subscribe(id)
	defer stream.Unsubscribe(id, slowID)
	fastID, fast := stream.Subscribe(id)
	defer stream.Unsubscribe(id, fastID)
	db := &MockRuntimeDB{
		UpdateStatusFunc:  func(string, string, int) error { return nil },
		UpdateLastRunFunc: func(string, time.Time) error { return nil },
	}
	dir := t.TempDir()
	writeWorkflowLogFile(t, dir, id, "old log from a previous run\n")
	service := NewRuntimeService(&mockRuntimeWorkflowService{}, db, stream, dir)
	total := 3 * cap(slow)
	var fastLogs []string
	drainFast := func() {
		for len(fast) > 0 {
			msg := <-fast
			if msg.Type == "log_entry" {
				fastLogs = append(fastLogs, msg.Data.(LogEntry).Message)
			}
		}
	}
	large := strings.Repeat("x", 100_000)
	service.runner.registry = &MockRegistry{Executors: map[string]node.NodeExecutor{
		"burst": &MockExecutor{ExecuteFunc: func(*node.NodeContext) (node.NodeExecutionResult, error) {
			for i := range total {
				service.OnLog(id, "info", fmt.Sprint(i), "")
				drainFast()
			}
			service.OnLog(id, "info", "large", large)
			return node.NodeExecutionResult{Handle: "success"}, nil
		}},
	}}
	wf := Workflow{ID: id, Nodes: []node.Node{{ID: "burst", Meta: node.Meta{Type: "burst"}}}}
	if _, err := service.RunWorkflowAndWait(t.Context(), wf); err != nil {
		t.Fatal(err)
	}
	drainFast()
	if len(fastLogs) < total || len(slow) != cap(slow) {
		t.Fatalf("expected fast delivery and full slow queue, got %d logs and queue size %d", len(fastLogs), len(slow))
	}
	pending := stream.workflows[id][slowID].pending
	if pending == nil || len(pending.logs) != 1 || pending.logs[0].Data != nil {
		t.Fatal("expected one file range with no retained log payloads")
	}

	var slowLogs, statuses []string
	for len(slow) > 0 {
		msg := <-slow
		msg.Deliver(func(event SSEMessage) bool {
			switch event.Type {
			case "log_entry":
				log := event.Data.(LogEntry)
				if log.Message == "large" && log.Raw != large {
					t.Fatal("large raw payload was truncated")
				}
				slowLogs = append(slowLogs, log.Message)
			case "status_update":
				status := event.Data.(map[string]any)["status"].(string)
				if status == "done" && len(slowLogs) != len(fastLogs) {
					t.Fatal("done preceded the last log")
				}
				statuses = append(statuses, status)
			}
			return true
		})
	}
	if !slices.Equal(slowLogs, fastLogs) || !slices.Equal(statuses, []string{"running", "done"}) {
		t.Fatalf("replay differs: slow=%d fast=%d statuses=%v", len(slowLogs), len(fastLogs), statuses)
	}
}

func TestGlobalStream_OverflowKeepsLatestStatusPerWorkflow(t *testing.T) {
	stream := NewGlobalEventStream()
	id, events := stream.Subscribe()
	defer stream.Unsubscribe(id)
	for range cap(events) {
		stream.Send(SSEMessage{Type: "fill"})
	}
	send := func(id, status string) {
		stream.Send(SSEMessage{Type: "status_update", Data: map[string]any{"id": id, "status": status}})
	}
	send("a", "running")
	send("b", "error")
	send("a", "stopped")
	var statuses []string
	for len(events) > 0 {
		msg := <-events
		msg.Deliver(func(event SSEMessage) bool {
			if event.Type == "status_update" {
				data := event.Data.(map[string]any)
				statuses = append(statuses, fmt.Sprint(data["id"], "/", data["status"]))
				if len(statuses) == 1 {
					// A new run can publish while the old batch is being written.
					send("a", "running")
				}
			}
			return true
		})
	}
	if len(statuses) != 3 || statuses[2] != "a/running" ||
		!slices.Contains(statuses, "a/stopped") || !slices.Contains(statuses, "b/error") {
		t.Fatalf("unexpected status delivery: %v", statuses)
	}
}

func TestWorkflowEventStream_Individual(t *testing.T) {
	sse := NewWorkflowEventStream()
	wfID := "wf-1"

	// Use case: multiple subscribers for one workflow.
	sub1ID, ch1 := sse.Subscribe(wfID)
	sub2ID, ch2 := sse.Subscribe(wfID)

	if sub1ID == sub2ID {
		t.Errorf("SubIDs should be unique, got both %s", sub1ID)
	}

	msg := SSEMessage{Type: "status", Data: "running"}
	sse.Send(wfID, msg)

	// Both subscribers should receive the same message.
	for i, ch := range []<-chan SSEMessage{ch1, ch2} {
		select {
		case received := <-ch:
			if received.Data != msg.Data {
				t.Errorf("Ch%d expected %v, got %v", i+1, msg.Data, received.Data)
			}
		case <-time.After(100 * time.Millisecond):
			t.Errorf("Ch%d timeout waiting for message", i+1)
		}
	}

	// Use case: unsubscribe cleanup.
	sse.Unsubscribe(wfID, sub1ID)

	// Send another message.
	sse.Send(wfID, SSEMessage{Type: "status", Data: "updated"})

	// ch1 should not receive anything after unsubscribe.
	select {
	case msg := <-ch1:
		t.Errorf("Sub1 should not receive message after unsubscribe, got %v", msg)
	case <-time.After(50 * time.Millisecond):
		// Success: no message received.
	}

	// ch2 should still receive messages.
	select {
	case <-ch2:
		// Success.
	case <-time.After(100 * time.Millisecond):
		t.Error("Sub2 should still receive message")
	}
}

func TestWorkflowEventStream_Global(t *testing.T) {
	sse := NewWorkflowEventStream()

	// Use Case: Multiple Global Subscribers
	sub1ID, gch1 := sse.SubscribeGlobal()
	sub2ID, gch2 := sse.SubscribeGlobal()

	if sub1ID == sub2ID {
		t.Errorf("Global SubIDs should be unique, got both %s", sub1ID)
	}

	msg := SSEMessage{Type: "global_status", Data: "system_online"}
	sse.SendGlobal(msg)

	for i, ch := range []<-chan SSEMessage{gch1, gch2} {
		select {
		case received := <-ch:
			if received.Type != msg.Type {
				t.Errorf("Global Ch%d mismatch", i+1)
			}
		case <-time.After(100 * time.Millisecond):
			t.Errorf("Global Ch%d timeout", i+1)
		}
	}

	// Unsubscribe Global
	sse.UnsubscribeGlobal(sub1ID)
	sse.SendGlobal(SSEMessage{Type: "ping", Data: "pong"})

	select {
	case m := <-gch1:
		t.Errorf("Global Sub1 should not receive message after unsubscribe, got %v", m)
	case <-time.After(50 * time.Millisecond):
		// OK
	}
}

func TestWorkflowEventStream_NonBlocking(t *testing.T) {
	sse := NewWorkflowEventStream()
	wfID := "wf-block-test"

	_, slow := sse.Subscribe(wfID)
	for i := range cap(slow) {
		sse.Send(wfID, SSEMessage{Type: "log_entry", Data: i})
	}

	_, fast := sse.Subscribe(wfID)
	msg := SSEMessage{Type: "log_entry", Data: "must_reach_fast"}
	done := make(chan struct{})
	go func() {
		sse.Send(wfID, msg)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("full subscriber blocked Send")
	}
	select {
	case got := <-fast:
		if got != msg {
			t.Fatalf("fast subscriber got %+v, want %+v", got, msg)
		}
	default:
		t.Fatal("fast subscriber missed the message")
	}
}

func TestWorkflowEventStream_Finish(t *testing.T) {
	sse := NewWorkflowEventStream()
	id := "wf-finish"
	_, ch := sse.Subscribe(id)

	sse.Finish(id)

	// The channel should be closed.
	select {
	case _, ok := <-ch:
		if ok {
			t.Error("Channel should be closed after Finish")
		}
	case <-time.After(100 * time.Millisecond):
		t.Error("Timeout waiting for channel close")
	}
}

func TestWorkflowEventStream_LastSubscriberLeaves(t *testing.T) {
	sse := NewWorkflowEventStream()
	const id = "two-tabs"
	first, _ := sse.Subscribe(id)
	second, events := sse.Subscribe(id)
	sse.Unsubscribe(id, first)

	msg := SSEMessage{Type: "log_entry", Data: "still connected"}
	sse.Send(id, msg)
	select {
	case got := <-events:
		if got != msg {
			t.Fatalf("second tab received %+v, want %+v", got, msg)
		}
	default:
		t.Fatal("second tab lost its subscription")
	}
	sse.Unsubscribe(id, second)
	sse.Send(id, msg)
	if len(sse.workflows) != 0 {
		t.Fatal("empty workflow stream retained after last unsubscribe")
	}
}

func TestWorkflowEventStream_ConcurrentFinish(t *testing.T) {
	sse := NewWorkflowEventStream()
	const id = "restart"
	for range 500 {
		_, original := sse.Subscribe(id)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				<-start
				sse.Send(id, SSEMessage{Type: "log_entry"})
			})
		}
		wg.Go(func() {
			<-start
			subID, _ := sse.Subscribe(id)
			sse.Unsubscribe(id, subID)
		})
		wg.Go(func() {
			<-start
			sse.Finish(id)
		})
		close(start)
		wg.Wait()

		// Finish closes the original subscription after any in-flight sends.
		for len(original) > 0 {
			<-original
		}
		select {
		case _, open := <-original:
			if open {
				t.Fatal("original subscription still open")
			}
		default:
			t.Fatal("Finish left a subscriber waiting")
		}
		if len(sse.workflows) != 0 {
			t.Fatal("concurrent subscription left an empty stream")
		}
	}
}
