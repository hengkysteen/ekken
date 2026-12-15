package ffmpeg

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ekken/internal/features/workflow/node"
)

type FFmpegNode struct {
	Action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "ffmpeg",
				Tags:        []string{"System", "Media"},
				Label:       "FFmpeg",
				Icon:        "https://www.svgrepo.com/show/532727/video.svg",
				Description: "Render video, burn subtitles, or merge audio.",
			},
			DefaultAction: "render_video",
			Actions: []node.Action{
				{
					Type:         "render_video",
					Label:        "Render Video",
					Description:  "Render MP4 from media, audio, and subtitles",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "ffmpeg_path", Type: "string", Default: defaultFFmpegPath(), Label: "FFmpeg Binary Path"},
						{Key: "visual_source", Type: "string", Default: "image", Label: "Visual Source", Options: []map[string]string{
							{"label": "Images", "value": "image"},
							{"label": "Video Clips", "value": "video"},
							{"label": "Blank Canvas", "value": "blank"},
						}},
						{Key: "media_paths", Type: "string", Default: "", Label: "Media Paths / Folder"},
						{Key: "bg_color", Type: "string", Default: "#000000", Label: "Background Color"},
						{Key: "audio_path", Type: "string", Default: "", Label: "Audio Path (Optional)"},
						{Key: "subtitle_path", Type: "string", Default: "", Label: "Subtitle Path (Optional)"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output Path"},
						{Key: "resolution", Type: "string", Default: "1080x1920", Label: "Resolution", Options: []map[string]string{
							{"label": "1080x1920 (9:16 Portrait)", "value": "1080x1920"},
							{"label": "1920x1080 (16:9 Landscape)", "value": "1920x1080"},
							{"label": "1080x1080 (1:1 Square)", "value": "1080x1080"},
						}},
						{Key: "duration", Type: "number", Default: 0, Label: "Duration (sec)"},
						{Key: "fps", Type: "number", Default: 30, Label: "FPS"},
						{Key: "animation", Type: "string", Default: "none", Label: "Image Animation", Options: []map[string]string{
							{"label": "None", "value": "none"},
							{"label": "Zoom In", "value": "zoom_in"},
							{"label": "Zoom Out", "value": "zoom_out"},
						}},
						{Key: "transition", Type: "string", Default: "fade", Label: "Transition", Options: []map[string]string{
							{"label": "Fade", "value": "fade"},
							{"label": "Hard Cut", "value": "hard_cut"},
							{"label": "Dynamic", "value": "dynamic"},
						}},
						{Key: "watermark_text", Type: "string", Default: "", Label: "Watermark Text"},
						{Key: "encoder", Type: "string", Default: "auto", Label: "Encoder", Options: []map[string]string{
							{"label": "Auto (Hardware / libx264)", "value": "auto"},
							{"label": "Software (libx264)", "value": "libx264"},
						}},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "ffmpeg_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/opt/homebrew/opt/ffmpeg-full/bin/ffmpeg",
								"helper":             "Requires FFmpeg full build (with libass & freetype), not the standard minimal build, to support subtitle burn-in and watermarks.",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "visual_source", Component: "select", Flex: 12},
							{Key: "resolution", Component: "select", Flex: 12},
						},
						{
							{Key: "media_paths", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                  "/tmp/img1.jpg, /tmp/img2.jpg or /tmp/media_folder",
								"helper":                       "One or more file paths (comma separated) or a directory",
								"native_file_picker":           true,
								"native_file_picker_multiple":  true,
								"native_file_picker_directory": true,
								"visible_if":                   map[string]any{"field": "visual_source", "values": []string{"image", "video"}},
							}},
						},
						{
							{Key: "bg_color", Component: "colorPicker", Flex: 12, Options: map[string]any{
								"visible_if": map[string]any{"field": "visual_source", "values": []string{"blank"}},
							}},
						},
						{
							{Key: "audio_path", Component: "input", Flex: 12, Options: map[string]any{"placeholder": "/tmp/audio.mp3", "native_file_picker": true}},
							{Key: "subtitle_path", Component: "input", Flex: 12, Options: map[string]any{"placeholder": "/tmp/subtitle.ass or .srt", "native_file_picker": true}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 16, Options: map[string]any{"placeholder": "/tmp/14122026-video.mp4", "native_file_picker_directory": true, "native_file_picker_append_filename": "{ddmmyyyy}-video.mp4"}},
							{Key: "duration", Component: "number", Flex: 8, Options: map[string]any{"min": 0, "step": 1, "helper": "0 = auto from audio duration (or 10s)"}},
						},
						{
							{Key: "fps", Component: "number", Flex: 6, Options: map[string]any{"min": 15, "max": 60}},
							{Key: "animation", Component: "select", Flex: 9, Options: map[string]any{
								"visible_if": map[string]any{"field": "visual_source", "values": []string{"image"}},
							}},
							{Key: "transition", Component: "select", Flex: 9, Options: map[string]any{
								"visible_if": map[string]any{"field": "visual_source", "values": []string{"image", "video"}},
							}},
						},
						{
							{Key: "watermark_text", Component: "input", Flex: 12, Options: map[string]any{"placeholder": "Optional watermark"}},
							{Key: "encoder", Component: "select", Flex: 12},
						},
					},
				},
				{
					Type:         "burn_subtitle",
					Label:        "Burn Subtitle",
					Description:  "Burn .ass or .srt onto video",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "ffmpeg_path", Type: "string", Default: defaultFFmpegPath(), Label: "FFmpeg Binary Path"},
						{Key: "video_path", Type: "string", Required: true, Label: "Video Path"},
						{Key: "subtitle_path", Type: "string", Required: true, Label: "Subtitle Path"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output Path"},
						{Key: "encoder", Type: "string", Default: "auto", Label: "Encoder", Options: []map[string]string{
							{"label": "Auto (Hardware / libx264)", "value": "auto"},
							{"label": "Software (libx264)", "value": "libx264"},
						}},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "ffmpeg_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/opt/homebrew/opt/ffmpeg-full/bin/ffmpeg",
								"helper":             "Requires FFmpeg full build (with libass & freetype), not the standard minimal build, to support subtitle burn-in and watermarks.",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "video_path", Component: "input", Flex: 12, Options: map[string]any{"placeholder": "/tmp/input.mp4", "native_file_picker": true}},
							{Key: "subtitle_path", Component: "input", Flex: 12, Options: map[string]any{"placeholder": "/tmp/subtitle.ass", "native_file_picker": true}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 16, Options: map[string]any{"placeholder": "/tmp/14122026-video.mp4", "native_file_picker_directory": true, "native_file_picker_append_filename": "{ddmmyyyy}-video.mp4"}},
							{Key: "encoder", Component: "select", Flex: 8},
						},
					},
				},
				{
					Type:         "merge_audio",
					Label:        "Merge Audio",
					Description:  "Attach or replace video audio track",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "ffmpeg_path", Type: "string", Default: defaultFFmpegPath(), Label: "FFmpeg Binary Path"},
						{Key: "video_path", Type: "string", Required: true, Label: "Video Path"},
						{Key: "audio_path", Type: "string", Required: true, Label: "Audio Path"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output Path"},
						{Key: "shortest", Type: "boolean", Default: true, Label: "Trim to Shortest"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "ffmpeg_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/opt/homebrew/opt/ffmpeg-full/bin/ffmpeg",
								"helper":             "Requires FFmpeg full build (with libass & freetype), not the standard minimal build, to support subtitle burn-in and watermarks.",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "video_path", Component: "input", Flex: 12, Options: map[string]any{"placeholder": "/tmp/input.mp4", "native_file_picker": true}},
							{Key: "audio_path", Component: "input", Flex: 12, Options: map[string]any{"placeholder": "/tmp/audio.mp3", "native_file_picker": true}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 16, Options: map[string]any{"placeholder": "/tmp/14122026-video.mp4", "native_file_picker_directory": true, "native_file_picker_append_filename": "{ddmmyyyy}-video.mp4"}},
							{Key: "shortest", Component: "switch", Flex: 8},
						},
					},
				},
				{
					Type:         "mix_audio",
					Label:        "Mix Audio",
					Description:  "Mix primary audio with background music",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "ffmpeg_path", Type: "string", Default: defaultFFmpegPath(), Label: "FFmpeg Binary Path"},
						{Key: "primary_audio", Type: "string", Required: true, Label: "Primary Audio"},
						{Key: "bgm_audio", Type: "string", Default: "", Label: "Background Audio"},
						{Key: "output_path", Type: "string", Required: true, Label: "Output Path"},
						{Key: "primary_volume", Type: "number", Default: 1.0, Label: "Primary Volume"},
						{Key: "bgm_volume", Type: "number", Default: 0.25, Label: "BGM Volume"},
						{Key: "outro_fade", Type: "number", Default: 1.5, Label: "Outro Fade (sec)"},
						{Key: "loop_bgm", Type: "boolean", Default: true, Label: "Loop BGM"},
						{Key: "ducking", Type: "boolean", Default: true, Label: "Auto Ducking"},
						{Key: "normalize_bgm", Type: "boolean", Default: true, Label: "Normalize BGM"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "ffmpeg_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":        "/opt/homebrew/opt/ffmpeg-full/bin/ffmpeg",
								"helper":             "Requires FFmpeg full build (with libass & freetype), not the standard minimal build, to support subtitle burn-in and watermarks.",
								"native_file_picker": true,
							}},
						},
						{
							{Key: "primary_audio", Component: "input", Flex: 12, Options: map[string]any{
								"placeholder":                   "/tmp/narration.mp3",
								"native_file_picker":            true,
								"native_file_picker_extensions": []string{"mp3", "wav", "m4a", "aac"},
							}},
							{Key: "bgm_audio", Component: "input", Flex: 12, Options: map[string]any{
								"placeholder":                   "/tmp/bgm.mp3",
								"helper":                        "Optional background music track",
								"native_file_picker":            true,
								"native_file_picker_extensions": []string{"mp3", "wav", "m4a", "aac"},
							}},
						},
						{
							{Key: "output_path", Component: "input", Flex: 14, Options: map[string]any{
								"placeholder":                        "/tmp/14122026-audio.mp3",
								"native_file_picker_directory":       true,
								"native_file_picker_append_filename": "{ddmmyyyy}-audio.mp3",
							}},
							{Key: "outro_fade", Component: "number", Flex: 10, Options: map[string]any{
								"min":    0,
								"max":    10,
								"step":   0.5,
								"helper": "BGM fade-out tail after primary audio finishes",
							}},
						},
						{
							{Key: "primary_volume", Component: "number", Flex: 12, Options: map[string]any{"min": 0.1, "max": 3.0, "step": 0.1}},
							{Key: "bgm_volume", Component: "number", Flex: 12, Options: map[string]any{"min": 0.0, "max": 2.0, "step": 0.05}},
						},
						{
							{Key: "loop_bgm", Component: "switch", Flex: 8, Options: map[string]any{"helper": "Loop BGM if shorter than primary audio"}},
							{Key: "ducking", Component: "switch", Flex: 8, Options: map[string]any{"helper": "Lower BGM automatically while primary audio speaks"}},
							{Key: "normalize_bgm", Component: "switch", Flex: 8, Options: map[string]any{"helper": "Apply loudnorm to BGM track"}},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &FFmpegNode{Action: action}
		},
	})
}

