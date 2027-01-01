package pnode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"ekken/internal/config"
	"ekken/internal/db"
	"ekken/internal/features/credential"
	credentialmodule "ekken/internal/features/credential/module"
	"ekken/internal/features/plugins"
	"ekken/internal/features/plugins/kind"
	"ekken/internal/features/workflow/node"
	"github.com/gin-gonic/gin"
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
			"connector":{"name":"Fixture","password":true,"session_invalidation":true},

			"nodes":[
				{"type":"fixture_action","label":"Fixture","tags":["Test"],"output_handles":["success"],
				 "actions":[{"type":"state","fields":[{"key":"message","type":"string","label":"Message"}]},{"type":"crash"}]},
				{"type":"fixture_link","label":"Fixture link","tags":["Test"],"output_handles":["success"],
				 "connector_field":"credential","global_fields":[{"key":"credential","type":"string","label":"Credential","required":true}],
				 "actions":[{"type":"state"},{"type":"logout"},{"type":"timeout"}]},
				{"type":"fixture_event","label":"Event","tags":["Trigger"],"output_handles":["success"],
				 "actions":[{"type":"watch"},{"type":"receive","fields":[{"key":"mode","type":"string","label":"Mode"}]}],
				 "event_actions":["watch","receive"]}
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

	t.Run("event metadata", testEventMetadata)
	testConnector(t, root)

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

func testEventMetadata(t *testing.T) {
	receive := func(nc *node.NodeContext, mode string) (node.NodeExecutionResult, error) {
		t.Helper()
		return node.GlobalRegistry.GetExecutor("fixture_event", node.Action{
			Type: "receive", Fields: []node.NodeField{{Key: "mode", Value: mode}},
		}).Execute(nc)
	}
	nc := &node.NodeContext{Metadata: map[string]any{"other": "untouched"}}
	result, err := receive(nc, "first")
	if err != nil || result.Handle != "success" || result.Response != "payload" || len(nc.Variables) != 0 {
		t.Fatalf("unexpected event result: %+v, %v", result, err)
	}
	other := &node.NodeContext{}
	if _, err := receive(other, "second"); err != nil {
		t.Fatal(err)
	}
	if _, err := node.GlobalRegistry.GetExecutor("fixture_action", node.Action{Type: "state"}).Execute(nc); err != nil {
		t.Fatal(err)
	}
	for ctx, want := range map[*node.NodeContext]string{nc: "first", other: "second"} {
		meta, ok := ctx.Metadata[eventMetadataKey].(map[string]any)
		if !ok || meta["other"] != want {
			t.Fatalf("event metadata lost or shared across runs: %v", ctx.Metadata)
		}
	}
	for _, mode := range []string{"empty", "error", "invalid", "stopped"} {
		nc.Metadata[eventMetadataKey] = map[string]any{"previous": true}
		if mode == "stopped" {
			stop := make(chan struct{})
			close(stop)
			nc.Stop = stop
		}
		got, err := receive(nc, mode)
		if (mode == "invalid" || mode == "stopped") != (err != nil) || (mode == "error" && got.Handle != "error") {
			t.Fatalf("%s: unexpected result %+v, %v", mode, got, err)
		}
		if len(nc.Metadata) != 1 || nc.Metadata["other"] != "untouched" {
			t.Fatalf("%s: stale or overwritten metadata: %v", mode, nc.Metadata)
		}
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
	var status = "Pairing"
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
			if json.Unmarshal(req.Params, &hello) != nil || filepath.Base(hello.DataDir) != "fixture-package" || !hello.SessionInvalidation {
				os.Exit(2)
			}
			if err := os.WriteFile(filepath.Join(hello.DataDir, "fixture-session"), nil, 0o600); err != nil {
				os.Exit(2)
			}
			body = handshake{Version: protocolVersion}
		case "connector.start":
			var params credential.ServiceConnectorRequest
			if json.Unmarshal(req.Params, &params) != nil || params.ClaimedSessions == nil {
				os.Exit(2)
			}
			if len(*params.ClaimedSessions) > 1 ||
				(params.SessionID == "conn_1123456789abcdef0123456789abcdef" && (len(*params.ClaimedSessions) != 1 || (*params.ClaimedSessions)[0] != "conn_0123456789abcdef0123456789abcdef")) {
				os.Exit(2)
			}
			body = nil
		case "connector.status":
			body = map[string]string{"status": status, "account": "Fixture account"}
		case "connector.password":
			status = "Ready"
		case "connector.confirm":
			status = "Connected"
		case "connector.options":
			body = []map[string]string{{"value": "test", "label": "Test option"}}
		case "connector.cancel", "connector.disconnect":
			status = "Failed"
		case "node.wait":
			var params nodeRequest
			if err := json.Unmarshal(req.Params, &params); err != nil {
				os.Exit(2)
			}
			if params.Action == "receive" {
				mode := params.Inputs["mode"]
				result := map[string]any{"response": "payload", "metadata": map[string]any{"other": mode}}
				switch mode {
				case "empty":
					delete(result, "metadata")
				case "error":
					result["handle"] = "error"
				case "invalid":
					result["metadata"] = "invalid"
				}
				body = result
				break
			}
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
			case "logout":
				status = "LoggedOut"
				_ = encoder.Encode(map[string]any{
					"method": "connector.session_invalidated",
					"params": map[string]any{"session_id": params.Inputs["credential"], "provider": "other"},
				})
				_ = encoder.Encode(response{ID: req.ID, Error: "connector_session_invalidated"})
				continue
			case "timeout":
				_ = encoder.Encode(response{ID: req.ID, Error: "connector_connection_timeout"})
				continue
			}
			body = node.NodeExecutionResult{Response: map[string]any{
				"pid": strconv.Itoa(os.Getpid()), "watching": len(waiting) > 0, "wait_count": len(waiting), "canceled": canceled, "released": released,
				"message": params.Inputs["message"], "credential": params.Inputs["credential"], "inputs": len(params.Inputs),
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

func testConnector(t *testing.T, root string) {
	t.Helper()
	database, err := db.Open(filepath.Join(root, "app-data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	oldResolver, oldConnectorResolver := node.CredentialResolver, node.ConnectorResolver
	t.Cleanup(func() { node.CredentialResolver, node.ConnectorResolver = oldResolver, oldConnectorResolver })
	m := credentialmodule.NewModule()
	if err := m.Init(database, config.Config{}); err != nil {
		t.Fatal(err)
	}
	engine := gin.New()
	m.RegisterRoutes(engine.Group("/api"))
	const creds = "/api/credentials"
	const base = creds + "/connectors/service/fixture-package"
	const session = "conn_0123456789abcdef0123456789abcdef"
	const ref = "{{ cred.fixture }}"
	pairing := `{"session_id":"` + session + `"}`
	item := `{"name":"Fixture","key":"cred.fixture","value":"` + session + `","type":"connector","meta":{"provider":"fixture-package","session_id":"` + session + `"}}`
	request := func(method, path, body string, expected int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		if w.Code != expected {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, w.Code, expected, w.Body)
		}
		return w
	}
	request(http.MethodGet, creds+"/connectors", "", http.StatusOK)
	request(http.MethodPost, base+"/start", pairing, http.StatusAccepted)
	request(http.MethodPost, creds, item, http.StatusConflict)
	request(http.MethodPost, base+"/password", `{"session_id":"`+session+`","password":"fixture"}`, http.StatusAccepted)
	if got := request(http.MethodGet, base+"/status?session="+session, "", http.StatusOK).Body.String(); !strings.Contains(got, "Fixture account") {
		t.Fatalf("ready pairing did not identify the account: %s", got)
	}
	request(http.MethodPost, base+"/confirm", pairing, http.StatusAccepted)
	var created struct {
		Data struct {
			ID string
		}
	}
	result := request(http.MethodPost, creds, item, http.StatusCreated)
	if err := json.Unmarshal(result.Body.Bytes(), &created); err != nil || created.Data.ID == "" {
		t.Fatalf("could not read saved credential: %v", err)
	}
	options := base + "/options?credential="
	request(http.MethodGet, options+url.QueryEscape(ref), "", http.StatusOK)
	request(http.MethodGet, options+url.QueryEscape(session), "", http.StatusBadRequest)
	other := `{"name":"Other","key":"cred.other","value":"` + session + `","type":"connector","meta":{"provider":"other","session_id":"` + session + `"}}`
	request(http.MethodPost, creds, other, http.StatusCreated)
	request(http.MethodGet, options+url.QueryEscape("{{ cred.other }}"), "", http.StatusBadRequest)
	request(http.MethodPost, base+"/start", pairing, http.StatusConflict)
	request(http.MethodPost, creds+"/connectors/on_cancel",
		`{"provider":"fixture-package","session_id":"`+session+`"}`, http.StatusOK)
	const secondSession = "conn_1123456789abcdef0123456789abcdef"
	secondPairing := strings.ReplaceAll(pairing, session, secondSession)
	request(http.MethodPost, base+"/start", secondPairing, http.StatusAccepted)
	request(http.MethodPost, base+"/confirm", secondPairing, http.StatusAccepted)
	secondItem := strings.NewReplacer(session, secondSession, "Fixture", "Fixture 2", "cred.fixture", "cred.fixture2").Replace(item)
	var second struct{ Data struct{ ID string } }
	if err := json.Unmarshal(request(http.MethodPost, creds, secondItem, http.StatusCreated).Body.Bytes(), &second); err != nil || second.Data.ID == "" {
		t.Fatalf("could not read second credential: %v", err)
	}

	link := node.GlobalRegistry.GetExecutor("fixture_link", node.Action{Type: "state", Fields: []node.NodeField{{Key: "credential", Value: ref}}})
	got, err := link.Execute(&node.NodeContext{})
	if err != nil || got.Response.(map[string]any)["credential"] != session {
		t.Fatalf("workflow did not resolve the selected connector: %+v, %v", got, err)
	}
	fields := []node.NodeField{{Key: "credential", Value: ref}}
	timeout := node.GlobalRegistry.GetExecutor("fixture_link", node.Action{Type: "timeout", Fields: fields})
	if _, err := timeout.Execute(&node.NodeContext{}); err == nil || err.Error() != "connector connection timed out" {
		t.Fatalf("unexpected timeout error: %v", err)
	}
	request(http.MethodGet, creds+"/"+created.Data.ID, "", http.StatusOK)
	logout := node.GlobalRegistry.GetExecutor("fixture_link", node.Action{Type: "logout", Fields: fields})
	if _, err := logout.Execute(&node.NodeContext{}); !errors.Is(err, credential.ErrConnectorSessionInvalidated) {
		t.Fatalf("unexpected logout error: %v", err)
	}
	request(http.MethodGet, creds+"/"+created.Data.ID, "", http.StatusNotFound)
	request(http.MethodGet, creds+"/"+second.Data.ID, "", http.StatusOK)
	request(http.MethodDelete, creds+"/"+second.Data.ID, "", http.StatusOK)
	if value, err := node.CredentialResolver("cred.other"); err != nil || value != session {
		t.Fatalf("logout changed the other provider's credential: %v", err)
	}
	if _, err := link.Execute(&node.NodeContext{}); err == nil {
		t.Fatal("deleted credential still resolves to the plugin")
	}
}
