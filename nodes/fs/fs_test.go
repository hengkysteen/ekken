package fs

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"ekken/internal/features/workflow/node"
)

func TestFSNode_ExecuteWrite(t *testing.T) {
	tests := []struct {
		name        string
		config      map[string]any
		variables   map[string]interface{}
		wantHandle  string
		wantErr     bool
		errContains string
		verify      func(t *testing.T, path string)
	}{
		{
			name: "write simple content",
			config: map[string]any{
				"type":    "write",
				"path":    "testdata/write_simple.txt",
				"content": "hello world",
			},
			variables:  map[string]interface{}{},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				if string(content) != "hello world" {
					t.Errorf("content = %q, want %q", string(content), "hello world")
				}
			},
		},
		{
			name: "write with template variable",
			config: map[string]any{
				"type":    "write",
				"path":    "testdata/write_template.txt",
				"content": "{{message}}",
			},
			variables:  map[string]interface{}{"message": "templated content"},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				if string(content) != "templated content" {
					t.Errorf("content = %q, want %q", string(content), "templated content")
				}
			},
		},
		{
			name: "write with explicit variable",
			config: map[string]any{
				"type":    "write",
				"path":    "testdata/write_output.txt",
				"content": "{{my_data}}",
			},
			variables:  map[string]interface{}{"my_data": "output data"},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				if string(content) != "output data" {
					t.Errorf("content = %q, want %q", string(content), "output data")
				}
			},
		},
		{
			name: "write creates nested directories",
			config: map[string]any{
				"type":    "write",
				"path":    "testdata/nested/deep/file.txt",
				"content": "nested content",
			},
			variables:  map[string]interface{}{},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				if string(content) != "nested content" {
					t.Errorf("content = %q, want %q", string(content), "nested content")
				}
			},
		},
		{
			name: "write overwrites existing file",
			config: map[string]any{
				"type":    "write",
				"path":    "testdata/overwrite.txt",
				"content": "new content",
			},
			variables:  map[string]interface{}{},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				if string(content) != "new content" {
					t.Errorf("content = %q, want %q", string(content), "new content")
				}
			},
		},
		{
			name: "write empty path",
			config: map[string]any{
				"type":    "write",
				"path":    "",
				"content": "content",
			},
			variables:   map[string]interface{}{},
			wantHandle:  "error",
			wantErr:     true,
			errContains: "path is required",
		},
		{
			name: "write with path template",
			config: map[string]any{
				"type":    "write",
				"path":    "testdata/{{filename}}.txt",
				"content": "dynamic path",
			},
			variables:  map[string]interface{}{"filename": "dynamic"},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				if string(content) != "dynamic path" {
					t.Errorf("content = %q, want %q", string(content), "dynamic path")
				}
			},
		},
		{
			name: "write base64 content",
			config: map[string]any{
				"type":     "write",
				"path":     "testdata/write_base64.bin",
				"content":  base64.StdEncoding.EncodeToString([]byte{0x89, 0x50, 0x4e, 0x47}),
				"encoding": "base64",
			},
			variables:  map[string]interface{}{},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				want := []byte{0x89, 0x50, 0x4e, 0x47}
				if string(content) != string(want) {
					t.Errorf("content = %v, want %v", content, want)
				}
			},
		},
		{
			name: "write hex content",
			config: map[string]any{
				"type":     "write",
				"path":     "testdata/write_hex.bin",
				"content":  "89504e47",
				"encoding": "hex",
			},
			variables:  map[string]interface{}{},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				want := []byte{0x89, 0x50, 0x4e, 0x47}
				if string(content) != string(want) {
					t.Errorf("content = %v, want %v", content, want)
				}
			},
		},
		{
			name: "write data url content",
			config: map[string]any{
				"type":     "write",
				"path":     "testdata/write_data_url.bin",
				"content":  "data:image/png;base64,iVBORw==",
				"encoding": "data_url",
			},
			variables:  map[string]interface{}{},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				want := []byte{0x89, 0x50, 0x4e, 0x47}
				if string(content) != string(want) {
					t.Errorf("content = %v, want %v", content, want)
				}
			},
		},
		{
			name: "write invalid encoding",
			config: map[string]any{
				"type":     "write",
				"path":     "testdata/write_invalid.txt",
				"content":  "content",
				"encoding": "unknown",
			},
			variables:   map[string]interface{}{},
			wantHandle:  "error",
			wantErr:     true,
			errContains: "unsupported encoding",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := &FSNode{Action: node.ActionFromMap(tt.config)}
			ctx := &node.NodeContext{
				Stop:      make(chan struct{}),
				Variables: tt.variables,
			}

			result, err := n.Execute(ctx)

			if tt.wantErr {
				if err == nil {
					t.Errorf("Execute() expected error, got nil")
					return
				}
				if tt.errContains != "" && !contains(err.Error(), tt.errContains) {
					t.Errorf("Execute() error = %v, want error containing %v", err, tt.errContains)
				}
				if result.Handle != tt.wantHandle {
					t.Errorf("Execute() handle = %v, want %v", result.Handle, tt.wantHandle)
				}
				return
			}

			if err != nil {
				t.Errorf("Execute() unexpected error = %v", err)
				return
			}

			if result.Handle != tt.wantHandle {
				t.Errorf("Execute() handle = %v, want %v", result.Handle, tt.wantHandle)
			}

			if tt.verify != nil {
				n := &FSNode{Action: node.ActionFromMap(tt.config)}
				path := node.ParseTemplate(node.FieldValue(n.Action, "path").(string), tt.variables)
				wantPath, err := filepath.Abs(path)
				if err != nil {
					t.Fatal(err)
				}
				if result.Response != wantPath {
					t.Errorf("response = %q, want %q", result.Response, wantPath)
				}
				tt.verify(t, path)
			}
		})
	}

	// Cleanup
	os.RemoveAll("testdata")
}