func (n *FFmpegNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	select {
	case <-ctx.Stop:
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	default:
	}

	ffmpegBin, err := resolveFFmpegBin(n.strField("ffmpeg_path", ctx.Variables))
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	action := strings.ToLower(strings.TrimSpace(n.Action.Type))
	switch action {
	case "", "render_video":
		res, err := n.handleRenderVideo(ctx, ffmpegBin)
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, err
		}
		return jsonResult(res), nil
	case "burn_subtitle":
		res, err := n.handleBurnSubtitle(ctx, ffmpegBin)
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, err
		}
		return jsonResult(res), nil
	case "merge_audio":
		res, err := n.handleMergeAudio(ctx, ffmpegBin)
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, err
		}
		return jsonResult(res), nil
	case "mix_audio":
		res, err := n.handleMixAudio(ctx, ffmpegBin)
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, err
		}
		return jsonResult(res), nil
	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown action: %s", n.Action.Type)
	}
}

type renderParams struct {
	VisualSource  string
	MediaFiles    []string
	BgColor       string
	AudioPath     string
	SubtitlePath  string
	OutputPath    string
	Width         int
	Height        int
	Duration      float64
	FPS           int
	Animation     string
	Transition    string
	WatermarkText string
	Encoder       string
}

func (n *FFmpegNode) handleRenderVideo(ctx *node.NodeContext, ffmpegBin string) (map[string]any, error) {
	outputPath := resolveVideoOutputPath(n.strField("output_path", ctx.Variables))
	if outputPath == "" {
		return nil, fmt.Errorf("output_path is required")
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return nil, err
	}

	visualSource := strings.ToLower(defaultStr(n.strField("visual_source", ctx.Variables), "image"))
	mediaRaw := strings.TrimSpace(n.strField("media_paths", ctx.Variables))
	bgColor := defaultStr(n.strField("bg_color", ctx.Variables), "#000000")
	audioPath := strings.TrimSpace(n.strField("audio_path", ctx.Variables))
	subtitlePath := strings.TrimSpace(n.strField("subtitle_path", ctx.Variables))
	watermarkText := strings.TrimSpace(n.strField("watermark_text", ctx.Variables))
	animation := strings.ToLower(defaultStr(n.strField("animation", ctx.Variables), "none"))
	transition := strings.ToLower(defaultStr(n.strField("transition", ctx.Variables), "fade"))
	fps := n.intField("fps", 30)
	if fps <= 0 {
		fps = 30
	}

	width, height := parseResolution(defaultStr(n.strField("resolution", ctx.Variables), "1080x1920"))

	var mediaFiles []string
	if visualSource != "blank" {
		mediaFiles = resolveMediaFiles(mediaRaw, visualSource)
		if len(mediaFiles) == 0 {
			return nil, fmt.Errorf("no %s files found in media_paths", visualSource)
		}
	}

	totalDuration := n.floatField("duration", 0)
	if totalDuration <= 0 && audioPath != "" {
		totalDuration = probeDuration(ctx.Context, ffmpegBin, audioPath)
	}
	if totalDuration <= 0 && visualSource == "video" && len(mediaFiles) > 0 {
		for _, f := range mediaFiles {
			totalDuration += probeDuration(ctx.Context, ffmpegBin, f)
		}
	}
	if totalDuration <= 0 {
		totalDuration = 10.0
	}

	encPref := strings.ToLower(defaultStr(n.strField("encoder", ctx.Variables), "auto"))
	encoder := "libx264"
	if encPref == "auto" && runtime.GOOS == "darwin" {
		encoder = "h264_videotoolbox"
	}

	run := func(enc string) error {
		return executeRender(ctx.Context, ffmpegBin, renderParams{
			VisualSource:  visualSource,
			MediaFiles:    mediaFiles,
			BgColor:       bgColor,
			AudioPath:     audioPath,
			SubtitlePath:  subtitlePath,
			OutputPath:    outputPath,
			Width:         width,
			Height:        height,
			Duration:      totalDuration,
			FPS:           fps,
			Animation:     animation,
			Transition:    transition,
			WatermarkText: watermarkText,
			Encoder:       enc,
		})
	}

	if err := run(encoder); err != nil {
		if encoder == "h264_videotoolbox" {
			encoder = "libx264"
			if err2 := run(encoder); err2 != nil {
				return nil, err2
			}
		} else {
			return nil, err
		}
	}

	return map[string]any{
		"output_path": outputPath,
		"width":       width,
		"height":      height,
		"duration":    totalDuration,
		"encoder":     encoder,
	}, nil
}

