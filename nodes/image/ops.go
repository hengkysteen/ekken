package imagenode

import (
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ekken/internal/features/workflow/node"

	"github.com/HugoSmits86/nativewebp"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	_ "golang.org/x/image/webp"
)

func loadImage(path string) (image.Image, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", fmt.Errorf("failed to open image '%s': %w", path, err)
	}
	defer f.Close()
	img, format, err := image.Decode(f)
	if err != nil {
		return nil, "", fmt.Errorf("failed to decode image '%s': %w", path, err)
	}
	return img, format, nil
}

func toNRGBA(src image.Image) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(dst, dst.Bounds(), src, b.Min, xdraw.Src)
	return dst
}

func scaleImage(src image.Image, dstW, dstH int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	return dst
}

func formatFromPath(path string, fallback string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "jpeg"
	case ".png":
		return "png"
	case ".webp":
		return "webp"
	default:
		if fallback != "" {
			return normalizeFormat(fallback)
		}
		return "png"
	}
}

func normalizeFormat(f string) string {
	switch strings.ToLower(strings.TrimPrefix(strings.TrimSpace(f), ".")) {
	case "jpg", "jpeg":
		return "jpeg"
	case "png":
		return "png"
	case "webp":
		return "webp"
	default:
		return strings.ToLower(strings.TrimSpace(f))
	}
}

func mimeForFormat(format string) string {
	switch normalizeFormat(format) {
	case "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "webp":
		return "image/webp"
	case "gif":
		return "image/gif"
	default:
		return "application/octet-stream"
	}
}

func saveImage(ctx *node.NodeContext, img image.Image, outPath, format string, quality int) (int64, error) {
	if isStopped(ctx) {
		return 0, node.ErrNodeStopped
	}
	if err := ensureParentDir(outPath); err != nil {
		return 0, fmt.Errorf("failed to create output directory: %w", err)
	}
	if quality < 1 {
		quality = 1
	}
	if quality > 100 {
		quality = 100
	}

	f, err := os.Create(outPath)
	if err != nil {
		return 0, fmt.Errorf("failed to create output image '%s': %w", outPath, err)
	}
	defer f.Close()

	switch normalizeFormat(format) {
	case "jpeg":
		if err := jpeg.Encode(f, img, &jpeg.Options{Quality: quality}); err != nil {
			return 0, fmt.Errorf("failed to encode jpeg: %w", err)
		}
	case "png":
		enc := png.Encoder{CompressionLevel: png.DefaultCompression}
		if quality <= 40 {
			enc.CompressionLevel = png.BestCompression
		} else if quality >= 95 {
			enc.CompressionLevel = png.BestSpeed
		}
		if err := enc.Encode(f, img); err != nil {
			return 0, fmt.Errorf("failed to encode png: %w", err)
		}
	case "webp":
		level := nativewebp.DefaultCompression
		if quality <= 40 {
			level = nativewebp.BestCompression
		} else if quality >= 95 {
			level = nativewebp.BestSpeed
		}
		if err := nativewebp.Encode(f, img, &nativewebp.Options{CompressionLevel: level}); err != nil {
			return 0, fmt.Errorf("failed to encode webp: %w", err)
		}
	default:
		return 0, fmt.Errorf("unsupported output format '%s' (supported: jpg, png, webp)", format)
	}

	info, err := f.Stat()
	if err != nil {
		return 0, nil
	}
	return info.Size(), nil
}

func (n *ImageNode) executeInfo(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}

	stat, err := os.Stat(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to stat image '%s': %w", filePath, err)
	}
	if stat.IsDir() {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("'%s' is a directory, expected an image file", filePath)
	}

	f, err := os.Open(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to open image '%s': %w", filePath, err)
	}
	defer f.Close()

	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("failed to decode image config: %w", err)
	}

	return jsonResult(map[string]any{
		"file_path":  filePath,
		"file_name":  filepath.Base(filePath),
		"width":      cfg.Width,
		"height":     cfg.Height,
		"format":     format,
		"mime_type":  mimeForFormat(format),
		"size_bytes": stat.Size(),
	}), nil
}

