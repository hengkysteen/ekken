package workflow

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"ekken/internal/features/workflow/node"
)

type recordingObserver struct {
	MockObserver
	nodes []string
}

func (o *recordingObserver) OnNodeActivity(_, id string) {
	o.nodes = append(o.nodes, id)
}

func TestActivityFollowsRecoveryLoopAndClearsOnPanic(t *testing.T) {
	observer := &recordingObserver{}
	iteration := 0
	registry := &MockRegistry{Executors: map[string]node.NodeExecutor{
		"fail": &MockExecutor{ExecuteFunc: func(*node.NodeContext) (node.NodeExecutionResult, error) {
			return node.NodeExecutionResult{}, errors.New("go to recovery")
		}},
		"recover": &MockExecutor{ExecuteFunc: func(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
			iteration++
			if iteration == 2 {
				panic("test executor failure")
			}
			ctx.IsLooping = true
			return node.NodeExecutionResult{}, nil
		}},
	}}
	wf := Workflow{ID: "activity-loop", Nodes: []node.Node{
		{Meta: node.Meta{Type: "fail"}},
		{ID: "recovery", Meta: node.Meta{Type: "recover"}},
	}, Edges: []node.Edge{{Source: "node-0", SourceHandle: "error", Target: "recovery"}}}
	defer node.GlobalTracker.ClearWorkflow(wf.ID)
	err := New(observer, registry).Run(t.Context(), wf)
	want := []string{"node-0", "", "recovery", "", "node-0", "", "recovery", ""}
	if err == nil || !slices.Equal(observer.nodes, want) {
		t.Fatalf("activity=%q err=%v", observer.nodes, err)
	}
}

func TestActivitySnapshotCoalescingAndCleanup(t *testing.T) {
	const id = "editor"
	stream := NewWorkflowEventStream()
	service := NewRuntimeService(nil, nil, stream, t.TempDir())
	run := &activeRun{snapshot: WorkflowRunStatus{ID: id, Status: "running"}}
	if err := service.registerRun(run); err != nil {
		t.Fatal(err)
	}
	sub, logs := stream.Subscribe(id)
	defer stream.Unsubscribe(id, sub)
	for range cap(logs) {
		stream.Send(id, SSEMessage{Type: "log_entry"})
	}
	service.OnNodeActivity(id, "webhook")
	first, leave := service.SubscribeActivity(id)
	other, leaveOther := service.SubscribeActivity("other")
	if len(first) != 1 {
		t.Fatal("missing initial activity")
	}
	initial := <-first
	if initial.RunID != run.snapshot.RunID || initial.NodeID != "webhook" || initial.Seq <= run.snapshot.Seq {
		t.Fatalf("unexpected snapshot %+v", initial)
	}
	second, leaveSecond := service.SubscribeActivity(id)
	for range 5000 {
		service.OnNodeActivity(id, "fast")
		service.OnNodeActivity(id, "")
	}
	service.OnNodeActivity(id, "delay")
	if len(first) != 1 || len(second) != 1 || len(other) != 0 {
		t.Fatal("wrong pending activity across editors")
	}
	last := <-first
	if last != <-second || last.NodeID != "delay" || last.Seq <= initial.Seq {
		t.Fatalf("unexpected latest update %+v", last)
	}
	if len(stream.workflows[id][sub].pending.logs) != 0 {
		t.Fatal("activity took slots in the log backlog")
	}
	leave()
	service.OnNodeActivity(id, "")
	if len(first) != 0 || len(second) != 1 || (<-second).NodeID != "" {
		t.Fatal("second tab missed clear or first tab received late event")
	}
	leaveSecond()
	leaveOther()
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for range 100 {
				_, unsubscribe := service.SubscribeActivity(id)
				service.OnNodeActivity(id, "next")
				unsubscribe()
			}
		})
	}
	wg.Wait()
	if len(service.activitySubs) != 0 {
		t.Fatal("leaked activity subscription")
	}
}