func TestFSNode_ExecuteAppend(t *testing.T) {
	tests := []struct {
		name        string
		config      map[string]any
		variables   map[string]interface{}
		setup       func(t *testing.T, path string)
		wantHandle  string
		wantErr     bool
		errContains string
		verify      func(t *testing.T, path string)
	}{
		{
			name: "append to existing file",
			config: map[string]any{
				"type":    "append",
				"path":    "testdata/append_existing.txt",
				"content": " appended",
			},
			variables: map[string]interface{}{},
			setup: func(t *testing.T, path string) {
				os.MkdirAll(filepath.Dir(path), 0755)
				os.WriteFile(path, []byte("initial"), 0644)
			},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				if string(content) != "initial appended" {
					t.Errorf("content = %q, want %q", string(content), "initial appended")
				}
			},
		},
		{
			name: "append to non-existing file",
			config: map[string]any{
				"type":    "append",
				"path":    "testdata/append_new.txt",
				"content": "first line",
			},
			variables:  map[string]interface{}{},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				if string(content) != "first line" {
					t.Errorf("content = %q, want %q", string(content), "first line")
				}
			},
		},
		{
			name: "append multiple times",
			config: map[string]any{
				"type":    "append",
				"path":    "testdata/append_multiple.txt",
				"content": "line\n",
			},
			variables: map[string]interface{}{},
			setup: func(t *testing.T, path string) {
				os.MkdirAll(filepath.Dir(path), 0755)
				os.WriteFile(path, []byte("line\n"), 0644)
			},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				if string(content) != "line\nline\n" {
					t.Errorf("content = %q, want %q", string(content), "line\nline\n")
				}
			},
		},
		{
			name: "append with template",
			config: map[string]any{
				"type":    "append",
				"path":    "testdata/append_template.txt",
				"content": "{{data}}",
			},
			variables: map[string]interface{}{"data": "templated append"},
			setup: func(t *testing.T, path string) {
				os.MkdirAll(filepath.Dir(path), 0755)
				os.WriteFile(path, []byte("start "), 0644)
			},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				if string(content) != "start templated append" {
					t.Errorf("content = %q, want %q", string(content), "start templated append")
				}
			},
		},
		{
			name: "append creates nested directories",
			config: map[string]any{
				"type":    "append",
				"path":    "testdata/append/nested/file.txt",
				"content": "content",
			},
			variables:  map[string]interface{}{},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				if string(content) != "content" {
					t.Errorf("content = %q, want %q", string(content), "content")
				}
			},
		},
		{
			name: "append base64 content",
			config: map[string]any{
				"type":     "append",
				"path":     "testdata/append_base64.bin",
				"content":  "UE5H",
				"encoding": "base64",
			},
			variables: map[string]interface{}{},
			setup: func(t *testing.T, path string) {
				os.MkdirAll(filepath.Dir(path), 0755)
				os.WriteFile(path, []byte{0x89}, 0644)
			},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				content, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("failed to read file: %v", err)
				}
				want := []byte{0x89, 0x50, 0x4e, 0x47}
				if string(content) != string(want) {
					t.Errorf("content = %v, want %v", content, want)
				}
			},
		},
		{
			name: "append empty path",
			config: map[string]any{
				"type":    "append",
				"path":    "",
				"content": "content",
			},
			variables:   map[string]interface{}{},
			wantHandle:  "error",
			wantErr:     true,
			errContains: "path is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := &FSNode{Action: node.ActionFromMap(tt.config)}
			pathVal := node.FieldValue(n.Action, "path")
			path := ""
			if pathVal != nil {
				path = node.ParseTemplate(pathVal.(string), tt.variables)
			}

			if tt.setup != nil {
				tt.setup(t, path)
			}

			ctx := &node.NodeContext{
				Stop:      make(chan struct{}),
				Variables: tt.variables,
			}

			result, err := n.Execute(ctx)

			if tt.wantErr {
				if err == nil {
					t.Errorf("Execute() expected error, got nil")
					return
				}
				if tt.errContains != "" && !contains(err.Error(), tt.errContains) {
					t.Errorf("Execute() error = %v, want error containing %v", err, tt.errContains)
				}
				if result.Handle != tt.wantHandle {
					t.Errorf("Execute() handle = %v, want %v", result.Handle, tt.wantHandle)
				}
				return
			}

			if err != nil {
				t.Errorf("Execute() unexpected error = %v", err)
				return
			}

			if result.Handle != tt.wantHandle {
				t.Errorf("Execute() handle = %v, want %v", result.Handle, tt.wantHandle)
			}

			if tt.verify != nil {
				wantPath, err := filepath.Abs(path)
				if err != nil {
					t.Fatal(err)
				}
				if result.Response != wantPath {
					t.Errorf("response = %q, want %q", result.Response, wantPath)
				}
				tt.verify(t, path)
			}
		})
	}

	// Cleanup
	os.RemoveAll("testdata")
}