func (n *ImageNode) executeResize(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}

	reqW := int(getFloatField(n.Action, "width", 0))
	reqH := int(getFloatField(n.Action, "height", 0))
	if reqW <= 0 && reqH <= 0 {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("width or height must be greater than 0")
	}
	keepAspect := getBoolField(n.Action, "keep_aspect_ratio", true)
	quality := int(getFloatField(n.Action, "quality", 90))

	src, srcFmt, err := loadImage(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}
	srcW, srcH := src.Bounds().Dx(), src.Bounds().Dy()
	if srcW <= 0 || srcH <= 0 {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("invalid source image dimensions")
	}

	dstW, dstH := reqW, reqH
	if keepAspect {
		switch {
		case reqW > 0 && reqH <= 0:
			dstH = maxInt(1, int(math.Round(float64(srcH)*float64(reqW)/float64(srcW))))
		case reqH > 0 && reqW <= 0:
			dstW = maxInt(1, int(math.Round(float64(srcW)*float64(reqH)/float64(srcH))))
		default:
			scale := math.Min(float64(reqW)/float64(srcW), float64(reqH)/float64(srcH))
			dstW = maxInt(1, int(math.Round(float64(srcW)*scale)))
			dstH = maxInt(1, int(math.Round(float64(srcH)*scale)))
		}
	} else {
		if dstW <= 0 {
			dstW = srcW
		}
		if dstH <= 0 {
			dstH = srcH
		}
	}

	outImg := scaleImage(src, dstW, dstH)
	outFmt := formatFromPath(outPath, srcFmt)
	size, err := saveImage(ctx, outImg, outPath, outFmt, quality)
	if err != nil {
		if err == node.ErrNodeStopped {
			return node.NodeExecutionResult{}, err
		}
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	return jsonResult(map[string]any{
		"output_path": outPath,
		"mime_type":   mimeForFormat(outFmt),
		"format":      outFmt,
		"width":       dstW,
		"height":      dstH,
		"size_bytes":  size,
	}), nil
}

func (n *ImageNode) executeCrop(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}

	preset := strings.ToLower(getStringField(n.Action, "preset", ctx.Variables))
	if preset == "" {
		preset = "1:1"
	}
	anchor := strings.ToLower(getStringField(n.Action, "anchor", ctx.Variables))
	if anchor == "" {
		anchor = "center"
	}
	quality := int(getFloatField(n.Action, "quality", 90))

	src, srcFmt, err := loadImage(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}
	rgba := toNRGBA(src)
	srcW, srcH := rgba.Bounds().Dx(), rgba.Bounds().Dy()

	var rect image.Rectangle
	if preset == "custom" {
		x := int(getFloatField(n.Action, "x", 0))
		y := int(getFloatField(n.Action, "y", 0))
		w := int(getFloatField(n.Action, "width", 0))
		h := int(getFloatField(n.Action, "height", 0))
		if w <= 0 || h <= 0 {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("width and height must be > 0 for custom crop")
		}
		rect = image.Rect(x, y, x+w, y+h).Intersect(rgba.Bounds())
		if rect.Empty() {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("crop bounds are outside image (%dx%d)", srcW, srcH)
		}
	} else {
		ratioW, ratioH, ok := parseAspectPreset(preset)
		if !ok {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown crop preset '%s'", preset)
		}
		targetRatio := ratioW / ratioH
		srcRatio := float64(srcW) / float64(srcH)

		var cropW, cropH int
		if srcRatio > targetRatio {
			cropH = srcH
			cropW = maxInt(1, int(math.Round(float64(srcH)*targetRatio)))
		} else {
			cropW = srcW
			cropH = maxInt(1, int(math.Round(float64(srcW)/targetRatio)))
		}

		x := (srcW - cropW) / 2
		y := (srcH - cropH) / 2
		switch anchor {
		case "top":
			y = 0
		case "bottom":
			y = srcH - cropH
		case "left":
			x = 0
		case "right":
			x = srcW - cropW
		}
		rect = image.Rect(x, y, x+cropW, y+cropH)
	}

	cropped := image.NewNRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	xdraw.Draw(cropped, cropped.Bounds(), rgba, rect.Min, xdraw.Src)

	outFmt := formatFromPath(outPath, srcFmt)
	size, err := saveImage(ctx, cropped, outPath, outFmt, quality)
	if err != nil {
		if err == node.ErrNodeStopped {
			return node.NodeExecutionResult{}, err
		}
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	return jsonResult(map[string]any{
		"output_path": outPath,
		"mime_type":   mimeForFormat(outFmt),
		"format":      outFmt,
		"preset":      preset,
		"width":       cropped.Bounds().Dx(),
		"height":      cropped.Bounds().Dy(),
		"size_bytes":  size,
	}), nil
}