func executeRender(ctx context.Context, ffmpegBin string, p renderParams) error {
	args := []string{"-y", "-loglevel", "error"}
	var filterParts []string
	var currentSrc string
	audioIdx := -1

	if p.VisualSource == "blank" || len(p.MediaFiles) == 0 {
		colorHex := "0x" + strings.TrimPrefix(p.BgColor, "#")
		args = append(args, "-f", "lavfi", "-i", fmt.Sprintf("color=c=%s:s=%dx%d:r=%d:d=%.3f", colorHex, p.Width, p.Height, p.FPS, p.Duration))
		if p.AudioPath != "" {
			args = append(args, "-i", p.AudioPath)
			audioIdx = 1
		}
		filterParts = append(filterParts, "[0:v]setsar=1,setpts=PTS-STARTPTS[v0];")
		currentSrc = "[v0]"
	} else {
		n := len(p.MediaFiles)
		clipDur := p.Duration / float64(n)
		useHardCut := p.Transition == "hard_cut" || n == 1
		fadeDur := 0.6
		if !useHardCut {
			if clipDur*0.4 < fadeDur {
				fadeDur = clipDur * 0.4
			}
			if fadeDur < 0.1 {
				useHardCut = true
			}
		}

		for i, f := range p.MediaFiles {
			inDur := clipDur
			if !useHardCut && i < n-1 {
				inDur = clipDur + fadeDur
			}
			if p.VisualSource == "video" {
				args = append(args, "-stream_loop", "-1", "-t", fmt.Sprintf("%.3f", inDur), "-i", f)
			} else {
				args = append(args, "-loop", "1", "-t", fmt.Sprintf("%.3f", inDur), "-i", f)
			}
		}
		if p.AudioPath != "" {
			args = append(args, "-i", p.AudioPath)
			audioIdx = n
		}

		for i := range p.MediaFiles {
			inDur := clipDur
			if !useHardCut && i < n-1 {
				inDur = clipDur + fadeDur
			}
			baseScale := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,fps=%d,setsar=1", p.Width, p.Height, p.Width, p.Height, p.FPS)
			if p.VisualSource == "image" && (p.Animation == "zoom_in" || p.Animation == "zoom_out") {
				frames := int(inDur * float64(p.FPS))
				if frames < 1 {
					frames = 1
				}
				zExpr := fmt.Sprintf("min(1.15,1+0.15*on/%d)", frames)
				if p.Animation == "zoom_out" {
					zExpr = fmt.Sprintf("max(1.0,1.15-0.15*on/%d)", frames)
				}
				baseScale = fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,zoompan=z='%s':x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':d=%d:s=%dx%d:fps=%d,setsar=1",
					p.Width*2, p.Height*2, p.Width*2, p.Height*2, zExpr, frames, p.Width, p.Height, p.FPS)
			}
			filterParts = append(filterParts, fmt.Sprintf("[%d:v]%s,trim=duration=%.3f,setpts=PTS-STARTPTS[v%d];", i, baseScale, inDur, i))
		}

		currentSrc = "[v0]"
		if n > 1 {
			if useHardCut {
				var sb strings.Builder
				for i := range n {
					fmt.Fprintf(&sb, "[v%d]", i)
				}
				filterParts = append(filterParts, fmt.Sprintf("%sconcat=n=%d:v=1:a=0[vcat];", sb.String(), n))
				currentSrc = "[vcat]"
			} else {
				transitions := []string{"fade", "dissolve", "smoothleft", "smoothright"}
				offset := 0.0
				for i := 1; i < n; i++ {
					offset += clipDur
					tr := "fade"
					if p.Transition == "dynamic" {
						tr = transitions[(i-1)%len(transitions)]
					}
					outLabel := fmt.Sprintf("[vx%d]", i)
					filterParts = append(filterParts, fmt.Sprintf("%s[v%d]xfade=transition=%s:duration=%.3f:offset=%.3f%s;", currentSrc, i, tr, fadeDur, offset-fadeDur, outLabel))
					currentSrc = outLabel
				}
			}
		}
	}

	if p.SubtitlePath != "" {
		filterParts = append(filterParts, fmt.Sprintf("%s%s[vsub];", currentSrc, subtitleFilterExpr(p.SubtitlePath)))
		currentSrc = "[vsub]"
	}

	if p.WatermarkText != "" {
		escaped := strings.NewReplacer(":", "\\:", "'", "\\'").Replace(p.WatermarkText)
		filterParts = append(filterParts, fmt.Sprintf("%sdrawtext=text='%s':fontcolor=white@0.65:fontsize=28:x=w-tw-28:y=28[vwm];", currentSrc, escaped))
		currentSrc = "[vwm]"
	}

	filterParts = append(filterParts, fmt.Sprintf("%sformat=yuv420p[vout]", currentSrc))
	args = append(args, "-filter_complex", strings.Join(filterParts, ""), "-map", "[vout]")

	if audioIdx >= 0 {
		args = append(args, "-map", fmt.Sprintf("%d:a", audioIdx), "-c:a", "aac", "-b:a", "192k", "-shortest")
	}

	args = append(args, encoderArgs(p.Encoder)...)
	args = append(args, "-movflags", "+faststart", p.OutputPath)

	return runFFmpeg(ctx, ffmpegBin, args)
}

