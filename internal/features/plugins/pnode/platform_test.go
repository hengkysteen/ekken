package pnode

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"ekken/internal/features/plugins/kind"
)

func TestPluginPlatforms(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app"), nil, 0700); err != nil {
		t.Fatal(err)
	}
	const node = `{"type":"fixture","label":"Fixture","tags":["test"],"actions":[{"type":"run"}],"output_handles":["success"]}`
	for name, fields := range map[string]string{
		"single":     `"node":` + node,
		"persistent": `"id":"fixture","label":"Fixture","protocol_version":1,"nodes":[` + node + `]`,
	} {
		t.Run(name, func(t *testing.T) {
			for _, arch := range []string{runtime.GOARCH, "other"} {
				raw := fmt.Sprintf(`{"runner":"./app","platforms":["%s/%s"],%s}`, runtime.GOOS, arch, fields)
				err := ValidateManifest(kind.Plugin{SourcePath: dir, Spec: []byte(raw)})
				if arch == runtime.GOARCH {
					if err != nil {
						t.Fatal(err)
					}
				} else if err == nil || !strings.Contains(err.Error(), "does not support") {
					t.Fatalf("expected architecture rejection, got %v", err)
				}
			}
		})
	}
}
