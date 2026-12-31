package plugins

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"ekken/internal/features/plugins/hub"
	"ekken/internal/features/plugins/kind"
)

const (
	defaultPluginRegistryURL = "https://raw.githubusercontent.com/hengkysteen/ekken-plugins/refs/heads/main/hub/catalog.json"
	maxPluginDownload        = 128 << 20
	maxPluginFile            = 256 << 20
	maxPluginExtract         = 512 << 20
	maxPluginEntries         = 4096
)

func NewPluginService(appVersion, pluginDir string) (*PluginService, error) {
	manager := NewManager(appVersion, pluginDir, 60*time.Second)
	if err := manager.Load(); err != nil {
		return nil, err
	}
	return &PluginService{
		manager:     manager,
		registryURL: defaultPluginRegistryURL,
		httpClient: &http.Client{
			Timeout: 5 * time.Minute,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if req.URL.Scheme != "https" {
					return fmt.Errorf("plugin redirect must use HTTPS")
				}
				if len(via) >= 10 {
					return fmt.Errorf("too many plugin redirects")
				}
				return nil
			},
		},
		installTasks: make(map[string]*installTaskState),
	}, nil
}

func (s *PluginService) List() []PluginList {
	return s.manager.List()
}

func (s *PluginService) Reload() error {
	return s.manager.Load()
}

func (s *PluginService) Close() error {
	return s.manager.Close()
}

func (s *PluginService) Manage(id string, action string) error {
	return s.manager.Manage(id, action)
}

func (s *PluginService) Registry(ctx context.Context) (hub.RegistryResponse, error) {
	registry, err := hub.NewClient(s.registryURL, s.httpClient).Fetch(ctx)
	if err != nil {
		return hub.RegistryResponse{}, err
	}
	visible := registry.Plugins[:0]
	for _, plugin := range registry.Plugins {
		if _, ok := selectArtifact(plugin.Artifacts); !ok {
			continue
		}
		err := checkCatalogSupport(plugin)
		plugin.IsCompatible = err == nil
		if err != nil {
			plugin.IncompatibilityReason = err.Error()
		}
		visible = append(visible, plugin)
	}
	registry.Plugins = visible
	s.mergeLocalPluginStatus(&registry)
	return registry, nil
}

func (s *PluginService) Install(ctx context.Context, id string) (result InstallTask, err error) {
	if err := validateRegistryID(id); err != nil {
		return InstallTask{}, err
	}

	s.installMu.Lock()
	if running, ok := s.installTasks[id]; ok && isInstallRunning(running.task.Status) {
		task := running.task
		s.installMu.Unlock()
		return task, nil
	}
	installCtx, cancel := context.WithCancel(context.Background())
	task := InstallTask{PluginID: id, Status: InstallQueued}
	state := &installTaskState{task: task, cancel: cancel}
	s.installTasks[id] = state
	s.installMu.Unlock()

	defer func() {
		if err != nil {
			s.updateInstallTask(id, state, InstallTask{Status: InstallFailed, Error: err.Error()})
			cancel()
		}
	}()

	fetchCtx, cancelFetch := context.WithCancel(ctx)
	stopFetchOnCancel := context.AfterFunc(installCtx, cancelFetch)
	defer cancelFetch()
	defer stopFetchOnCancel()
	registry, err := hub.NewClient(s.registryURL, s.httpClient).Fetch(fetchCtx)
	if err != nil {
		return InstallTask{}, err
	}

	plugin, ok := findRegistryPlugin(registry.Plugins, id)
	if !ok {
		return InstallTask{}, fmt.Errorf("registry plugin not found: %s", id)
	}
	if s.isInstalled(id) {
		return InstallTask{}, fmt.Errorf("plugin already installed: %s", id)
	}

	artifact, err := compatibleArtifact(plugin)
	if err != nil {
		return InstallTask{}, err
	}
	if err := fetchCtx.Err(); err != nil {
		return InstallTask{}, err
	}
	if err := installCtx.Err(); err != nil {
		return InstallTask{}, err
	}

	go s.runInstall(installCtx, id, state, plugin, artifact)
	return task, nil
}