func (n *FFmpegNode) handleBurnSubtitle(ctx *node.NodeContext, ffmpegBin string) (map[string]any, error) {
	videoPath := strings.TrimSpace(n.strField("video_path", ctx.Variables))
	subtitlePath := strings.TrimSpace(n.strField("subtitle_path", ctx.Variables))
	outputPath := resolveVideoOutputPath(n.strField("output_path", ctx.Variables))
	if videoPath == "" || subtitlePath == "" || outputPath == "" {
		return nil, fmt.Errorf("video_path, subtitle_path, and output_path are required")
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return nil, err
	}

	encPref := strings.ToLower(defaultStr(n.strField("encoder", ctx.Variables), "auto"))
	encoder := "libx264"
	if encPref == "auto" && runtime.GOOS == "darwin" {
		encoder = "h264_videotoolbox"
	}

	run := func(enc string) error {
		args := []string{"-y", "-loglevel", "error", "-i", videoPath, "-vf", subtitleFilterExpr(subtitlePath), "-c:a", "copy"}
		args = append(args, encoderArgs(enc)...)
		args = append(args, "-movflags", "+faststart", outputPath)
		return runFFmpeg(ctx.Context, ffmpegBin, args)
	}

	if err := run(encoder); err != nil {
		if encoder == "h264_videotoolbox" {
			encoder = "libx264"
			if err2 := run(encoder); err2 != nil {
				return nil, err2
			}
		} else {
			return nil, err
		}
	}

	return map[string]any{"output_path": outputPath, "encoder": encoder}, nil
}