func TestFSNode_Stop(t *testing.T) {
	n := &FSNode{
		Action: node.ActionFromMap(map[string]any{
			"type":    "write",
			"path":    "testdata/stop.txt",
			"content": "content",
		}),
	}

	stop := make(chan struct{})
	close(stop)

	ctx := &node.NodeContext{
		Stop:      stop,
		Variables: map[string]interface{}{},
	}

	result, err := n.Execute(ctx)

	if err != node.ErrNodeStopped {
		t.Errorf("Execute() error = %v, want %v", err, node.ErrNodeStopped)
	}

	if result.Handle != "" {
		t.Errorf("Execute() handle = %v, want empty", result.Handle)
	}
}

func TestFSNode_ExecuteDelete(t *testing.T) {
	tests := []struct {
		name        string
		config      map[string]any
		variables   map[string]interface{}
		setup       func(t *testing.T, path string)
		wantHandle  string
		wantErr     bool
		errContains string
		verify      func(t *testing.T, path string)
	}{
		{
			name: "delete existing file",
			config: map[string]any{
				"type": "delete",
				"path": "testdata/delete_file.txt",
			},
			variables: map[string]interface{}{},
			setup: func(t *testing.T, path string) {
				os.MkdirAll(filepath.Dir(path), 0755)
				os.WriteFile(path, []byte("content"), 0644)
			},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("file still exists at %s", path)
				}
			},
		},
		{
			name: "delete existing directory",
			config: map[string]any{
				"type": "delete",
				"path": "testdata/delete_dir",
			},
			variables: map[string]interface{}{},
			setup: func(t *testing.T, path string) {
				os.MkdirAll(path, 0755)
				os.WriteFile(filepath.Join(path, "file.txt"), []byte("content"), 0644)
			},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("directory still exists at %s", path)
				}
			},
		},
		{
			name: "delete non-existing path",
			config: map[string]any{
				"type": "delete",
				"path": "testdata/non_existing",
			},
			variables:  map[string]interface{}{},
			wantHandle: "success", // RemoveAll returns nil if path doesn't exist
		},
		{
			name: "delete with template",
			config: map[string]any{
				"type": "delete",
				"path": "testdata/{{target}}",
			},
			variables: map[string]interface{}{"target": "delete_me.txt"},
			setup: func(t *testing.T, path string) {
				os.MkdirAll(filepath.Dir(path), 0755)
				os.WriteFile(path, []byte("content"), 0644)
			},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("file still exists at %s", path)
				}
			},
		},
		{
			name: "delete empty path",
			config: map[string]any{
				"type": "delete",
				"path": "",
			},
			variables:   map[string]interface{}{},
			wantHandle:  "error",
			wantErr:     true,
			errContains: "path is required",
		},
		{
			name: "delete multiple paths",
			config: map[string]any{
				"type": "delete",
				"path": "testdata/f1.txt\ntestdata/f2.txt",
			},
			variables: map[string]interface{}{},
			setup: func(t *testing.T, path string) {
				os.MkdirAll("testdata", 0755)
				os.WriteFile("testdata/f1.txt", []byte("1"), 0644)
				os.WriteFile("testdata/f2.txt", []byte("2"), 0644)
			},
			wantHandle: "success",
			verify: func(t *testing.T, path string) {
				if _, err := os.Stat("testdata/f1.txt"); !os.IsNotExist(err) {
					t.Errorf("f1.txt still exists")
				}
				if _, err := os.Stat("testdata/f2.txt"); !os.IsNotExist(err) {
					t.Errorf("f2.txt still exists")
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := &FSNode{Action: node.ActionFromMap(tt.config)}
			pathVal := node.FieldValue(n.Action, "path")
			path := ""
			if pathVal != nil && pathVal.(string) != "" {
				path = node.ParseTemplate(pathVal.(string), tt.variables)
			}

			if tt.setup != nil {
				tt.setup(t, path)
			}

			ctx := &node.NodeContext{
				Stop:      make(chan struct{}),
				Variables: tt.variables,
			}

			result, err := n.Execute(ctx)

			if tt.wantErr {
				if err == nil {
					t.Errorf("Execute() expected error, got nil")
					return
				}
				if tt.errContains != "" && !contains(err.Error(), tt.errContains) {
					t.Errorf("Execute() error = %v, want error containing %v", err, tt.errContains)
				}
				if result.Handle != tt.wantHandle {
					t.Errorf("Execute() handle = %v, want %v", result.Handle, tt.wantHandle)
				}
				return
			}

			if err != nil {
				t.Errorf("Execute() unexpected error = %v", err)
				return
			}

			if result.Handle != tt.wantHandle {
				t.Errorf("Execute() handle = %v, want %v", result.Handle, tt.wantHandle)
			}

			if tt.verify != nil {
				tt.verify(t, path)
			}
		})
	}

	// Cleanup
	os.RemoveAll("testdata")
}

func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