func (s *PluginService) InstallStatus(id string) (InstallTask, bool) {
	s.installMu.RLock()
	defer s.installMu.RUnlock()
	task, ok := s.installTasks[id]
	if !ok {
		return InstallTask{}, false
	}
	return task.task, true
}

func (s *PluginService) StopInstall(id string) (InstallTask, error) {
	s.installMu.Lock()
	defer s.installMu.Unlock()
	state, ok := s.installTasks[id]
	if !ok {
		return InstallTask{}, fmt.Errorf("install task not found: %s", id)
	}
	if isInstallRunning(state.task.Status) && !state.committed {
		state.cancel()
		state.task.Status = InstallCanceled
		state.task.Error = "install canceled"
	}
	return state.task, nil
}

func (s *PluginService) Uninstall(id string) error {
	return s.manager.Uninstall(id)
}

func (s *PluginService) mergeLocalPluginStatus(registry *hub.RegistryResponse) {
	local := s.manager.List()
	for i := range registry.Plugins {
		for _, summary := range local {
			if summary.ID == registry.Plugins[i].ID || filepath.Base(summary.SourcePath) == registry.Plugins[i].ID {
				registry.Plugins[i].IsInstalled = summary.IsInstalled
				registry.Plugins[i].IsEnabled = summary.IsEnabled
				registry.Plugins[i].Status = summary.Status
				break
			}
		}
	}
}

func (s *PluginService) isInstalled(id string) bool {
	for _, summary := range s.manager.List() {
		if summary.ID == id || filepath.Base(summary.SourcePath) == id {
			return true
		}
	}
	return false
}

func (s *PluginService) runInstall(ctx context.Context, id string, state *installTaskState, plugin hub.RegistryPluginSummary, artifact hub.RegistryArtifact) {
	defer state.cancel()
	if err := s.installPlugin(ctx, id, state, plugin, artifact); err != nil {
		status := InstallFailed
		if ctx.Err() != nil {
			status = InstallCanceled
		}
		s.updateInstallTask(id, state, InstallTask{PluginID: id, Status: status, Error: err.Error()})
		return
	}
	s.updateInstallTask(id, state, InstallTask{PluginID: id, Status: InstallCompleted, Progress: 1})
}

func (s *PluginService) installPlugin(ctx context.Context, id string, state *installTaskState, plugin hub.RegistryPluginSummary, artifact hub.RegistryArtifact) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	tempRoot, err := os.MkdirTemp(s.manager.pluginDir, ".install-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempRoot)

	archivePath := filepath.Join(tempRoot, "artifact.zip")
	s.updateInstallTask(id, state, InstallTask{PluginID: id, Status: InstallDownloading})
	if err := s.downloadArchive(ctx, id, state, artifact.DownloadURL, archivePath); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	s.updateInstallTask(id, state, InstallTask{PluginID: id, Status: InstallVerifying})
	if err := verifyChecksum(archivePath, artifact.Checksum); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	extractDir := filepath.Join(tempRoot, "payload", "extract")
	s.updateInstallTask(id, state, InstallTask{PluginID: id, Status: InstallExtracting})
	if err := extractZip(archivePath, extractDir); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	manifestPath := filepath.Join(extractDir, "plugin.json")
	rawManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return fmt.Errorf("missing plugin.json: %w", err)
	}

	var manifest Manifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		return fmt.Errorf("invalid plugin.json: %w", err)
	}
	if manifest.Source == "" {
		manifest.Source = SourceHub
	}
	if err := validateManifest(manifest); err != nil {
		return err
	}
	if plugin.Kind != "" && manifest.Kind != plugin.Kind {
		return fmt.Errorf("artifact kind %q does not match registry kind %q", manifest.Kind, plugin.Kind)
	}

	handler := kind.GetHandler(manifest.Kind, kind.Config{
		ExecTimeout: s.manager.execTimeout,
	})
	if handler == nil {
		return fmt.Errorf("unsupported plugin kind: %s", manifest.Kind)
	}

	runtimePlugin := &runtimePlugin{
		manifest:     manifest,
		sourcePath:   extractDir,
		manifestPath: manifestPath,
	}
	if err := handler.Validate(runtimePlugin.kindPlugin(id)); err != nil {
		return err
	}

	finalDir := filepath.Join(s.manager.pluginDir, manifest.Kind+"s", id)
	s.updateInstallTask(id, state, InstallTask{PluginID: id, Status: InstallInstalling})
	if err := os.MkdirAll(filepath.Dir(finalDir), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(finalDir); err == nil {
		return fmt.Errorf("final plugin directory already exists: %s", finalDir)
	} else if !os.IsNotExist(err) {
		return err
	}
	s.installMu.Lock()
	err = ctx.Err()
	if err == nil {
		err = os.Rename(extractDir, finalDir)
		state.committed = err == nil
	}
	s.installMu.Unlock()
	if err != nil {
		return err
	}
	return s.manager.Load()
}