func (n *FFmpegNode) handleMergeAudio(ctx *node.NodeContext, ffmpegBin string) (map[string]any, error) {
	videoPath := strings.TrimSpace(n.strField("video_path", ctx.Variables))
	audioPath := strings.TrimSpace(n.strField("audio_path", ctx.Variables))
	outputPath := resolveVideoOutputPath(n.strField("output_path", ctx.Variables))
	shortest := n.boolField("shortest", true)
	if videoPath == "" || audioPath == "" || outputPath == "" {
		return nil, fmt.Errorf("video_path, audio_path, and output_path are required")
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return nil, err
	}

	args := []string{"-y", "-loglevel", "error", "-i", videoPath, "-i", audioPath, "-map", "0:v:0", "-map", "1:a:0", "-c:v", "copy", "-c:a", "aac", "-b:a", "192k"}
	if shortest {
		args = append(args, "-shortest")
	}
	args = append(args, "-movflags", "+faststart", outputPath)
	if err := runFFmpeg(ctx.Context, ffmpegBin, args); err != nil {
		return nil, err
	}
	return map[string]any{"output_path": outputPath}, nil
}

func (n *FFmpegNode) handleMixAudio(ctx *node.NodeContext, ffmpegBin string) (map[string]any, error) {
	primaryAudio := strings.TrimSpace(n.strField("primary_audio", ctx.Variables))
	bgmAudio := strings.TrimSpace(n.strField("bgm_audio", ctx.Variables))
	outputPath := resolveAudioOutputPath(n.strField("output_path", ctx.Variables))
	primaryVol := n.floatField("primary_volume", 1.0)
	bgmVol := n.floatField("bgm_volume", 0.25)
	outroFade := n.floatField("outro_fade", 1.5)
	loopBGM := n.boolField("loop_bgm", true)
	ducking := n.boolField("ducking", true)
	normalizeBGM := n.boolField("normalize_bgm", true)

	if primaryAudio == "" || outputPath == "" {
		return nil, fmt.Errorf("primary_audio and output_path are required")
	}
	if _, err := os.Stat(primaryAudio); err != nil {
		return nil, fmt.Errorf("primary_audio not found: %w", err)
	}
	if primaryVol <= 0 {
		primaryVol = 1.0
	}
	if bgmVol < 0 {
		bgmVol = 0
	}
	if outroFade < 0 {
		outroFade = 0
	}
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return nil, err
	}

	hasBGM := false
	if bgmAudio != "" {
		if _, err := os.Stat(bgmAudio); err != nil {
			return nil, fmt.Errorf("bgm_audio not found: %w", err)
		}
		hasBGM = true
	}

	if !hasBGM {
		af := fmt.Sprintf("volume=%.2f,alimiter=limit=0.98", primaryVol)
		if outroFade > 0 {
			af += fmt.Sprintf(",apad=pad_dur=%.3f", outroFade)
		}
		args := []string{"-y", "-loglevel", "error", "-i", primaryAudio, "-af", af}
		args = append(args, audioCodecArgs(outputPath)...)
		args = append(args, outputPath)
		if err := runFFmpeg(ctx.Context, ffmpegBin, args); err != nil {
			return nil, err
		}
		return map[string]any{
			"output_path": outputPath,
			"duration":    probeDuration(ctx.Context, ffmpegBin, outputPath),
			"has_bgm":     false,
		}, nil
	}

	primaryDur := probeDuration(ctx.Context, ffmpegBin, primaryAudio)
	useOutroFade := primaryDur > 0 && outroFade > 0
	targetDur := primaryDur + outroFade

	args := []string{"-y", "-loglevel", "error", "-i", primaryAudio}
	if loopBGM {
		args = append(args, "-stream_loop", "-1")
	}
	args = append(args, "-i", bgmAudio)

	var filters []string
	filters = append(filters, fmt.Sprintf("[0:a]aformat=sample_rates=44100:channel_layouts=stereo,volume=%.2f[t0]", primaryVol))

	bgmChain := "[1:a]aformat=sample_rates=44100:channel_layouts=stereo"
	if normalizeBGM {
		bgmChain += ",loudnorm=I=-16:TP=-1.5:LRA=11"
	}
	bgmChain += fmt.Sprintf(",volume=%.2f", bgmVol)
	if useOutroFade {
		bgmChain += fmt.Sprintf(",atrim=0:%.3f,asetpts=PTS-STARTPTS,afade=t=out:st=%.3f:d=%.2f", targetDur, primaryDur, outroFade)
	}
	bgmChain += "[t1]"
	filters = append(filters, bgmChain)

	mixDurMode := "first"
	if useOutroFade {
		mixDurMode = "longest"
	}

	if ducking {
		scPad := ""
		if useOutroFade {
			scPad = fmt.Sprintf(",apad=whole_dur=%.3f", targetDur)
		}
		filters = append(filters, fmt.Sprintf("[t0]asplit=2[narr_mix][narr_sc_raw];[narr_sc_raw]asetpts=PTS-STARTPTS%s[narr_sc]", scPad))
		filters = append(filters, "[t1][narr_sc]sidechaincompress=threshold=0.03:ratio=4:attack=80:release=350:makeup=1[bg_ducked]")
		filters = append(filters, fmt.Sprintf("[narr_mix][bg_ducked]amix=inputs=2:duration=%s:dropout_transition=0:normalize=0,alimiter=limit=0.98[aout]", mixDurMode))
	} else {
		filters = append(filters, fmt.Sprintf("[t0][t1]amix=inputs=2:duration=%s:dropout_transition=0:normalize=0,alimiter=limit=0.98[aout]", mixDurMode))
	}

	args = append(args, "-filter_complex", strings.Join(filters, ";"), "-map", "[aout]")
	args = append(args, audioCodecArgs(outputPath)...)
	args = append(args, outputPath)

	if err := runFFmpeg(ctx.Context, ffmpegBin, args); err != nil {
		return nil, err
	}
	return map[string]any{
		"output_path": outputPath,
		"duration":    probeDuration(ctx.Context, ffmpegBin, outputPath),
		"has_bgm":     true,
		"ducking":     ducking,
	}, nil
}

func resolveAudioOutputPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".mp3", ".wav", ".m4a", ".aac", ".ogg":
		return p
	default:
		return filepath.Join(p, fmt.Sprintf("%s-audio.mp3", time.Now().Format("02012006")))
	}
}

func audioCodecArgs(outputPath string) []string {
	switch strings.ToLower(filepath.Ext(outputPath)) {
	case ".mp3":
		return []string{"-c:a", "libmp3lame", "-b:a", "192k"}
	case ".m4a", ".aac":
		return []string{"-c:a", "aac", "-b:a", "192k"}
	default:
		return []string{"-ar", "44100", "-ac", "2"}
	}
}

func resolveVideoOutputPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".mp4", ".mov", ".mkv", ".webm":
		return p
	default:
		return filepath.Join(p, fmt.Sprintf("%s-video.mp4", time.Now().Format("02012006")))
	}
}

func subtitleFilterExpr(subPath string) string {
	escaped := strings.NewReplacer("\\", "\\\\", ":", "\\:", "'", "\\'").Replace(subPath)
	if strings.EqualFold(filepath.Ext(subPath), ".ass") {
		return fmt.Sprintf("ass=filename='%s'", escaped)
	}
	return fmt.Sprintf("subtitles=filename='%s'", escaped)
}

func encoderArgs(encoder string) []string {
	if encoder == "h264_videotoolbox" {
		return []string{"-c:v", "h264_videotoolbox", "-b:v", "6M"}
	}
	return []string{"-c:v", "libx264", "-preset", "medium", "-crf", "20"}
}

