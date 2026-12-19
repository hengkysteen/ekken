package filewatch

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
)

const (
	defaultDebounceMs     = 500
	defaultPollIntervalMs = 250
	minPollIntervalMs     = 50
)

type FileWatchNode struct {
	Action node.Action
}

type fileState struct {
	Size    int64
	ModTime time.Time
}

type pendingChange struct {
	Event       string
	State       fileState
	LastChanged time.Time
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "file_watch",
				Label:       "Folder Watcher",
				Icon:        "https://api.iconify.design/mdi/folder-eye-outline.svg",
				Tags:        []string{"Trigger", "System"},
				Description: "Trigger workflow when files are created, modified, or removed in a local folder.",
			},
			DefaultAction: "on_change",
			Actions: []node.Action{
				{
					Type:         "on_change",
					Label:        "On File Change",
					Description:  "Watch a folder for created, modified, or removed files with debounce",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "folder_path", Type: "string", Required: true, Label: "Folder Path"},
						{Key: "events", Type: "string", Default: "all", Label: "Events", Options: []map[string]string{
							{"label": "All (Created, Modified, Removed)", "value": "all"},
							{"label": "Created Only", "value": "created"},
							{"label": "Modified Only", "value": "modified"},
							{"label": "Removed Only", "value": "removed"},
							{"label": "Created & Modified", "value": "created,modified"},
						}},
						{Key: "extensions", Type: "string", Default: "", Label: "Extension Filter (optional)"},
						{Key: "recursive", Type: "boolean", Default: false, Label: "Watch Subfolders"},
						{Key: "ignore_hidden", Type: "boolean", Default: true, Label: "Ignore Hidden / Temp Files"},
						{Key: "debounce_ms", Type: "number", Default: defaultDebounceMs, Label: "Debounce (ms)"},
						{Key: "poll_interval_ms", Type: "number", Default: defaultPollIntervalMs, Label: "Poll Interval (ms)"},
						{Key: "count", Type: "number", Default: 0, Label: "Max Triggers (0 = forever)"},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "folder_path", Component: "input", Flex: 24, Options: map[string]any{
								"placeholder":                  "/path/to/inbox_folder",
								"native_file_picker_directory": true,
							}},
						},
						{
							{Key: "events", Component: "select", Flex: 12},
							{Key: "extensions", Component: "input", Flex: 12, Options: map[string]any{
								"placeholder": ".pdf, .xlsx, .jpg",
								"helper":      "Optional comma-separated file extensions",
							}},
						},
						{
							{Key: "debounce_ms", Component: "number", Flex: 8, Options: map[string]any{
								"min":    0,
								"step":   100,
								"helper": "Wait for file size/modtime to stabilize (safe for large copies)",
							}},
							{Key: "poll_interval_ms", Component: "number", Flex: 8, Options: map[string]any{
								"min":  minPollIntervalMs,
								"step": 50,
							}},
							{Key: "count", Component: "number", Flex: 8, Options: map[string]any{
								"min":    0,
								"step":   1,
								"helper": "0 = run continuously until stopped",
							}},
						},
						{
							{Key: "recursive", Component: "switch", Flex: 12},
							{Key: "ignore_hidden", Component: "switch", Flex: 12},
						},
					},
				},
			},
			OutputHandles:   []string{"success"},
			HideInputHandle: true,
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &FileWatchNode{Action: action}
		},
	})
}

