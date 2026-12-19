package filewatch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ekken/internal/features/workflow/node"
)

func TestFileWatchRegistration(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("file_watch")
	if !ok {
		t.Fatal("expected 'file_watch' node to be registered")
	}
	if !spec.HideInputHandle {
		t.Error("expected HideInputHandle=true for trigger node")
	}
	hasTriggerTag := false
	for _, tag := range spec.Tags {
		if tag == "Trigger" {
			hasTriggerTag = true
			break
		}
	}
	if !hasTriggerTag {
		t.Errorf("expected Trigger tag, got %v", spec.Tags)
	}
	if spec.DefaultAction != "on_change" {
		t.Errorf("expected default action 'on_change', got %q", spec.DefaultAction)
	}
}

func TestFileWatchCreatedWithExtensionFilter(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	nc := &node.NodeContext{
		Stop:      ctx.Done(),
		Context:   ctx,
		Variables: map[string]any{},
		Metadata:  map[string]any{},
	}

	watchNode := &FileWatchNode{Action: node.ActionFromMap(map[string]any{
		"type":             "on_change",
		"folder_path":      dir,
		"events":           "created",
		"extensions":       ".pdf, xlsx",
		"debounce_ms":      100,
		"poll_interval_ms": 50,
		"count":            1,
	})}

	done := make(chan node.NodeExecutionResult, 1)
	errCh := make(chan error, 1)
	go func() {
		res, err := watchNode.Execute(nc)
		if err != nil {
			errCh <- err
			return
		}
		done <- res
	}()

	time.Sleep(120 * time.Millisecond)

	// Should be ignored: hidden file, temp file, non-matching extension
	_ = os.WriteFile(filepath.Join(dir, ".hidden.pdf"), []byte("ignore"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "copy.pdf.tmp"), []byte("ignore"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ignore"), 0o644)

	// Should match
	target := filepath.Join(dir, "invoice_001.pdf")
	if err := os.WriteFile(target, []byte("pdf-bytes"), 0o644); err != nil {
		t.Fatalf("write target: %v", err)
	}

	select {
	case err := <-errCh:
		t.Fatalf("watch failed: %v", err)
	case res := <-done:
		if res.Handle != "success" {
			t.Fatalf("expected success handle, got %s", res.Handle)
		}
		m := res.Response.(map[string]any)
		if m["event"] != "created" || m["file_name"] != "invoice_001.pdf" || m["ext"] != ".pdf" {
			t.Fatalf("unexpected response: %+v", m)
		}
		if nc.IsLooping {
			t.Error("expected IsLooping=false when count=1 on iteration 0")
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for created event")
	}
}

func TestFileWatchModifiedAndRemoved(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "report.csv")
	if err := os.WriteFile(existing, []byte("a,b\n1,2\n"), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	nc := &node.NodeContext{
		Stop:      ctx.Done(),
		Context:   ctx,
		Variables: map[string]any{},
		Metadata:  map[string]any{},
	}

	watchNode := &FileWatchNode{Action: node.ActionFromMap(map[string]any{
		"type":             "on_change",
		"folder_path":      dir,
		"events":           "all",
		"debounce_ms":      100,
		"poll_interval_ms": 50,
		"count":            2,
	})}

	// Iteration 0: modify existing file
	resCh := make(chan node.NodeExecutionResult, 1)
	errCh := make(chan error, 1)
	go func() {
		res, err := watchNode.Execute(nc)
		if err != nil {
			errCh <- err
			return
		}
		resCh <- res
	}()

	time.Sleep(120 * time.Millisecond)
	if err := os.WriteFile(existing, []byte("a,b\n1,2\n3,4\n"), 0o644); err != nil {
		t.Fatalf("modify file: %v", err)
	}

	select {
	case err := <-errCh:
		t.Fatalf("iteration 0 failed: %v", err)
	case res := <-resCh:
		m := res.Response.(map[string]any)
		if m["event"] != "modified" {
			t.Fatalf("expected modified event, got %+v", m)
		}
		if !nc.IsLooping {
			t.Error("expected IsLooping=true when count=2 on iteration 0")
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for modified event")
	}

	// Iteration 1: remove file
	nc.Iteration = 1
	nc.IsLooping = false
	go func() {
		res, err := watchNode.Execute(nc)
		if err != nil {
			errCh <- err
			return
		}
		resCh <- res
	}()

	time.Sleep(120 * time.Millisecond)
	if err := os.Remove(existing); err != nil {
		t.Fatalf("remove file: %v", err)
	}

	select {
	case err := <-errCh:
		t.Fatalf("iteration 1 failed: %v", err)
	case res := <-resCh:
		m := res.Response.(map[string]any)
		if m["event"] != "removed" || m["file_name"] != "report.csv" {
			t.Fatalf("expected removed event, got %+v", m)
		}
		if nc.IsLooping {
			t.Error("expected IsLooping=false on final iteration")
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for removed event")
	}
}

func TestFileWatchRecursiveAndDebounce(t *testing.T) {
	dir := t.TempDir()
	subDir := filepath.Join(dir, "2026", "dec")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatalf("mkdir subdir: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	nc := &node.NodeContext{
		Stop:      ctx.Done(),
		Context:   ctx,
		Variables: map[string]any{},
		Metadata:  map[string]any{},
	}

	watchNode := &FileWatchNode{Action: node.ActionFromMap(map[string]any{
		"type":             "on_change",
		"folder_path":      dir,
		"events":           "created",
		"recursive":        true,
		"debounce_ms":      250,
		"poll_interval_ms": 50,
		"count":            1,
	})}

	resCh := make(chan node.NodeExecutionResult, 1)
	errCh := make(chan error, 1)
	go func() {
		res, err := watchNode.Execute(nc)
		if err != nil {
			errCh <- err
			return
		}
		resCh <- res
	}()

	time.Sleep(100 * time.Millisecond)

	// Simulate multi-chunk copy into nested folder: chunk 1, then chunk 2 before debounce expires.
	target := filepath.Join(subDir, "large_scan.pdf")
	if err := os.WriteFile(target, []byte("chunk-1-"), 0o644); err != nil {
		t.Fatalf("write chunk 1: %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(target, []byte("chunk-1-chunk-2-final"), 0o644); err != nil {
		t.Fatalf("write chunk 2: %v", err)
	}

	select {
	case err := <-errCh:
		t.Fatalf("recursive watch failed: %v", err)
	case res := <-resCh:
		m := res.Response.(map[string]any)
		if m["file_path"] != target {
			t.Fatalf("expected nested path %q, got %v", target, m["file_path"])
		}
		if m["size_bytes"] != int64(len("chunk-1-chunk-2-final")) {
			t.Fatalf("debounce failed: expected final size %d, got %v", len("chunk-1-chunk-2-final"), m["size_bytes"])
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for debounced recursive event")
	}
}

func TestFileWatchStop(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())

	nc := &node.NodeContext{
		Stop:      ctx.Done(),
		Context:   ctx,
		Variables: map[string]any{},
		Metadata:  map[string]any{},
	}

	watchNode := &FileWatchNode{Action: node.ActionFromMap(map[string]any{
		"type":             "on_change",
		"folder_path":      dir,
		"poll_interval_ms": 50,
	})}

	errCh := make(chan error, 1)
	go func() {
		_, err := watchNode.Execute(nc)
		errCh <- err
	}()

	time.Sleep(100 * time.Millisecond)
	cancel()

	select {
	case err := <-errCh:
		if err != node.ErrNodeStopped {
			t.Fatalf("expected ErrNodeStopped, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for stop")
	}
}