func (s *PluginService) downloadArchive(ctx context.Context, id string, state *installTaskState, downloadURL, archivePath string) error {
	if downloadURL == "" {
		return fmt.Errorf("artifact.download_url is required")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return err
	}
	if req.URL.Scheme != "https" || req.URL.Host == "" {
		return fmt.Errorf("plugin download URL must use HTTPS")
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download returned status %d", resp.StatusCode)
	}

	if resp.ContentLength > maxPluginDownload {
		return fmt.Errorf("plugin download exceeds %d bytes", maxPluginDownload)
	}
	out, err := os.Create(archivePath)
	if err != nil {
		return err
	}
	defer out.Close()

	progress := &installProgressWriter{
		id:    id,
		state: state,
		total: resp.ContentLength,
		svc:   s,
	}
	written, err := io.Copy(out, io.TeeReader(io.LimitReader(resp.Body, maxPluginDownload+1), progress))
	if err != nil {
		return err
	}
	if written > maxPluginDownload {
		return fmt.Errorf("plugin download exceeds %d bytes", maxPluginDownload)
	}
	return out.Close()
}

type installProgressWriter struct {
	id       string
	state    *installTaskState
	total    int64
	received int64
	svc      *PluginService
}

func (w *installProgressWriter) Write(p []byte) (int, error) {
	n := len(p)
	w.received += int64(n)
	progress := 0.0
	if w.total > 0 {
		progress = float64(w.received) / float64(w.total)
	}
	w.svc.updateInstallTask(w.id, w.state, InstallTask{
		PluginID:      w.id,
		Status:        InstallDownloading,
		Progress:      progress,
		BytesReceived: w.received,
		BytesTotal:    w.total,
	})
	return n, nil
}

func (s *PluginService) updateInstallTask(id string, state *installTaskState, task InstallTask) {
	s.installMu.Lock()
	defer s.installMu.Unlock()
	if s.installTasks[id] != state || !isInstallRunning(state.task.Status) {
		return
	}
	task.PluginID = id
	state.task = task
}

func findRegistryPlugin(plugins []hub.RegistryPluginSummary, id string) (hub.RegistryPluginSummary, bool) {
	for _, plugin := range plugins {
		if plugin.ID == id {
			return plugin, true
		}
	}
	return hub.RegistryPluginSummary{}, false
}

func selectArtifact(artifacts []hub.RegistryArtifact) (hub.RegistryArtifact, bool) {
	for _, artifact := range artifacts {
		if artifact.OS == runtime.GOOS && artifact.Arch == runtime.GOARCH {
			return artifact, true
		}
	}
	for _, artifact := range artifacts {
		if (artifact.OS == "any" || artifact.OS == runtime.GOOS) && (artifact.Arch == "any" || artifact.Arch == runtime.GOARCH) {
			return artifact, true
		}
	}
	return hub.RegistryArtifact{}, false
}