func (n *FileWatchNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	count := int(getFloatField(n.Action, "count", 0))
	if count < 0 {
		return node.NodeExecutionResult{}, fmt.Errorf("count cannot be negative")
	}
	if count > 0 && ctx.Iteration >= count {
		return node.NodeExecutionResult{}, node.ErrWorkflowComplete
	}

	folderRaw, _ := node.FieldValue(n.Action, "folder_path").(string)
	folderPath := strings.TrimSpace(node.ParseTemplate(folderRaw, ctx.Variables))
	if folderPath == "" {
		return node.NodeExecutionResult{}, fmt.Errorf("folder_path is required")
	}

	absFolder, err := filepath.Abs(folderPath)
	if err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("invalid folder_path '%s': %w", folderPath, err)
	}
	stat, err := os.Stat(absFolder)
	if err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("folder_path '%s' not accessible: %w", absFolder, err)
	}
	if !stat.IsDir() {
		return node.NodeExecutionResult{}, fmt.Errorf("folder_path '%s' is not a directory", absFolder)
	}

	eventsRaw, _ := node.FieldValue(n.Action, "events").(string)
	allowedEvents := parseEventsFilter(node.ParseTemplate(eventsRaw, ctx.Variables))

	extRaw, _ := node.FieldValue(n.Action, "extensions").(string)
	allowedExts := parseExtensionsFilter(node.ParseTemplate(extRaw, ctx.Variables))

	recursive := getBoolField(n.Action, "recursive", false)
	ignoreHidden := getBoolField(n.Action, "ignore_hidden", true)

	debounceMs := int(getFloatField(n.Action, "debounce_ms", defaultDebounceMs))
	if debounceMs < 0 {
		debounceMs = 0
	}
	debounce := time.Duration(debounceMs) * time.Millisecond

	pollMs := int(getFloatField(n.Action, "poll_interval_ms", defaultPollIntervalMs))
	if pollMs < minPollIntervalMs {
		pollMs = minPollIntervalMs
	}
	pollInterval := time.Duration(pollMs) * time.Millisecond

	metaKey := fmt.Sprintf("file_watch_baseline:%s:%t", absFolder, recursive)
	var baseline map[string]fileState
	if ctx.Metadata != nil {
		if prev, ok := ctx.Metadata[metaKey].(map[string]fileState); ok && prev != nil {
			baseline = prev
		}
	}
	if baseline == nil {
		baseline, err = scanFolder(absFolder, recursive, ignoreHidden, allowedExts)
		if err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("failed to scan folder '%s': %w", absFolder, err)
		}
		if ctx.Metadata != nil {
			ctx.Metadata[metaKey] = baseline
		}
	}

	pending := make(map[string]*pendingChange)
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Stop:
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		case now := <-ticker.C:
			current, scanErr := scanFolder(absFolder, recursive, ignoreHidden, allowedExts)
			if scanErr != nil {
				// Folder might be transiently busy; keep watching until stopped.
				continue
			}

			// 1. Detect created & modified files
			for path, curState := range current {
				baseState, existed := baseline[path]
				if !existed {
					if p, ok := pending[path]; ok {
						if p.Event != "created" || p.State != curState {
							p.Event = "created"
							p.State = curState
							p.LastChanged = now
						}
					} else {
						pending[path] = &pendingChange{
							Event:       "created",
							State:       curState,
							LastChanged: now,
						}
					}
					continue
				}

				if curState != baseState {
					if p, ok := pending[path]; ok {
						if p.Event != "modified" || p.State != curState {
							p.Event = "modified"
							p.State = curState
							p.LastChanged = now
						}
					} else {
						pending[path] = &pendingChange{
							Event:       "modified",
							State:       curState,
							LastChanged: now,
						}
					}
				} else if p, ok := pending[path]; ok && p.Event == "removed" {
					// File reappeared before remove debounce completed.
					delete(pending, path)
				}
			}

			// 2. Detect removed files
			for path, baseState := range baseline {
				if _, exists := current[path]; !exists {
					if p, ok := pending[path]; ok {
						if p.Event != "removed" {
							p.Event = "removed"
							p.State = baseState
							p.LastChanged = now
						}
					} else {
						pending[path] = &pendingChange{
							Event:       "removed",
							State:       baseState,
							LastChanged: now,
						}
					}
				}
			}

			// 3. Clean up ephemeral files created and deleted before debounce
			for path, p := range pending {
				if p.Event == "created" {
					if _, exists := current[path]; !exists {
						delete(pending, path)
					}
				}
			}

			// 4. Emit the first stabilized pending change (deterministic order by path)
			if len(pending) == 0 {
				continue
			}
			paths := make([]string, 0, len(pending))
			for p := range pending {
				paths = append(paths, p)
			}
			sort.Strings(paths)

			for _, path := range paths {
				change := pending[path]
				if now.Sub(change.LastChanged) < debounce {
					continue
				}

				// Commit stabilized change to baseline
				delete(pending, path)
				if change.Event == "removed" {
					delete(baseline, path)
				} else {
					baseline[path] = change.State
				}
				if ctx.Metadata != nil {
					ctx.Metadata[metaKey] = baseline
				}

				if !allowedEvents[change.Event] {
					continue
				}

				if count <= 0 || ctx.Iteration+1 < count {
					ctx.IsLooping = true
				}

				return node.NodeExecutionResult{
					Handle: "success",
					Response: map[string]any{
						"event":       change.Event,
						"file_path":   path,
						"file_name":   filepath.Base(path),
						"dir":         filepath.Dir(path),
						"ext":         strings.ToLower(filepath.Ext(path)),
						"size_bytes":  change.State.Size,
						"mod_time":    change.State.ModTime.UTC().Format(time.RFC3339Nano),
						"detected_at": now.UTC().Format(time.RFC3339Nano),
					},
					Type: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
				}, nil
			}
		}
	}
}

