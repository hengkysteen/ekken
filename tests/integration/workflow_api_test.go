package integration

import (
	"bytes"
	"context"
	"ekken/internal/api"
	"ekken/internal/config"
	"ekken/internal/db"
	_ "ekken/internal/features"
	"ekken/internal/features/workflow"
	_ "ekken/nodes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func setupTestEnvironment(t *testing.T) (*api.Server, *db.DB, func()) {
	tempDir, err := os.MkdirTemp("", "ekken_test_*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	cfg := config.Config{
		DataDir: tempDir,
		Mode:    "test",
		Port:    0,
	}
	database, err := db.Open(cfg.DataDir)
	if err != nil {
		t.Fatalf("Failed to open test database: %v", err)
	}
	server := api.NewServer(cfg, database)
	cleanup := func() {
		database.Close()
		os.RemoveAll(tempDir)
	}
	return server, database, cleanup
}

func TestIntegration_WorkflowTotalIterations(t *testing.T) {
	server, _, cleanup := setupTestEnvironment(t)
	defer cleanup()
	router := server.Engine()

	request := func(method, path, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, res.Code, status, res.Body)
		}
		return res.Body.Bytes()
	}

	const path = "/api/workflows/test-iterations"
	request(http.MethodPost, "/api/workflows", `{"id":"test-iterations","name":"Loop"}`, http.StatusCreated)
	request(http.MethodPut, path, `{"name":"Loop","max_iterations":-1}`, http.StatusBadRequest)
	request(http.MethodPut, path, `{
		"name":"Loop", "max_iterations":3,
		"nodes":[
			{"id":"start","type":"timer","action":{"type":"manual"}},
			{"id":"first","type":"delay","label":"First","action":{"type":"seconds","fields":[{"key":"duration","value":0}]}},
			{"id":"second","type":"delay","label":"Second","action":{"type":"seconds","fields":[{"key":"duration","value":0}]}}
		],
		"edges":[
			{"source":"start","sourceHandle":"success","target":"first"},
			{"source":"first","sourceHandle":"success","target":"second"},
			{"source":"second","sourceHandle":"success","target":"first"}
		]
	}`, http.StatusOK)
	var saved workflow.Workflow
	if err := json.Unmarshal(request(http.MethodGet, path+"?raw=true", "", http.StatusOK), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.MaxIterations != 3 {
		t.Fatalf("stored max_iterations = %d, want 3", saved.MaxIterations)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	runtime := workflow.DefaultRuntime()
	if _, err := runtime.RunByIDAndWait(ctx, saved.ID); err != nil {
		t.Fatal(err)
	}
	var first, second int
	for _, entry := range runtime.Logs(saved.ID) {
		switch entry.Message {
		case "[Node] Executing: First (seconds)":
			first++
		case "[Node] Executing: Second (seconds)":
			second++
		}
	}
	if first != 3 || second != 3 {
		t.Fatalf("expected exactly 3 visits to each node in the loop, got %d and %d", first, second)
	}
}
func TestIntegration_CreateWorkflowAPI(t *testing.T) {
	server, _, cleanup := setupTestEnvironment(t)
	defer cleanup()
	router := server.Engine()
	payload := []byte(`{
		"name": "Test Workflow API",
		"nodes": []
	}`)
	req, _ := http.NewRequest("POST", "/api/workflows", bytes.NewBuffer(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("Expected status 200, got %d. Response: %s", w.Code, w.Body.String())
	}
	var response map[string]interface{}
	err := json.Unmarshal(w.Body.Bytes(), &response)
	if err != nil {
		t.Fatalf("Failed to parse response JSON: %v", err)
	}
	if response["ok"] != true {
		t.Errorf("Expected response ok to be true, got %v", response["ok"])
	}
	reqGet, _ := http.NewRequest("GET", "/api/workflows", nil)
	wGet := httptest.NewRecorder()
	router.ServeHTTP(wGet, reqGet)
	if wGet.Code != http.StatusOK {
		t.Errorf("Expected GET status 200, got %d", wGet.Code)
	}
}
