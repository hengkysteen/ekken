package pnode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"ekken/internal/features/plugins"
	"ekken/internal/features/plugins/kind"
	"ekken/internal/features/workflow/node"
)

func TestServicePluginLifecycle(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://proxy.example:8080")
	t.Setenv("no_proxy", "localhost,.example.org")
	t.Setenv("PLUGIN_TEST_SECRET", "private")
	if runtime.GOOS == "windows" {
		t.Skip("fixture runner uses a shell wrapper")
	}
	kind.Register("node", func(config kind.Config) kind.Kind {
		return NewHandler(config.ExecTimeout)
	})
	root := t.TempDir()
	source := filepath.Join(root, "fixture-folder")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quotedBinary := "'" + strings.ReplaceAll(binary, "'", "'\\''") + "'"
	runner := "#!/bin/sh\nexec " + quotedBinary + " -test.run='^TestFixtureRunner$' -- service-fixture\n"
	if err := os.WriteFile(filepath.Join(source, "app"), []byte(runner), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"kind":"node","spec":{
			"id":"fixture-package","label":"Fixture","protocol_version":1,
			"runner":{"command":"./app"},

			"nodes":[
				{"type":"fixture_action","label":"Fixture","tags":["Test"],"output_handles":["success"],
				 "actions":[{"type":"state","fields":[{"key":"message","type":"string","label":"Message"}]},{"type":"crash"}]},
				{"type":"fixture_event","label":"Event","tags":["Trigger"],"output_handles":["success"],
				 "actions":[{"type":"watch"}],"event_actions":["watch"]}
			]
		}
	}`
	if err := os.WriteFile(filepath.Join(source, "plugin.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}

	manager := plugins.NewManager("1.0.0", root, time.Second)
	if err := manager.Load(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Close() })
	list := manager.List()
	if len(list) != 1 || list[0].ID != "fixture-package" || !list[0].IsEnabled {
		t.Fatalf("unexpected service registration: %+v", list)
	}

	action := node.GlobalRegistry.GetExecutor("fixture_action", node.Action{
		Type: "state",
		Fields: []node.NodeField{
			{Key: "message", Value: "{{ message }}"},
			{Key: "undeclared", Value: "must not be sent"},
		},
	})
	event := node.GlobalRegistry.GetExecutor("fixture_event", node.Action{Type: "watch"})
	crash := node.GlobalRegistry.GetExecutor("fixture_action", node.Action{Type: "crash"})
	if action == nil || event == nil || crash == nil {
		t.Fatal("missing service plugin executors")
	}
	ctx := &node.NodeContext{Variables: map[string]any{"message": "resolved"}}
	state := func() map[string]any {
		t.Helper()
		got, err := action.Execute(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return got.Response.(map[string]any)
	}
	initial := state()
	if initial["message"] != "resolved" || initial["inputs"] != float64(1) {
		t.Fatalf("unexpected service inputs: %v", initial)
	}
	pid := initial["pid"]

	stop := make(chan struct{})
	wait := make(chan error, 1)
	go func() {
		_, err := event.Execute(&node.NodeContext{Stop: stop})
		wait <- err
	}()

	deadline := time.Now().Add(5 * time.Second)
	for current := state(); current["watching"] != true; current = state() {
		if time.Now().After(deadline) {
			t.Fatal("event wait did not reach the service process")
		}
		time.Sleep(time.Millisecond)
	}
	close(stop)
	select {
	case err := <-wait:
		if !errors.Is(err, node.ErrNodeStopped) {
			t.Fatalf("unexpected wait error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("event wait did not stop")
	}
	if got := state(); got["canceled"] != true || got["pid"] != pid {
		t.Fatalf("cancellation did not reach original process: %v", got)
	}

	stopAll := make(chan struct{})
	waits := make(chan error, maxPendingCalls)
	for range maxPendingCalls {
		go func() {
			nc := &node.NodeContext{Stop: stopAll, InternalVariables: make(map[string]any)}
			_, err := event.Execute(nc)
			for _, cleanup := range nc.OnCleanup {
				cleanup()
			}
			waits <- err
		}()
	}
	deadline = time.Now().Add(5 * time.Second)
	for state()["wait_count"] != float64(maxPendingCalls) {
		if time.Now().After(deadline) {
			close(stopAll)
			t.Fatal("event pool did not fill while short requests were available")
		}
		time.Sleep(time.Millisecond)
	}
	probeCtx, cancelProbe := context.WithTimeout(context.Background(), time.Second)
	_, err = event.Execute(&node.NodeContext{Context: probeCtx})
	cancelProbe()
	close(stopAll)
	if !errors.Is(err, errServiceBusy) {
		t.Fatalf("extra event request returned %v", err)
	}
	for range maxPendingCalls {
		if err := <-waits; !errors.Is(err, node.ErrNodeStopped) {
			t.Fatalf("unexpected wait result: %v", err)
		}
	}
	if got := state(); got["wait_count"] != float64(0) || got["released"] != float64(maxPendingCalls) {
		t.Fatalf("event requests or subscriptions were not released: %v", got)
	}

	if _, err := crash.Execute(ctx); err == nil {
		t.Fatal("runner exit did not fail its outstanding request")
	}
	if got := state(); got["pid"] == pid {
		t.Fatal("the next request should start a fresh process")
	}

	if err := manager.Manage("fixture-package", "disable"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".data", "fixture-package", "fixture-session")); err != nil {
		t.Fatalf("connector data should survive disable: %v", err)
	}
	if _, exists := node.GlobalRegistry.GetSpec("fixture_event"); exists {
		t.Fatal("disable left the event registered")
	}
	if _, err := action.Execute(ctx); !errors.Is(err, errProcessStopped) {
		t.Fatalf("a retained executor could restart a disabled service: %v", err)
	}
	if err := manager.Load(); err != nil {
		t.Fatal(err)
	}
	if got := manager.List(); len(got) != 1 || got[0].IsEnabled {
		t.Fatalf("service should stay disabled on reload: %+v", got)
	}
	if err := manager.Manage("fixture-package", "enable"); err != nil {
		t.Fatal(err)
	}
	reloaded := node.GlobalRegistry.GetExecutor("fixture_action", node.Action{Type: "state"})
	if _, err := reloaded.Execute(ctx); err != nil {
		t.Fatal(err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := reloaded.Execute(ctx); !errors.Is(err, errProcessStopped) {
		t.Fatalf("manager close did not stop the active service: %v", err)
	}
}

func TestFixtureRunner(t *testing.T) {
	if os.Args[len(os.Args)-1] != "service-fixture" {
		return
	}
	if os.Getenv("HTTPS_PROXY") != "http://proxy.example:8080" ||
		os.Getenv("no_proxy") != "localhost,.example.org" || os.Getenv("PLUGIN_TEST_SECRET") != "" {
		os.Exit(2)
	}

	encoder := json.NewEncoder(os.Stdout)
	scanner := bufio.NewScanner(os.Stdin)
	waiting := make(map[uint64]struct{})
	var released int
	var canceled bool
	for scanner.Scan() {
		var req struct {
			ID     uint64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			os.Exit(2)
		}
		var body any
		switch req.Method {
		case "initialize":
			var hello handshake
			if json.Unmarshal(req.Params, &hello) != nil || filepath.Base(hello.DataDir) != "fixture-package" {
				os.Exit(2)
			}
			if err := os.WriteFile(filepath.Join(hello.DataDir, "fixture-session"), nil, 0o600); err != nil {
				os.Exit(2)
			}
			body = handshake{Version: protocolVersion}
		case "node.wait":
			waiting[req.ID] = struct{}{}
			continue
		case "cancel":
			var params cancelRequest
			if json.Unmarshal(req.Params, &params) == nil {
				if params.SubscriptionID != 0 {
					released++
					continue
				}
				delete(waiting, params.ID)
				canceled = true
			}
			continue
		case "node.execute":
			var params nodeRequest
			if err := json.Unmarshal(req.Params, &params); err != nil {
				os.Exit(2)
			}
			switch params.Action {
			case "crash":
				os.Exit(7)
			}
			body = node.NodeExecutionResult{Response: map[string]any{
				"pid": strconv.Itoa(os.Getpid()), "watching": len(waiting) > 0, "wait_count": len(waiting), "canceled": canceled, "released": released,
				"message": params.Inputs["message"], "inputs": len(params.Inputs),
			}}
		default:
			fmt.Fprintln(os.Stderr, "unexpected fixture method")
			os.Exit(2)
		}
		if err := encoder.Encode(map[string]any{"id": req.ID, "result": body}); err != nil {
			os.Exit(2)
		}
	}
	os.Exit(0)
}

func TestCanceledServiceCallDoesNotLaunch(t *testing.T) {
	s := &service{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.call(ctx, "unused", nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled call, got %v", err)
	}
	if s.current != nil {
		t.Fatal("canceled call started a runner")
	}
}