func scanFolder(root string, recursive, ignoreHidden bool, allowedExts map[string]bool) (map[string]fileState, error) {
	result := make(map[string]fileState)

	if !recursive {
		entries, err := os.ReadDir(root)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if ignoreHidden && isHiddenOrTemp(name) {
				continue
			}
			if !matchesExtension(name, allowedExts) {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			fullPath := filepath.Join(root, name)
			result[fullPath] = fileState{
				Size:    info.Size(),
				ModTime: info.ModTime(),
			}
		}
		return result, nil
	}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if path == root {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if ignoreHidden && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if ignoreHidden && isHiddenOrTemp(name) {
			return nil
		}
		if !matchesExtension(name, allowedExts) {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}
		result[path] = fileState{
			Size:    info.Size(),
			ModTime: info.ModTime(),
		}
		return nil
	})
	return result, err
}

func isHiddenOrTemp(name string) bool {
	if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") {
		return true
	}
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".tmp") || strings.HasSuffix(lower, ".part") || strings.HasSuffix(lower, ".crdownload")
}

func parseEventsFilter(raw string) map[string]bool {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || trimmed == "all" {
		return map[string]bool{"created": true, "modified": true, "removed": true}
	}
	res := make(map[string]bool)
	for _, part := range strings.Split(trimmed, ",") {
		p := strings.TrimSpace(part)
		switch p {
		case "created", "modified", "removed":
			res[p] = true
		}
	}
	if len(res) == 0 {
		return map[string]bool{"created": true, "modified": true, "removed": true}
	}
	return res
}

func parseExtensionsFilter(raw string) map[string]bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	res := make(map[string]bool)
	for _, part := range strings.Split(trimmed, ",") {
		ext := strings.ToLower(strings.TrimSpace(part))
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		res[ext] = true
	}
	if len(res) == 0 {
		return nil
	}
	return res
}

func matchesExtension(name string, allowed map[string]bool) bool {
	if len(allowed) == 0 {
		return true
	}
	return allowed[strings.ToLower(filepath.Ext(name))]
}

func isStopped(ctx *node.NodeContext) bool {
	if ctx == nil || ctx.Stop == nil {
		return false
	}
	select {
	case <-ctx.Stop:
		return true
	default:
		return false
	}
}

func getFloatField(action node.Action, key string, fallback float64) float64 {
	switch v := node.FieldValue(action, key).(type) {
	case float64:
		return v
	case float32:
		return float64(v)
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return f
		}
	}
	return fallback
}

func getBoolField(action node.Action, key string, fallback bool) bool {
	if b, ok := node.FieldValue(action, key).(bool); ok {
		return b
	}
	return fallback
}
