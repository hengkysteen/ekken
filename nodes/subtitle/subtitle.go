package subtitle

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"ekken/internal/features/workflow/node"
)

type SubtitleNode struct {
	Action node.Action
}

type WordTiming struct {
	Word  string  `json:"word"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

type ASSOptions struct {
	FontName       string
	FontSize       int
	MarginV        int
	WordsPerLine   int
	PrimaryColor   string
	HighlightColor string
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "subtitle",
				Tags:        []string{"System", "Media"},
				Label:       "Subtitle",
				Icon:        "https://www.svgrepo.com/show/498979/player-subtitle.svg",
				Description: "Convert word timings JSON into ASS or SRT subtitle files.",
			},
			DefaultAction: "generate_ass",
			Actions: []node.Action{
				{
					Type:         "generate_ass",
					Label:        "Generate ASS",
					Description:  "Convert word timings to .ass",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "timings_path", Type: "string", Required: true, Label: "Word Timings Path"},
						{Key: "output_dir", Type: "string", Required: true, Label: "Output Folder"},
						{Key: "file_name", Type: "string", Required: true, Default: "subtitle.ass", Label: "File Name"},
						{Key: "words_per_line", Type: "number", Default: 3, Label: "Words Per Line"},
						{Key: "font_name", Type: "string", Default: "Arial", Label: "Font Name"},
						{Key: "font_size", Type: "number", Default: 18, Label: "Font Size"},
						{Key: "margin_v", Type: "number", Default: 60, Label: "Bottom Margin"},
						{Key: "primary_color", Type: "string", Default: "#FFFFFF", Label: "Primary Color"},
						{Key: "highlight_color", Type: "string", Default: "#FFD700", Label: "Highlight Color"},
						{Key: "uppercase", Type: "boolean", Default: false, Label: "Uppercase"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "timings_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                   "/tmp/audio.words.json",
								"helper":                        "JSON array of {word, start, end} timestamps",
								"native_file_picker":            true,
								"native_file_picker_extensions": []string{"json"},
							}},
						},
						{
							{Key: "output_dir", Component: "input", Flex: 14, Options: map[string]any{
								"placeholder":                  "/tmp",
								"native_file_picker_directory": true,
							}},
							{Key: "file_name", Component: "input", Flex: 10, Options: map[string]any{"placeholder": "subtitle.ass"}},
						},
						{
							{Key: "font_name", Component: "input", Flex: 12, Options: map[string]any{"placeholder": "Arial"}},
							{Key: "font_size", Component: "number", Flex: 12, Options: map[string]any{"min": 8, "max": 96}},
						},
						{
							{Key: "words_per_line", Component: "number", Flex: 12, Options: map[string]any{"min": 1, "max": 12}},
							{Key: "margin_v", Component: "number", Flex: 12, Options: map[string]any{"min": 0, "max": 400}},
						},
						{
							{Key: "primary_color", Component: "colorPicker", Flex: 8},
							{Key: "highlight_color", Component: "colorPicker", Flex: 8},
							{Key: "uppercase", Component: "switch", Flex: 8},
						},
					},
				},
				{
					Type:         "generate_srt",
					Label:        "Generate SRT",
					Description:  "Convert word timings to .srt",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "timings_path", Type: "string", Required: true, Label: "Word Timings Path"},
						{Key: "output_dir", Type: "string", Required: true, Label: "Output Folder"},
						{Key: "file_name", Type: "string", Required: true, Default: "subtitle.srt", Label: "File Name"},
						{Key: "words_per_line", Type: "number", Default: 6, Label: "Words Per Cue"},
						{Key: "uppercase", Type: "boolean", Default: false, Label: "Uppercase"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "timings_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                   "/tmp/audio.words.json",
								"helper":                        "JSON array of {word, start, end} timestamps",
								"native_file_picker":            true,
								"native_file_picker_extensions": []string{"json"},
							}},
						},
						{
							{Key: "output_dir", Component: "input", Flex: 14, Options: map[string]any{
								"placeholder":                  "/tmp",
								"native_file_picker_directory": true,
							}},
							{Key: "file_name", Component: "input", Flex: 10, Options: map[string]any{"placeholder": "subtitle.srt"}},
						},
						{
							{Key: "words_per_line", Component: "number", Flex: 12, Options: map[string]any{"min": 1, "max": 20}},
							{Key: "uppercase", Component: "switch", Flex: 12},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &SubtitleNode{Action: action}
		},
	})
}

func (n *SubtitleNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	select {
	case <-ctx.Stop:
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	default:
	}

	timingsPath := strings.TrimSpace(n.strField("timings_path", ctx.Variables))
	outputDir := strings.TrimSpace(n.strField("output_dir", ctx.Variables))
	fileName := strings.TrimSpace(n.strField("file_name", ctx.Variables))
	outputPath := strings.TrimSpace(n.strField("output_path", ctx.Variables))
	uppercase := n.boolField("uppercase")

	action := strings.ToLower(strings.TrimSpace(n.Action.Type))
	defaultFileName := "subtitle.ass"
	if action == "generate_srt" {
		defaultFileName = "subtitle.srt"
	}

	if outputDir != "" {
		if fileName == "" {
			fileName = defaultFileName
		}
		outputPath = filepath.Join(outputDir, fileName)
	}

	if timingsPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("timings_path is required")
	}
	if outputPath == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("output_dir is required")
	}

	words, err := loadWordTimings(timingsPath, uppercase)
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	switch action {
	case "", "generate_ass":
		opts := ASSOptions{
			FontName:       defaultStr(n.strField("font_name", ctx.Variables), "Arial"),
			FontSize:       n.intField("font_size", 18),
			MarginV:        n.intField("margin_v", 60),
			WordsPerLine:   n.intField("words_per_line", 3),
			PrimaryColor:   normalizeASSColor(n.strField("primary_color", ctx.Variables), "&HFFFFFF"),
			HighlightColor: normalizeASSColor(n.strField("highlight_color", ctx.Variables), "&H00D7FF"),
		}
		cues, err := writeASSFile(outputPath, words, opts)
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, err
		}
		return jsonResult(map[string]any{
			"output_path": outputPath,
			"format":      "ass",
			"word_count":  len(words),
			"cue_count":   cues,
		}), nil
	case "generate_srt":
		wordsPerLine := n.intField("words_per_line", 6)
		cues, err := writeSRTFile(outputPath, words, wordsPerLine)
		if err != nil {
			return node.NodeExecutionResult{Handle: "error"}, err
		}
		return jsonResult(map[string]any{
			"output_path": outputPath,
			"format":      "srt",
			"word_count":  len(words),
			"cue_count":   cues,
		}), nil
	default:
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("unknown action: %s", n.Action.Type)
	}
}

func loadWordTimings(path string, uppercase bool) ([]WordTiming, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read word timings file: %w", err)
	}
	var parsed []WordTiming
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parse word timings JSON: %w", err)
	}
	out := make([]WordTiming, 0, len(parsed))
	for _, w := range parsed {
		w.Word = strings.TrimSpace(w.Word)
		if w.Word == "" {
			continue
		}
		if uppercase {
			w.Word = strings.ToUpper(w.Word)
		}
		out = append(out, w)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("word timings file contains no words")
	}
	return out, nil
}

func writeASSFile(outputPath string, words []WordTiming, opts ASSOptions) (int, error) {
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return 0, err
	}
	if opts.WordsPerLine <= 0 {
		opts.WordsPerLine = 3
	}

	var b strings.Builder
	b.WriteString("[Script Info]\nScriptType: v4.00+\nPlayResX: 384\nPlayResY: 288\nScaledBorderAndShadow: yes\n\n")
	b.WriteString("[V4+ Styles]\n")
	b.WriteString("Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	fmt.Fprintf(&b, "Style: Default,%s,%d,&H00%s,&H00%s,&H00000000,&H80000000,-1,0,0,0,100,100,0,0,1,2,1,2,10,10,%d,1\n\n",
		opts.FontName, opts.FontSize, strings.TrimPrefix(opts.PrimaryColor, "&H"), strings.TrimPrefix(opts.HighlightColor, "&H"), opts.MarginV)
	b.WriteString("[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")

	cues := 0
	for i := 0; i < len(words); i += opts.WordsPerLine {
		end := i + opts.WordsPerLine
		if end > len(words) {
			end = len(words)
		}
		group := words[i:end]
		for activeIdx, activeWord := range group {
			st := formatASSTime(activeWord.Start)
			en := formatASSTime(activeWord.End)
			var parts []string
			for j, w := range group {
				escaped := escapeASS(w.Word)
				if j == activeIdx {
					parts = append(parts, fmt.Sprintf("{\\c%s&}%s{\\c%s&}", opts.HighlightColor, escaped, opts.PrimaryColor))
				} else {
					parts = append(parts, escaped)
				}
			}
			fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Default,,0,0,0,,%s\n", st, en, strings.Join(parts, " "))
			cues++
		}
	}
	return cues, os.WriteFile(outputPath, []byte(b.String()), 0o644)
}

func writeSRTFile(outputPath string, words []WordTiming, wordsPerLine int) (int, error) {
	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return 0, err
	}
	if wordsPerLine <= 0 {
		wordsPerLine = 6
	}

	var b strings.Builder
	cues := 0
	for i := 0; i < len(words); i += wordsPerLine {
		end := i + wordsPerLine
		if end > len(words) {
			end = len(words)
		}
		group := words[i:end]
		cues++
		parts := make([]string, len(group))
		for j, w := range group {
			parts[j] = w.Word
		}
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n",
			cues,
			formatSRTTime(group[0].Start),
			formatSRTTime(group[len(group)-1].End),
			strings.Join(parts, " "),
		)
	}
	return cues, os.WriteFile(outputPath, []byte(b.String()), 0o644)
}

func normalizeASSColor(hexColor, fallback string) string {
	s := strings.TrimSpace(hexColor)
	if s == "" {
		return fallback
	}
	if strings.HasPrefix(strings.ToUpper(s), "&H") {
		return strings.ToUpper(s)
	}
	s = strings.TrimPrefix(s, "#")
	if len(s) == 6 {
		return "&H" + strings.ToUpper(s[4:6]+s[2:4]+s[0:2])
	}
	return fallback
}

func escapeASS(s string) string {
	return strings.NewReplacer("{", "\\{", "}", "\\}", "\n", "\\N").Replace(s)
}

func formatASSTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	cs := int(sec*100 + 0.5)
	h := cs / 360000
	cs %= 360000
	m := cs / 6000
	cs %= 6000
	s := cs / 100
	c := cs % 100
	return fmt.Sprintf("%d:%02d:%02d.%02d", h, m, s, c)
}

func formatSRTTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	ms := int(sec*1000 + 0.5)
	h := ms / 3600000
	ms %= 3600000
	m := ms / 60000
	ms %= 60000
	s := ms / 1000
	rem := ms % 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", h, m, s, rem)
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

func (n *SubtitleNode) strField(key string, vars map[string]any) string {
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

func (n *SubtitleNode) floatField(key string, fallback float64) float64 {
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

func (n *SubtitleNode) intField(key string, fallback int) int {
	return int(n.floatField(key, float64(fallback)))
}

func (n *SubtitleNode) boolField(key string) bool {
	if b, ok := node.FieldValue(n.Action, key).(bool); ok {
		return b
	}
	return false
}
