package imagenode

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"ekken/internal/features/workflow/node"
)

func newTestCtx() *node.NodeContext {
	ctx := context.Background()
	return &node.NodeContext{
		Stop:      ctx.Done(),
		Context:   ctx,
		Variables: map[string]any{},
	}
}

func writeSamplePNG(t *testing.T, path string, w, h int, col color.RGBA) {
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

func TestImageNodeRegistration(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("image")
	if !ok {
		t.Fatal("expected 'image' node to be registered")
	}
	expected := map[string]bool{
		"resize":       false,
		"crop":         false,
		"convert":      false,
		"watermark":    false,
		"text_overlay": false,
		"info":         false,
	}
	for _, a := range spec.Actions {
		if _, exists := expected[a.Type]; exists {
			expected[a.Type] = true
		}
	}
	for name, found := range expected {
		if !found {
			t.Errorf("expected action '%s' to be registered", name)
		}
	}
}

func TestImageInfoAndResize(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "photo.png")
	writeSamplePNG(t, src, 800, 400, color.RGBA{R: 30, G: 100, B: 200, A: 255})

	// 1. Info
	infoRes, err := (&ImageNode{Action: node.ActionFromMap(map[string]any{
		"type":      "info",
		"file_path": src,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("info failed: %v", err)
	}
	im := infoRes.Response.(map[string]any)
	if im["width"] != 800 || im["height"] != 400 || im["format"] != "png" {
		t.Fatalf("unexpected info response: %+v", im)
	}

	// 2. Resize keeping aspect ratio (width=400 -> height=200)
	resizedKeep := filepath.Join(dir, "resized_keep.png")
	res1, err := (&ImageNode{Action: node.ActionFromMap(map[string]any{
		"type":              "resize",
		"file_path":         src,
		"width":             400,
		"keep_aspect_ratio": true,
		"output_path":       resizedKeep,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("resize keep aspect failed: %v", err)
	}
	r1 := res1.Response.(map[string]any)
	if r1["width"] != 400 || r1["height"] != 200 || r1["output_path"] != resizedKeep {
		t.Fatalf("unexpected resize keep response: %+v", r1)
	}

	// 3. Resize ignoring aspect ratio (300x300)
	resizedExact := filepath.Join(dir, "resized_exact.jpg")
	res2, err := (&ImageNode{Action: node.ActionFromMap(map[string]any{
		"type":              "resize",
		"file_path":         src,
		"width":             300,
		"height":            300,
		"keep_aspect_ratio": false,
		"output_path":       resizedExact,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("resize exact failed: %v", err)
	}
	r2 := res2.Response.(map[string]any)
	if r2["width"] != 300 || r2["height"] != 300 || r2["format"] != "jpeg" {
		t.Fatalf("unexpected resize exact response: %+v", r2)
	}
}

func TestImageCropPresetsAndCustom(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "wide.png")
	writeSamplePNG(t, src, 800, 500, color.RGBA{R: 20, G: 180, B: 90, A: 255})

	// 1:1 preset -> 500x500
	sqPath := filepath.Join(dir, "square.png")
	resSq, err := (&ImageNode{Action: node.ActionFromMap(map[string]any{
		"type":        "crop",
		"file_path":   src,
		"preset":      "1:1",
		"anchor":      "center",
		"output_path": sqPath,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("crop 1:1 failed: %v", err)
	}
	mSq := resSq.Response.(map[string]any)
	if mSq["width"] != 500 || mSq["height"] != 500 {
		t.Fatalf("expected 500x500 for 1:1 crop, got %+v", mSq)
	}

	// 4:5 preset -> 400x500
	p45Path := filepath.Join(dir, "feed45.png")
	res45, err := (&ImageNode{Action: node.ActionFromMap(map[string]any{
		"type":        "crop",
		"file_path":   src,
		"preset":      "4:5",
		"output_path": p45Path,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("crop 4:5 failed: %v", err)
	}
	m45 := res45.Response.(map[string]any)
	if m45["width"] != 400 || m45["height"] != 500 {
		t.Fatalf("expected 400x500 for 4:5 crop, got %+v", m45)
	}

	// Custom bounds
	customPath := filepath.Join(dir, "custom.png")
	resCustom, err := (&ImageNode{Action: node.ActionFromMap(map[string]any{
		"type":        "crop",
		"file_path":   src,
		"preset":      "custom",
		"x":           100,
		"y":           50,
		"width":       250,
		"height":      150,
		"output_path": customPath,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("crop custom failed: %v", err)
	}
	mC := resCustom.Response.(map[string]any)
	if mC["width"] != 250 || mC["height"] != 150 {
		t.Fatalf("expected 250x150 for custom crop, got %+v", mC)
	}
}

func TestImageConvertPNGJPGWebPRoundtrip(t *testing.T) {
	dir := t.TempDir()
	srcPNG := filepath.Join(dir, "source.png")
	writeSamplePNG(t, srcPNG, 320, 240, color.RGBA{R: 200, G: 80, B: 40, A: 255})

	// PNG -> WebP
	webpPath := filepath.Join(dir, "out.webp")
	resW, err := (&ImageNode{Action: node.ActionFromMap(map[string]any{
		"type":        "convert",
		"file_path":   srcPNG,
		"format":      "webp",
		"quality":     80,
		"output_path": webpPath,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("convert png->webp failed: %v", err)
	}
	mw := resW.Response.(map[string]any)
	if mw["format"] != "webp" || mw["mime_type"] != "image/webp" {
		t.Fatalf("unexpected webp convert response: %+v", mw)
	}

	// WebP -> JPG (verifies pure-Go WebP decode + JPEG encode)
	jpgPath := filepath.Join(dir, "out.jpg")
	resJ, err := (&ImageNode{Action: node.ActionFromMap(map[string]any{
		"type":        "convert",
		"file_path":   webpPath,
		"format":      "jpg",
		"quality":     85,
		"output_path": jpgPath,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("convert webp->jpg failed: %v", err)
	}
	mj := resJ.Response.(map[string]any)
	if mj["format"] != "jpeg" || mj["width"] != 320 || mj["height"] != 240 {
		t.Fatalf("unexpected jpg convert response: %+v", mj)
	}
}

func TestImageWatermarkAndTextOverlay(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "product.png")
	logo := filepath.Join(dir, "logo.png")
	writeSamplePNG(t, src, 600, 400, color.RGBA{R: 25, G: 40, B: 65, A: 255})
	writeSamplePNG(t, logo, 100, 100, color.RGBA{R: 255, G: 200, B: 0, A: 255})

	// 1. Logo watermark
	wmLogoOut := filepath.Join(dir, "wm_logo.png")
	resLogo, err := (&ImageNode{Action: node.ActionFromMap(map[string]any{
		"type":           "watermark",
		"file_path":      src,
		"watermark_type": "logo",
		"logo_path":      logo,
		"position":       "bottom-right",
		"opacity":        0.5,
		"scale":          0.2,
		"output_path":    wmLogoOut,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("logo watermark failed: %v", err)
	}
	if resLogo.Response.(map[string]any)["output_path"] != wmLogoOut {
		t.Fatalf("unexpected logo watermark response: %+v", resLogo.Response)
	}

	// 2. Text watermark
	wmTextOut := filepath.Join(dir, "wm_text.png")
	resText, err := (&ImageNode{Action: node.ActionFromMap(map[string]any{
		"type":           "watermark",
		"file_path":      wmLogoOut,
		"watermark_type": "text",
		"text":           "© 2026 EKKEN",
		"position":       "top-left",
		"opacity":        0.7,
		"font_size":      28,
		"color":          "#FFFFFF",
		"output_path":    wmTextOut,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("text watermark failed: %v", err)
	}
	if resText.Response.(map[string]any)["output_path"] != wmTextOut {
		t.Fatalf("unexpected text watermark response: %+v", resText.Response)
	}

	// 3. Text overlay banner
	overlayOut := filepath.Join(dir, "overlay.png")
	resOverlay, err := (&ImageNode{Action: node.ActionFromMap(map[string]any{
		"type":        "text_overlay",
		"file_path":   wmTextOut,
		"text":        "FLASH SALE 50% OFF",
		"position":    "bottom",
		"font_size":   32,
		"color":       "#FFFFFF",
		"bg_color":    "#000000",
		"bg_opacity":  0.65,
		"bold":        true,
		"output_path": overlayOut,
	})}).Execute(newTestCtx())
	if err != nil {
		t.Fatalf("text_overlay failed: %v", err)
	}
	if resOverlay.Response.(map[string]any)["output_path"] != overlayOut {
		t.Fatalf("unexpected text_overlay response: %+v", resOverlay.Response)
	}
}

func TestImageStopAndErrorHandling(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	nc := &node.NodeContext{Stop: ctx.Done(), Context: ctx}

	n := &ImageNode{Action: node.ActionFromMap(map[string]any{"type": "info"})}
	if _, err := n.Execute(nc); err != node.ErrNodeStopped {
		t.Fatalf("expected ErrNodeStopped, got %v", err)
	}

	res, err := n.Execute(newTestCtx())
	if err == nil || res.Handle != "error" {
		t.Fatalf("expected error handle for missing file_path, got handle=%s err=%v", res.Handle, err)
	}
}