func runFFmpeg(ctx context.Context, ffmpegBin string, args []string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, ffmpegBin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("ffmpeg failed: %s", msg)
		}
		return fmt.Errorf("ffmpeg failed: %w", err)
	}
	return nil
}

func parseResolution(res string) (int, int) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(res)), "x")
	if len(parts) == 2 {
		w, err1 := strconv.Atoi(parts[0])
		h, err2 := strconv.Atoi(parts[1])
		if err1 == nil && err2 == nil && w > 0 && h > 0 {
			return w, h
		}
	}
	return 1080, 1920
}

func resolveMediaFiles(raw, visualSource string) []string {
	if raw == "" {
		return nil
	}
	tokens := strings.FieldsFunc(raw, func(r rune) bool { return r == '\n' || r == ',' })
	var out []string
	for _, tok := range tokens {
		p := strings.TrimSpace(tok)
		if p == "" {
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		if info.IsDir() {
			entries, _ := os.ReadDir(p)
			var dirFiles []string
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				ext := strings.ToLower(filepath.Ext(e.Name()))
				if visualSource == "video" && (ext == ".mp4" || ext == ".mov" || ext == ".mkv" || ext == ".webm") {
					dirFiles = append(dirFiles, filepath.Join(p, e.Name()))
				} else if visualSource == "image" && (ext == ".jpg" || ext == ".jpeg" || ext == ".png" || ext == ".webp") {
					dirFiles = append(dirFiles, filepath.Join(p, e.Name()))
				}
			}
			sort.Strings(dirFiles)
			out = append(out, dirFiles...)
		} else {
			out = append(out, p)
		}
	}
	return out
}

var (
	defaultFFmpegOnce sync.Once
	defaultFFmpegVal  string
)

func defaultFFmpegPath() string {
	defaultFFmpegOnce.Do(func() {
		defaultFFmpegVal = detectBestFFmpeg()
	})
	return defaultFFmpegVal
}

