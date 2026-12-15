package subtitle

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ekken/internal/features/workflow/node"
)

func TestSubtitleRegistration(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("subtitle")
	if !ok {
		t.Fatalf("expected subtitle node to be registered")
	}
	if spec.DefaultAction != "generate_ass" {
		t.Fatalf("expected default action generate_ass, got %q", spec.DefaultAction)
	}
	if len(spec.Actions) != 2 {
		t.Fatalf("expected 2 actions, got %d", len(spec.Actions))
	}
}

func TestSubtitleGenerateSRTAndASS(t *testing.T) {
	dir := t.TempDir()
	timingsPath := filepath.Join(dir, "audio.words.json")
	srtPath := filepath.Join(dir, "out.srt")
	assPath := filepath.Join(dir, "out.ass")

	timingsJSON := `[
		{"word": "Hello", "start": 0.0, "end": 1.0},
		{"word": "world", "start": 1.0, "end": 2.0},
		{"word": "from", "start": 2.0, "end": 3.0},
		{"word": "Ekken", "start": 3.0, "end": 4.0}
	]`
	if err := os.WriteFile(timingsPath, []byte(timingsJSON), 0o644); err != nil {
		t.Fatalf("write timings: %v", err)
	}

	ctx := &node.NodeContext{
		Context:   context.Background(),
		Variables: map[string]any{"timings": timingsPath},
		Metadata:  map[string]any{},
	}

	srtNode := &SubtitleNode{
		Action: node.Action{
			Type: "generate_srt",
			Fields: []node.NodeField{
				{Key: "timings_path", Value: "{{timings}}"},
				{Key: "output_dir", Value: dir},
				{Key: "file_name", Value: "out.srt"},
				{Key: "words_per_line", Value: 2},
			},
		},
	}
	res, err := srtNode.Execute(ctx)
	if err != nil {
		t.Fatalf("generate_srt failed: %v", err)
	}
	if res.Handle != "success" {
		t.Fatalf("expected success handle, got %q", res.Handle)
	}
	rawSRT, err := os.ReadFile(srtPath)
	if err != nil {
		t.Fatalf("read srt: %v", err)
	}
	if !strings.Contains(string(rawSRT), "00:00:00,000 --> 00:00:02,000\nHello world") {
		t.Fatalf("unexpected srt content:\n%s", string(rawSRT))
	}

	assNode := &SubtitleNode{
		Action: node.Action{
			Type: "generate_ass",
			Fields: []node.NodeField{
				{Key: "timings_path", Value: "{{timings}}"},
				{Key: "output_dir", Value: dir},
				{Key: "file_name", Value: "out.ass"},
				{Key: "words_per_line", Value: 2},
				{Key: "uppercase", Value: true},
			},
		},
	}
	res, err = assNode.Execute(ctx)
	if err != nil {
		t.Fatalf("generate_ass failed: %v", err)
	}
	if res.Handle != "success" {
		t.Fatalf("expected success handle, got %q", res.Handle)
	}
	rawASS, err := os.ReadFile(assPath)
	if err != nil {
		t.Fatalf("read ass: %v", err)
	}
	if !strings.Contains(string(rawASS), "[V4+ Styles]") || !strings.Contains(string(rawASS), "HELLO") {
		t.Fatalf("unexpected ass content:\n%s", string(rawASS))
	}
}