func (n *ImageNode) executeConvert(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}

	targetFmt := normalizeFormat(getStringField(n.Action, "format", ctx.Variables))
	if targetFmt == "" {
		targetFmt = formatFromPath(outPath, "webp")
	}
	quality := int(getFloatField(n.Action, "quality", 85))

	src, _, err := loadImage(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	size, err := saveImage(ctx, src, outPath, targetFmt, quality)
	if err != nil {
		if err == node.ErrNodeStopped {
			return node.NodeExecutionResult{}, err
		}
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	return jsonResult(map[string]any{
		"output_path": outPath,
		"mime_type":   mimeForFormat(targetFmt),
		"format":      targetFmt,
		"width":       src.Bounds().Dx(),
		"height":      src.Bounds().Dy(),
		"size_bytes":  size,
	}), nil
}

func (n *ImageNode) executeWatermark(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}

	wmType := strings.ToLower(getStringField(n.Action, "watermark_type", ctx.Variables))
	if wmType == "" {
		wmType = "text"
	}
	pos := strings.ToLower(getStringField(n.Action, "position", ctx.Variables))
	if pos == "" {
		pos = "bottom-right"
	}
	opacity := clampFloat(getFloatField(n.Action, "opacity", 0.45), 0.05, 1.0)
	margin := maxInt(0, int(getFloatField(n.Action, "margin", 20)))

	src, srcFmt, err := loadImage(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}
	canvas := toNRGBA(src)
	cw, ch := canvas.Bounds().Dx(), canvas.Bounds().Dy()

	switch wmType {
	case "logo":
		logoPath := getStringField(n.Action, "logo_path", ctx.Variables)
		if logoPath == "" {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("logo_path is required for logo watermark")
		}
		logoImg, _, err := loadImage(logoPath)
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, err
		}
		scaleRatio := clampFloat(getFloatField(n.Action, "scale", 0.2), 0.05, 1.0)
		targetW := maxInt(1, int(math.Round(float64(cw)*scaleRatio)))
		targetH := maxInt(1, int(math.Round(float64(logoImg.Bounds().Dy())*float64(targetW)/float64(logoImg.Bounds().Dx()))))
		scaledLogo := scaleImage(logoImg, targetW, targetH)
		applyOpacity(scaledLogo, opacity)

		ox, oy := calcCornerPosition(pos, cw, ch, targetW, targetH, margin)
		xdraw.Draw(canvas, image.Rect(ox, oy, ox+targetW, oy+targetH), scaledLogo, image.Point{}, xdraw.Over)

	case "text":
		text := getStringField(n.Action, "text", ctx.Variables)
		if text == "" {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("text is required for text watermark")
		}
		fontSize := clampFloat(getFloatField(n.Action, "font_size", 32), 8, 200)
		col := parseHexColor(getStringField(n.Action, "color", ctx.Variables), color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		col.A = uint8(math.Round(255 * opacity))

		face, err := loadFontFace(fontSize, true)
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, err
		}
		defer face.Close()

		tw, th, ascent := measureText(face, text)
		ox, oy := calcCornerPosition(pos, cw, ch, tw, th, margin)
		drawText(canvas, face, text, ox, oy+ascent, col)

	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown watermark_type '%s' (expected 'text' or 'logo')", wmType)
	}

	outFmt := formatFromPath(outPath, srcFmt)
	size, err := saveImage(ctx, canvas, outPath, outFmt, 90)
	if err != nil {
		if err == node.ErrNodeStopped {
			return node.NodeExecutionResult{}, err
		}
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	return jsonResult(map[string]any{
		"output_path":    outPath,
		"mime_type":      mimeForFormat(outFmt),
		"format":         outFmt,
		"watermark_type": wmType,
		"width":          cw,
		"height":         ch,
		"size_bytes":     size,
	}), nil
}