func detectBestFFmpeg() string {
	candidates := []string{
		"/opt/homebrew/opt/ffmpeg-full/bin/ffmpeg",
		"/usr/local/opt/ffmpeg-full/bin/ffmpeg",
		"ffmpeg",
	}
	globPatterns := []string{
		"/opt/homebrew/Caskroom/miniforge/base/envs/*/bin/ffmpeg",
		"/opt/homebrew/Caskroom/miniconda/base/envs/*/bin/ffmpeg",
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		globPatterns = append(globPatterns,
			filepath.Join(home, "miniforge3", "envs", "*", "bin", "ffmpeg"),
			filepath.Join(home, "miniconda3", "envs", "*", "bin", "ffmpeg"),
		)
	}
	for _, pat := range globPatterns {
		if matches, err := filepath.Glob(pat); err == nil {
			candidates = append(candidates, matches...)
		}
	}

	seen := make(map[string]struct{})
	fallback := ""
	assOnly := ""
	for _, c := range candidates {
		resolved := ""
		if filepath.IsAbs(c) {
			if info, err := os.Stat(c); err == nil && !info.IsDir() {
				resolved = c
			}
		} else if p, err := exec.LookPath(c); err == nil {
			resolved = p
		}
		if resolved == "" {
			continue
		}
		if _, ok := seen[resolved]; ok {
			continue
		}
		seen[resolved] = struct{}{}
		if fallback == "" {
			fallback = resolved
		}
		hasASS, hasDrawtext := probeFFmpegFilters(resolved)
		if hasASS && hasDrawtext {
			return resolved
		}
		if hasASS && assOnly == "" {
			assOnly = resolved
		}
	}
	if assOnly != "" {
		return assOnly
	}
	if fallback != "" {
		return fallback
	}
	return "ffmpeg"
}

func probeFFmpegFilters(ffmpegBin string) (hasASS, hasDrawtext bool) {
	out, err := exec.Command(ffmpegBin, "-hide_banner", "-filters").Output()
	if err != nil {
		return false, false
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			switch fields[1] {
			case "ass":
				hasASS = true
			case "drawtext":
				hasDrawtext = true
			}
		}
	}
	return hasASS, hasDrawtext
}

func resolveFFmpegBin(configured string) (string, error) {
	p := strings.TrimSpace(configured)
	if p != "" {
		if filepath.IsAbs(p) || strings.Contains(p, string(os.PathSeparator)) {
			if _, err := os.Stat(p); err != nil {
				return "", fmt.Errorf("ffmpeg binary not found at %s: %w", p, err)
			}
			return p, nil
		}
		if found, err := exec.LookPath(p); err == nil {
			return found, nil
		}
		return "", fmt.Errorf("ffmpeg binary %q not found in PATH", p)
	}
	if found, err := exec.LookPath(defaultFFmpegPath()); err == nil {
		return found, nil
	}
	return "", fmt.Errorf("ffmpeg not found in PATH; set FFmpeg Binary Path")
}

func probeDuration(ctx context.Context, ffmpegBin, mediaPath string) float64 {
	ffprobe := ""
	if ffmpegBin != "" && filepath.IsAbs(ffmpegBin) {
		sibling := filepath.Join(filepath.Dir(ffmpegBin), "ffprobe")
		if runtime.GOOS == "windows" {
			sibling += ".exe"
		}
		if _, err := os.Stat(sibling); err == nil {
			ffprobe = sibling
		}
	}
	if ffprobe == "" {
		var err error
		ffprobe, err = exec.LookPath("ffprobe")
		if err != nil {
			return 0
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, ffprobe, "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", mediaPath)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	dur, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || dur <= 0 {
		return 0
	}
	return dur
}

func jsonResult(data any) node.NodeExecutionResult {
	return node.NodeExecutionResult{
		Handle:   "success",
		Response: data,
		Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	}
}

func defaultStr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return strings.TrimSpace(v)
}

func (n *FFmpegNode) strField(key string, vars map[string]any) string {
	raw := node.FieldValue(n.Action, key)
	if raw == nil {
		return ""
	}
	s, ok := raw.(string)
	if !ok {
		s = fmt.Sprintf("%v", raw)
	}
	return node.ParseTemplate(s, vars)
}

func (n *FFmpegNode) floatField(key string, fallback float64) float64 {
	raw := node.FieldValue(n.Action, key)
	if raw == nil {
		return fallback
	}
	switch v := raw.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case string:
		if parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return parsed
		}
	}
	return fallback
}

func (n *FFmpegNode) intField(key string, fallback int) int {
	return int(n.floatField(key, float64(fallback)))
}

func (n *FFmpegNode) boolField(key string, fallback bool) bool {
	raw := node.FieldValue(n.Action, key)
	if raw == nil {
		return fallback
	}
	if b, ok := raw.(bool); ok {
		return b
	}
	return fallback
}
