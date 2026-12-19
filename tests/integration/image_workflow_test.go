package integration

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ekken/internal/features/workflow"
	"ekken/internal/features/workflow/node"
	_ "ekken/nodes"
)

func writeColoredPNG(t *testing.T, path string, w, h int, col color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, col)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create png: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
}

// TestIntegration_ImageEcommerceCatalogWorkflow exercises a real SME/e-commerce photo pipeline:
// Folder Watcher -> Crop 1:1 -> Resize 600px -> Logo Watermark -> Promo Text Overlay -> Convert WebP -> Info + LogMedia capture.
func TestIntegration_ImageEcommerceCatalogWorkflow(t *testing.T) {
	rootDir := t.TempDir()
	rawDir := filepath.Join(rootDir, "raw_photos")
	outDir := filepath.Join(rootDir, "catalog")
	if err := os.MkdirAll(rawDir, 0o755); err != nil {
		t.Fatalf("mkdir rawDir: %v", err)
	}

	logoPath := filepath.Join(rootDir, "brand_logo.png")
	writeColoredPNG(t, logoPath, 120, 120, color.RGBA{R: 255, G: 215, B: 0, A: 255})

	croppedPath := filepath.Join(outDir, "step1_crop.png")
	resizedPath := filepath.Join(outDir, "step2_resize.png")
	watermarkedPath := filepath.Join(outDir, "step3_watermark.png")
	overlayPath := filepath.Join(outDir, "step4_overlay.png")
	finalWebP := filepath.Join(outDir, "final_catalog.webp")

	wf := workflow.Workflow{
		ID:   "wf-image-catalog-e2e",
		Name: "Auto-Prepare Product Photo for Catalog",
		Nodes: []node.Node{
			{
				ID:   "n1_watch",
				Meta: node.Meta{Type: "file_watch"},
				Action: node.Action{
					Type:        "on_change",
					HasResponse: true,
					ResponseVar: "watch_res",
					Fields: []node.NodeField{
						{Key: "folder_path", Value: rawDir},
						{Key: "events", Value: "created"},
						{Key: "extensions", Value: ".png, .jpg"},
						{Key: "debounce_ms", Value: 80},
						{Key: "poll_interval_ms", Value: 50},
						{Key: "count", Value: 1},
					},
				},
			},
			{
				ID:   "n2_crop",
				Meta: node.Meta{Type: "image"},
				Action: node.Action{
					Type:        "crop",
					HasResponse: true,
					ResponseVar: "crop_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{watch_res.file_path}}"},
						{Key: "preset", Value: "1:1"},
						{Key: "anchor", Value: "center"},
						{Key: "output_path", Value: croppedPath},
					},
				},
			},
			{
				ID:   "n3_resize",
				Meta: node.Meta{Type: "image"},
				Action: node.Action{
					Type:        "resize",
					HasResponse: true,
					ResponseVar: "resize_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{crop_res.output_path}}"},
						{Key: "width", Value: 600},
						{Key: "keep_aspect_ratio", Value: true},
						{Key: "output_path", Value: resizedPath},
					},
				},
			},
			{
				ID:   "n4_watermark",
				Meta: node.Meta{Type: "image"},
				Action: node.Action{
					Type:        "watermark",
					HasResponse: true,
					ResponseVar: "wm_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{resize_res.output_path}}"},
						{Key: "watermark_type", Value: "logo"},
						{Key: "logo_path", Value: logoPath},
						{Key: "position", Value: "bottom-right"},
						{Key: "opacity", Value: 0.5},
						{Key: "scale", Value: 0.2},
						{Key: "output_path", Value: watermarkedPath},
					},
				},
			},
			{
				ID:   "n5_overlay",
				Meta: node.Meta{Type: "image"},
				Action: node.Action{
					Type:        "text_overlay",
					HasResponse: true,
					ResponseVar: "overlay_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{wm_res.output_path}}"},
						{Key: "text", Value: "NEW ARRIVAL - 20% OFF"},
						{Key: "position", Value: "bottom"},
						{Key: "font_size", Value: 30},
						{Key: "output_path", Value: overlayPath},
					},
				},
			},
			{
				ID:   "n6_convert",
				Meta: node.Meta{Type: "image"},
				Action: node.Action{
					Type:        "convert",
					HasResponse: true,
					ResponseVar: "webp_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{overlay_res.output_path}}"},
						{Key: "format", Value: "webp"},
						{Key: "quality", Value: 85},
						{Key: "output_path", Value: finalWebP},
					},
				},
			},
			{
				ID:   "n7_info",
				Meta: node.Meta{Type: "image"},
				Action: node.Action{
					Type:        "info",
					HasResponse: true,
					ResponseVar: "info_res",
					Fields: []node.NodeField{
						{Key: "file_path", Value: "{{webp_res.output_path}}"},
					},
				},
			},
		},
		Edges: []node.Edge{
			{Source: "n1_watch", SourceHandle: "success", Target: "n2_crop"},
			{Source: "n2_crop", SourceHandle: "success", Target: "n3_resize"},
			{Source: "n3_resize", SourceHandle: "success", Target: "n4_watermark"},
			{Source: "n4_watermark", SourceHandle: "success", Target: "n5_overlay"},
			{Source: "n5_overlay", SourceHandle: "success", Target: "n6_convert"},
			{Source: "n6_convert", SourceHandle: "success", Target: "n7_info"},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	runner := workflow.New(nil, node.GlobalRegistry)

	type outcome struct {
		vars map[string]any
		err  error
	}
	ch := make(chan outcome, 1)
	go func() {
		vars, err := runner.RunWithResult(ctx, wf)
		ch <- outcome{vars: vars, err: err}
	}()

	time.Sleep(120 * time.Millisecond)
	writeColoredPNG(t, filepath.Join(rawDir, "sneaker.png"), 1200, 800, color.RGBA{R: 45, G: 90, B: 140, A: 255})

	var out outcome
	select {
	case out = <-ch:
	case <-ctx.Done():
		t.Fatal("timed out waiting for image catalog workflow")
	}

	if out.err != nil {
		t.Fatalf("workflow failed: %v", out.err)
	}

	infoMap, ok := out.vars["info_res"].(map[string]any)
	if !ok {
		t.Fatalf("expected info_res map, got %T", out.vars["info_res"])
	}
	if infoMap["width"] != 600 || infoMap["height"] != 600 || infoMap["format"] != "webp" {
		t.Fatalf("unexpected final image info: %+v", infoMap)
	}

	// Verify Workflow Logs Render/Lightbox media capture detects output_path as image/webp
	rt := workflow.NewRuntimeService(nil, nil, nil, rootDir)
	media := rt.CaptureLogMedia(wf.ID, out.vars["webp_res"], &node.NodeResponseType{Mime: "application/json"})
	if media == nil {
		t.Fatal("expected CaptureLogMedia to capture webp output_path")
	}
	if media.Kind != "image" || media.Mime != "image/webp" {
		t.Fatalf("unexpected captured log media: %+v", media)
	}
}