func (n *ImageNode) executeTextOverlay(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	filePath := getStringField(n.Action, "file_path", ctx.Variables)
	text := getStringField(n.Action, "text", ctx.Variables)
	outPath := getStringField(n.Action, "output_path", ctx.Variables)
	if filePath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("file_path is required")
	}
	if text == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("text is required")
	}
	if outPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_path is required")
	}

	pos := strings.ToLower(getStringField(n.Action, "position", ctx.Variables))
	if pos == "" {
		pos = "bottom"
	}
	fontSize := clampFloat(getFloatField(n.Action, "font_size", 36), 8, 200)
	padding := maxInt(0, int(getFloatField(n.Action, "padding", 16)))
	bgOpacity := clampFloat(getFloatField(n.Action, "bg_opacity", 0.55), 0, 1)
	bold := getBoolField(n.Action, "bold", true)

	textCol := parseHexColor(getStringField(n.Action, "color", ctx.Variables), color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	bgCol := parseHexColor(getStringField(n.Action, "bg_color", ctx.Variables), color.NRGBA{R: 0, G: 0, B: 0, A: 255})
	bgCol.A = uint8(math.Round(255 * bgOpacity))

	src, srcFmt, err := loadImage(filePath)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}
	canvas := toNRGBA(src)
	cw, ch := canvas.Bounds().Dx(), canvas.Bounds().Dy()

	face, err := loadFontFace(fontSize, bold)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}
	defer face.Close()

	tw, th, ascent := measureText(face, text)
	bandH := th + padding*2
	var bandY int
	switch pos {
	case "top":
		bandY = 0
	case "center":
		bandY = (ch - bandH) / 2
	default: // bottom
		bandY = ch - bandH
	}

	if bgCol.A > 0 {
		bandRect := image.Rect(0, bandY, cw, bandY+bandH).Intersect(canvas.Bounds())
		xdraw.Draw(canvas, bandRect, &image.Uniform{C: bgCol}, image.Point{}, xdraw.Over)
	}

	tx := (cw - tw) / 2
	if tx < padding {
		tx = padding
	}
	ty := bandY + padding + ascent
	drawText(canvas, face, text, tx, ty, textCol)

	outFmt := formatFromPath(outPath, srcFmt)
	size, err := saveImage(ctx, canvas, outPath, outFmt, 90)
	if err != nil {
		if err == node.ErrNodeStopped {
			return node.NodeExecutionResult{}, err
		}
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	return jsonResult(map[string]any{
		"output_path": outPath,
		"mime_type":   mimeForFormat(outFmt),
		"format":      outFmt,
		"width":       cw,
		"height":      ch,
		"size_bytes":  size,
	}), nil
}

func parseAspectPreset(preset string) (float64, float64, bool) {
	switch preset {
	case "1:1":
		return 1, 1, true
	case "4:5":
		return 4, 5, true
	case "9:16":
		return 9, 16, true
	case "16:9":
		return 16, 9, true
	default:
		return 0, 0, false
	}
}

func loadFontFace(size float64, bold bool) (font.Face, error) {
	ttf := goregular.TTF
	if bold {
		ttf = gobold.TTF
	}
	parsed, err := opentype.Parse(ttf)
	if err != nil {
		return nil, fmt.Errorf("failed to parse embedded font: %w", err)
	}
	return opentype.NewFace(parsed, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
}

func measureText(face font.Face, text string) (width, height, ascent int) {
	d := &font.Drawer{Face: face}
	width = d.MeasureString(text).Ceil()
	m := face.Metrics()
	ascent = m.Ascent.Ceil()
	height = (m.Ascent + m.Descent).Ceil()
	return width, height, ascent
}

func drawText(dst *image.NRGBA, face font.Face, text string, x, baselineY int, col color.NRGBA) {
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face,
		Dot:  fixed.P(x, baselineY),
	}
	d.DrawString(text)
}

func applyOpacity(img *image.NRGBA, opacity float64) {
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = uint8(math.Round(float64(img.Pix[i]) * opacity))
	}
}

func calcCornerPosition(pos string, cw, ch, ow, oh, margin int) (int, int) {
	switch pos {
	case "top-left":
		return margin, margin
	case "top-right":
		return cw - ow - margin, margin
	case "bottom-left":
		return margin, ch - oh - margin
	case "center":
		return (cw - ow) / 2, (ch - oh) / 2
	default: // bottom-right
		return cw - ow - margin, ch - oh - margin
	}
}

func parseHexColor(raw string, fallback color.NRGBA) color.NRGBA {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return fallback
	}
	r, err1 := strconv.ParseUint(s[0:2], 16, 8)
	g, err2 := strconv.ParseUint(s[2:4], 16, 8)
	b, err3 := strconv.ParseUint(s[4:6], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return fallback
	}
	return color.NRGBA{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}
}

func clampFloat(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
