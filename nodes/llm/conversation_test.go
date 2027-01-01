package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"ekken/internal/db"
	"ekken/internal/features/workflow"
	"ekken/internal/features/workflow/node"
)

type fixtureAction func(*node.NodeContext) (node.NodeExecutionResult, error)

func (f fixtureAction) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	return f(ctx)
}

func TestConversationHistoryAcrossRuns(t *testing.T) {
	for _, provider := range []string{actionCloudflareWorkersAI, actionNvidiaNIM} {
		t.Run(provider, func(t *testing.T) {
			dir := t.TempDir()
			var conversation, prompt string
			registry := node.NewRegistry()
			spec, _ := node.GlobalRegistry.GetSpec("llm")
			registry.Register(node.NodeRegistration{Spec: spec, ExecutorFactory: func(a node.Action) node.NodeExecutor { return &LLMNode{Action: a} }})
			// No response variable on the trigger. Only the intermediate node supplies the prompt.
			registry.Register(node.NodeRegistration{
				Spec: node.Spec{Meta: node.Meta{Type: "incoming", Tags: []string{"Trigger"}}},
				ExecutorFactory: func(node.Action) node.NodeExecutor {
					return fixtureAction(func(c *node.NodeContext) (node.NodeExecutionResult, error) {
						c.Metadata["plugin.event"] = map[string]any{"conversation_id": conversation}
						c.Variables["stale"] = map[string]any{"conversation_id": "wrong"}
						return node.NodeExecutionResult{}, nil
					})
				},
			})
			registry.Register(node.NodeRegistration{
				Spec: node.Spec{Meta: node.Meta{Type: "transform"}},
				ExecutorFactory: func(node.Action) node.NodeExecutor {
					return fixtureAction(func(*node.NodeContext) (node.NodeExecutionResult, error) {
						return node.NodeExecutionResult{Response: prompt, Type: &node.NodeResponseType{Mime: "text/plain"}}, nil
					})
				},
			})
			wf := workflow.Workflow{ID: "flow", Nodes: []node.Node{
				{ID: "in", Meta: node.Meta{Type: "incoming"}},
				{ID: "middle", Meta: node.Meta{Type: "transform"}, Action: node.Action{ResponseVar: "renamed"}},
				{ID: "out", Meta: node.Meta{Type: "llm"}, Action: node.Action{Type: provider, Fields: []node.NodeField{
					{Key: "api_key", Value: "test"}, {Key: "account_id", Value: "test"}, {Key: "api_token", Value: "test"},
					{Key: "history_enabled", Value: true}, {Key: "prompt", Value: "{{renamed}}"},
				}}},
			}, Edges: []node.Edge{{Source: "in", SourceHandle: "success", Target: "middle"}, {Source: "middle", SourceHandle: "success", Target: "out"}}}
			var sent []chatMessage
			withMockTransport(t, func(req *http.Request) (*http.Response, error) {
				var payload chatCompletionRequest
				if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				sent = payload.Messages
				if provider == actionCloudflareWorkersAI {
					return jsonResponse(200, map[string]any{"result": map[string]string{"response": "reply " + prompt}}), nil
				}
				return jsonResponse(200, map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": "reply " + prompt}}}}), nil
			})
			run := func(flow, id, text string, want ...chatMessage) {
				t.Helper()
				wf.ID, conversation, prompt = flow, id, text
				sent = nil
				if err := workflow.New(nil, registry).Run(t.Context(), wf); err != nil {
					t.Fatal(err)
				}
				want = append(want, chatMessage{Role: "user", Content: text})
				if !slices.Equal(sent, want) {
					t.Fatalf("got %+v, want %+v", sent, want)
				}
			}
			open := func() *db.DB {
				d, err := db.Open(dir)
				if err != nil {
					t.Fatal(err)
				}
				setHistoryStore(d)
				return d
			}
			d := open()
			defer func() { setHistoryStore(nil); d.Close() }()
			run("flow", "A", "one")
			run("flow", "B", "two")
			run("other", "A", "isolated")
			run("flow", "A", "three", chatMessage{"user", "one"}, chatMessage{"assistant", "reply one"})
			d.Close()
			d = open()
			run("flow", "B", "four", chatMessage{"user", "two"}, chatMessage{"assistant", "reply two"})
			run("flow", "A", "five", chatMessage{"user", "one"}, chatMessage{"assistant", "reply one"}, chatMessage{"user", "three"}, chatMessage{"assistant", "reply three"})
		})
	}
}

func TestHistoryRequiresEventIdentity(t *testing.T) {
	withTempHistoryDB(t)
	calls := 0
	withMockTransport(t, func(*http.Request) (*http.Response, error) {
		calls++
		if calls > 1 {
			return jsonResponse(200, map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": "answer"}}}}), nil
		}
		return jsonResponse(200, map[string]any{"choices": []any{}}), nil
	})
	fields := []node.NodeField{{Key: "api_key", Value: "test"}, {Key: "prompt", Value: "test"}, {Key: "history_enabled", Value: true}, {Key: "history_window", Value: 5}}
	n := LLMNode{Action: node.Action{Type: actionNvidiaNIM, Fields: fields}}
	nc := &node.NodeContext{WorkflowID: "flow", Variables: map[string]any{"chat_id": "stale"}}
	for _, id := range []any{nil, 0, "", " ", "*"} {
		nc.Metadata = map[string]any{"plugin.event": map[string]any{"conversation_id": id}}
		if _, err := n.Execute(nc); err == nil || !strings.Contains(err.Error(), "conversation ID") {
			t.Fatalf("identity %v: %v", id, err)
		}
	}
	nc.Metadata = map[string]any{"plugin.event": map[string]any{"conversation_id": "A"}}
	for _, w := range []any{0, -1, 101, 2.5, "invalid"} {
		fields[3].Value = w
		if _, err := n.Execute(nc); err == nil {
			t.Fatalf("accepted window %v", w)
		}
	}
	if calls != 0 {
		t.Fatal("invalid request reached provider")
	}
	fields[3].Value = 5
	if _, err := n.Execute(nc); err == nil {
		t.Fatal("accepted empty completion")
	}
	history, err := getHistoryStore().LoadWindow(t.Context(), "flow", "A", 5)
	if err != nil || len(history) != 0 {
		t.Fatal("stored empty completion", err)
	}
	if _, err := n.Execute(nc); err != nil {
		t.Fatal("retry failed", err)
	}
	history, err = getHistoryStore().LoadWindow(t.Context(), "flow", "A", 5)
	if err != nil || !slices.Equal(history, []chatMessage{{"user", "test"}, {"assistant", "answer"}}) {
		t.Fatalf("unexpected history after retry: %v, %v", history, err)
	}
	fields[2].Value = false
	nc.Metadata = nil
	if _, err := n.Execute(nc); err != nil || calls != 3 {
		t.Fatal("history off requires identity", err)
	}
}

func TestIndependentHistoryLocks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &historyStore{}
		release, err := store.lockTurn(t.Context(), "workflow", "A")
		if err != nil {
			t.Fatal(err)
		}
		other, err := store.lockTurn(t.Context(), "workflow", "B")
		if err != nil {
			t.Fatal(err)
		}
		other()
		ctx, cancel := context.WithCancel(t.Context())
		waiting := make(chan error, 1)
		go func() { _, err := store.lockTurn(ctx, "workflow", "A"); waiting <- err }()
		synctest.Wait()
		if len(waiting) != 0 {
			t.Fatal("same conversation acquired twice")
		}
		cancel()
		if !errors.Is(<-waiting, context.Canceled) {
			t.Fatal("canceled request acquired the turn")
		}
		release()
		if _, active := store.active.Load([2]string{"workflow", "A"}); active {
			t.Fatal("lock leaked")
		}
	})
}

func TestHistoryCatalog(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("llm")
	if !ok || len(spec.Actions) != 2 {
		t.Fatal("missing providers")
	}
	for _, a := range spec.Actions {
		raw, err := json.Marshal(a)
		if err != nil || strings.Contains(string(raw), "session_key") || strings.Contains(string(raw), "conversation_id") || strings.Contains(string(raw), "auto_generate_id") {
			t.Fatalf("unexpected identity field in %s", a.Type)
		}
		for _, key := range []string{"history_window", "history_enabled"} {
			if !slices.ContainsFunc(a.Fields, func(f node.NodeField) bool { return f.Key == key }) {
				t.Errorf("%s missing %s", a.Type, key)
			}
		}
	}
}
