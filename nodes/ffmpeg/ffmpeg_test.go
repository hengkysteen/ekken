package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ekken/internal/features/workflow/node"
)

func TestFFmpegRegistration(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("ffmpeg")
	if !ok {
		t.Fatalf("expected ffmpeg node to be registered")
	}
	if spec.DefaultAction != "render_video" {
		t.Fatalf("expected default action render_video, got %q", spec.DefaultAction)
	}
	if len(spec.Actions) != 4 {
		t.Fatalf("expected 4 actions, got %d", len(spec.Actions))
	}
}

func TestParseResolution(t *testing.T) {
	w, h := parseResolution("1080x1920")
	if w != 1080 || h != 1920 {
		t.Fatalf("expected 1080x1920, got %dx%d", w, h)
	}
	w, h = parseResolution("invalid")
	if w != 1080 || h != 1920 {
		t.Fatalf("expected fallback 1080x1920, got %dx%d", w, h)
	}
}

func TestResolveVideoOutputPath(t *testing.T) {
	expectedName := time.Now().Format("02012006") + "-video.mp4"
	got := resolveVideoOutputPath("/tmp/out")
	want := filepath.Join("/tmp/out", expectedName)
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
	if explicit := resolveVideoOutputPath("/tmp/custom.mp4"); !strings.HasSuffix(explicit, "custom.mp4") {
		t.Fatalf("expected explicit file path unchanged, got %q", explicit)
	}
}

func TestRenderVideoWithASSIntegration(t *testing.T) {
	bin := defaultFFmpegPath()
	hasASS, _ := probeFFmpegFilters(bin)
	if !hasASS {
		t.Skipf("skipping integration test: %s lacks 'ass' filter", bin)
	}

	dir := t.TempDir()
	assPath := filepath.Join(dir, "test.ass")
	assContent := "[Script Info]\nScriptType: v4.00+\nPlayResX: 384\nPlayResY: 288\n\n" +
		"[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n" +
		"Style: Default,Arial,18,&H00FFFFFF,&H0000D7FF,&H00000000,&H80000000,-1,0,0,0,100,100,0,0,1,2,1,2,10,10,60,1\n\n" +
		"[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n" +
		"Dialogue: 0,0:00:00.00,0:00:01.00,Default,,0,0,0,,Hello Ekken\n"
	if err := os.WriteFile(assPath, []byte(assContent), 0o644); err != nil {
		t.Fatalf("write ass: %v", err)
	}

	outPath := filepath.Join(dir, "out.mp4")
	n := &FFmpegNode{
		Action: node.Action{
			Type: "render_video",
			Fields: []node.NodeField{
				{Key: "ffmpeg_path", Value: bin},
				{Key: "visual_source", Value: "blank"},
				{Key: "subtitle_path", Value: assPath},
				{Key: "output_path", Value: outPath},
				{Key: "resolution", Value: "320x240"},
				{Key: "duration", Value: 1.0},
				{Key: "fps", Value: 15},
				{Key: "encoder", Value: "libx264"},
			},
		},
	}

	res, err := n.Execute(&node.NodeContext{
		Context:   context.Background(),
		Variables: map[string]any{},
		Metadata:  map[string]any{},
	})
	if err != nil {
		t.Fatalf("render_video with ass failed using %s: %v", bin, err)
	}
	if res.Handle != "success" {
		t.Fatalf("expected success handle, got %q", res.Handle)
	}
	info, err := os.Stat(outPath)
	if err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty output mp4 at %s, err=%v", outPath, err)
	}
	t.Logf("rendered %s (%d bytes) using %s", outPath, info.Size(), bin)
}

func TestMixAudioIntegration(t *testing.T) {
	bin, err := resolveFFmpegBin("")
	if err != nil {
		t.Skipf("skipping mix_audio integration test: %v", err)
	}

	dir := t.TempDir()
	primaryPath := filepath.Join(dir, "primary.wav")
	bgmPath := filepath.Join(dir, "bgm.wav")
	outPath := filepath.Join(dir, "mixed.mp3")

	if err := exec.Command(bin, "-y", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=1", primaryPath).Run(); err != nil {
		t.Fatalf("create primary audio: %v", err)
	}
	if err := exec.Command(bin, "-y", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=220:duration=0.5", bgmPath).Run(); err != nil {
		t.Fatalf("create bgm audio: %v", err)
	}

	n := &FFmpegNode{
		Action: node.Action{
			Type: "mix_audio",
			Fields: []node.NodeField{
				{Key: "ffmpeg_path", Value: bin},
				{Key: "primary_audio", Value: primaryPath},
				{Key: "bgm_audio", Value: bgmPath},
				{Key: "output_path", Value: outPath},
				{Key: "primary_volume", Value: 1.0},
				{Key: "bgm_volume", Value: 0.25},
				{Key: "outro_fade", Value: 0.5},
				{Key: "loop_bgm", Value: true},
				{Key: "ducking", Value: true},
				{Key: "normalize_bgm", Value: true},
			},
		},
	}

	res, err := n.Execute(&node.NodeContext{
		Context:   context.Background(),
		Variables: map[string]any{},
		Metadata:  map[string]any{},
	})
	if err != nil {
		t.Fatalf("mix_audio failed: %v", err)
	}
	if res.Handle != "success" {
		t.Fatalf("expected success handle, got %q", res.Handle)
	}
	info, err := os.Stat(outPath)
	if err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty output mp3 at %s, err=%v", outPath, err)
	}
	t.Logf("mixed %s (%d bytes) using %s", outPath, info.Size(), bin)
}