func isInstallRunning(status InstallStatus) bool {
	switch status {
	case InstallQueued, InstallDownloading, InstallVerifying, InstallExtracting, InstallInstalling:
		return true
	default:
		return false
	}
}

func checkCatalogSupport(plugin hub.RegistryPluginSummary) error {
	if plugin.Kind != "" {
		handler := kind.GetHandler(plugin.Kind, kind.Config{})
		if handler == nil {
			return fmt.Errorf("unsupported plugin kind: %s", plugin.Kind)
		}
		if checker, ok := handler.(kind.CatalogChecker); ok {
			return checker.CheckCatalog(plugin.KindMeta)
		}
	}
	return nil
}

func compatibleArtifact(plugin hub.RegistryPluginSummary) (hub.RegistryArtifact, error) {
	if err := checkCatalogSupport(plugin); err != nil {
		return hub.RegistryArtifact{}, err
	}
	artifact, ok := selectArtifact(plugin.Artifacts)
	if !ok {
		return hub.RegistryArtifact{}, fmt.Errorf("plugin %s has no artifact for %s/%s", plugin.ID, runtime.GOOS, runtime.GOARCH)
	}
	return artifact, nil
}

func validateRegistryID(id string) error {
	if id == "" {
		return fmt.Errorf("plugin id is required")
	}
	if id != filepath.Base(id) || strings.Contains(id, "..") {
		return fmt.Errorf("invalid plugin id: %s", id)
	}
	return nil
}

func verifyChecksum(path string, checksum string) error {
	algorithm, expected, ok := strings.Cut(checksum, ":")
	if !ok || algorithm == "" || expected == "" {
		return fmt.Errorf("checksum must use format sha256:<hex>")
	}
	if algorithm != "sha256" {
		return fmt.Errorf("unsupported checksum algorithm: %s", algorithm)
	}

	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return err
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actual, expected) {
		return fmt.Errorf("checksum mismatch")
	}
	return nil
}

func extractZip(archivePath, destDir string) error {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer reader.Close()

	cleanDest, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cleanDest, 0o755); err != nil {
		return err
	}

	if len(reader.File) > maxPluginEntries {
		return fmt.Errorf("plugin archive has too many entries")
	}
	remaining := int64(maxPluginExtract)
	for _, file := range reader.File {
		target := filepath.Join(cleanDest, file.Name)
		cleanTarget, err := filepath.Abs(target)
		if err != nil {
			return err
		}
		if cleanTarget != cleanDest && !strings.HasPrefix(cleanTarget, cleanDest+string(os.PathSeparator)) {
			return fmt.Errorf("zip path traversal: %s", file.Name)
		}

		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(cleanTarget, 0o755); err != nil {
				return err
			}
			continue
		}

		if !file.Mode().IsRegular() {
			return fmt.Errorf("unsupported archive entry type: %s", file.Name)
		}
		limit := min(int64(maxPluginFile), remaining)
		if file.UncompressedSize64 > uint64(limit) {
			return fmt.Errorf("plugin archive exceeds extraction limit at %s", file.Name)
		}

		if err := os.MkdirAll(filepath.Dir(cleanTarget), 0o755); err != nil {
			return err
		}

		src, err := file.Open()
		if err != nil {
			return err
		}
		dst, err := os.OpenFile(cleanTarget, os.O_CREATE|os.O_WRONLY|os.O_EXCL, file.Mode().Perm())
		if err != nil {
			src.Close()
			return err
		}
		written, copyErr := io.Copy(dst, io.LimitReader(src, limit+1))
		closeErr := dst.Close()
		src.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if written > limit {
			return fmt.Errorf("plugin archive exceeds extraction limit at %s", file.Name)
		}
		remaining -= written
	}
	return nil
}
