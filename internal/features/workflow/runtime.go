package workflow

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ekken/internal/features/credential"
	"ekken/internal/features/workflow/node"
	"ekken/internal/logger"
)

const (
	maxWorkflowLogs       = 500
	childStopGraceTimeout = 5 * time.Second
)

type RuntimeServicer interface {
	Running() []WorkflowRunStatus
	SubscribeActivity(id string) (<-chan NodeActivity, func())
	Snapshots() []WorkflowRunStatus
	StopRun(id, runID string) error
	RunByID(id string) error
	RunWorkflow(wf Workflow) error
	Stop(id string) error
	Status(id string) WorkflowRunStatus
	Logs(id string) []LogEntry
	DeleteLogs(id string) error
	ResolveLogMedia(wfID, mediaID string) (string, string, error)
}

type RuntimeDatabase interface {
	UpdateStatus(id, status string, iteration int) error
	UpdateLastRun(id string, lastRunAt time.Time) error
	GetStatus(id string) (WorkflowStatusInfo, error)
}

type EventStreamer interface {
	Send(id string, msg SSEMessage)
	SendGlobal(msg SSEMessage)
}

type activeRun struct {
	cancel    context.CancelFunc
	done      chan struct{}
	activity  NodeActivity
	snapshot  WorkflowRunStatus
	variables map[string]any
	err       error
}

var (
	defaultWorkflowMu sync.RWMutex
	defaultRuntime    *RuntimeService
	defaultService    WorkflowServicer
)

func SetDefaultRuntime(r *RuntimeService) {
	defaultWorkflowMu.Lock()
	defer defaultWorkflowMu.Unlock()
	defaultRuntime = r
}

func DefaultRuntime() *RuntimeService {
	defaultWorkflowMu.RLock()
	defer defaultWorkflowMu.RUnlock()
	return defaultRuntime
}

func SetDefaultService(s WorkflowServicer) {
	defaultWorkflowMu.Lock()
	defer defaultWorkflowMu.Unlock()
	defaultService = s
}

func DefaultService() WorkflowServicer {
	defaultWorkflowMu.RLock()
	defer defaultWorkflowMu.RUnlock()
	return defaultService
}

// workflowLogFile is a per-workflow buffered writer that stays open
// for the entire workflow run, avoiding repeated open/close syscalls.
type workflowLogFile struct {
	mu     sync.Mutex
	f      *os.File
	buf    *bufio.Writer
	info   os.FileInfo
	offset int64
	closed bool
}

func (w *workflowLogFile) writeLine(data []byte) logRange {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return logRange{}
	}
	if _, err := w.buf.Write(data); err != nil {
		return logRange{}
	}
	if err := w.buf.WriteByte('\n'); err != nil || w.info == nil {
		return logRange{}
	}
	start := w.offset
	w.offset += int64(len(data)) + 1
	return logRange{file: w, start: start, end: w.offset}
}

func (w *workflowLogFile) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed {
		_ = w.buf.Flush()
	}
}

func (w *workflowLogFile) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	w.closed = true
	_ = w.buf.Flush()
	_ = w.f.Close()
}

type RuntimeService struct {
	workflows    WorkflowServicer
	database     RuntimeDatabase
	sse          EventStreamer
	runner       *Runner
	dataDir      string
	activitySubs map[string]map[chan NodeActivity]struct{}
	reconcileMu  sync.Mutex // excludes new runs while repairing stale database status
	mu           sync.RWMutex
	errLogMu     sync.Mutex                  // guards global error log file only
	logFiles     map[string]*workflowLogFile // per-workflow buffered writers
	seq          int64                       // strictly increasing across runs, protected by mu
	last         map[string]WorkflowRunStatus
	runs         map[string]*activeRun
	logs         map[string][]LogEntry // In-memory cache for live runs
}

func NewRuntimeService(workflows WorkflowServicer, database RuntimeDatabase, sse EventStreamer, dataDir string) *RuntimeService {
	s := &RuntimeService{
		activitySubs: make(map[string]map[chan NodeActivity]struct{}),
		workflows:    workflows,
		database:     database,
		sse:          sse,
		dataDir:      dataDir,
		last:         make(map[string]WorkflowRunStatus),
		runs:         make(map[string]*activeRun),
		logs:         make(map[string][]LogEntry),
		logFiles:     make(map[string]*workflowLogFile),
	}

	// Workflow runner initialization with s as the observer
	s.runner = New(s, node.GlobalRegistry)

	// Ensure log directories exist
	os.MkdirAll(filepath.Join(dataDir, "logs", "workflow"), 0755)
	os.MkdirAll(filepath.Join(dataDir, "logs", "error"), 0755)

	return s
}

// Microseconds fit in a JavaScript safe integer. A burst or a clock adjustment
// cannot move the sequence backwards within a runtime.
func (s *RuntimeService) nextSeqLocked() int64 {
	s.seq = max(s.seq+1, time.Now().UnixMicro())
	return s.seq
}

func (s *RuntimeService) OnStatusUpdate(id, status string, iteration int) {
	// The runner reports progress. Only the runtime knows whether Stop won
	// the race with the final executor and all cleanup has finished.
	if status != "running" {
		return
	}
	s.mu.Lock()
	run := s.runs[id]
	if run == nil || run.snapshot.Status != "running" {
		s.mu.Unlock()
		return
	}
	run.snapshot.Iteration = iteration
	run.snapshot.Seq = s.nextSeqLocked()
	snapshot := run.snapshot
	s.mu.Unlock()
	s.publishStatus(snapshot)
}

func (s *RuntimeService) publishStatus(snapshot WorkflowRunStatus) {
	if err := s.database.UpdateStatus(snapshot.ID, snapshot.Status, snapshot.Iteration); err != nil {
		logger.Error("Failed to update workflow status in database", "id", snapshot.ID, "error", err)
	}

	// Send to single workflow stream
	s.sse.Send(snapshot.ID, SSEMessage{Type: "status_update", Data: map[string]interface{}{
		"run_id": snapshot.RunID, "seq": snapshot.Seq,
		"status":    snapshot.Status,
		"iteration": snapshot.Iteration,
		"id":        snapshot.ID,
		"name":      snapshot.Name,
	}})
	// Broadcast to global stream
	s.sse.SendGlobal(SSEMessage{Type: "status_update", Data: map[string]interface{}{
		"run_id": snapshot.RunID, "seq": snapshot.Seq,
		"id":     snapshot.ID,
		"name":   snapshot.Name,
		"status": snapshot.Status,
	}})
}

func (s *RuntimeService) OnNodeError(err error) {
	if errors.Is(err, credential.ErrConnectorSessionInvalidated) {
		s.sse.SendGlobal(SSEMessage{Type: "connector_session_invalidated", Data: struct{}{}})
	}
}

func (s *RuntimeService) OnLog(id, level, message, raw string) {
	s.OnLogWithMedia(id, level, message, raw, nil)
}

func (s *RuntimeService) OnLogWithMedia(id, level, message, raw string, media *LogMedia) {
	entry := LogEntry{
		Time:    time.Now(),
		Level:   level,
		Message: message,
		Raw:     raw,
		Media:   media,
	}

	// 1. Update In-Memory Cache (for very fast live access)
	s.mu.Lock()
	if run := s.runs[id]; run != nil {
		entry.RunID = run.snapshot.RunID
		entry.Seq = s.nextSeqLocked()
	}
	s.logs[id] = append(s.logs[id], entry)
	if len(s.logs[id]) > maxWorkflowLogs {
		s.logs[id] = s.logs[id][len(s.logs[id])-maxWorkflowLogs:]
	}
	s.mu.Unlock()

	// 2. Persist to File
	location := s.writeLogToFile(id, entry)

	// 3. Broadcast via SSE
	s.sse.Send(id, SSEMessage{Type: "log_entry", Data: entry, logRange: location})
}

func (s *RuntimeService) writeLogToFile(wfID string, entry LogEntry) logRange {
	// 1. Prepare JSON line
	jsonData, err := json.Marshal(entry)
	if err != nil {
		logger.Error("Failed to marshal log entry to JSON", "error", err)
		return logRange{}
	}

	// 2. Write via the per-workflow buffered handle (no open/close per entry)
	s.mu.RLock()
	wlf, ok := s.logFiles[wfID]
	s.mu.RUnlock()
	var location logRange
	if ok {
		location = wlf.writeLine(jsonData)
	}

	// 3. Global error log — open/close is acceptable here: errors are infrequent
	if entry.Level == "error" {
		date := time.Now().Format("2006-01-02")
		errLogPath := filepath.Join(s.dataDir, "logs", "error", date+".txt")
		s.errLogMu.Lock()
		f, ferr := os.OpenFile(errLogPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if ferr == nil {
			timestamp := entry.Time.Format("15:04:05.000")
			_, _ = fmt.Fprintf(f, "[%s] [%s] %s\n", timestamp, wfID, entry.Message)
			_ = f.Close()
		}
		s.errLogMu.Unlock()
	}
	return location
}

func (s *RuntimeService) RunByID(id string) error {
	if s.workflows == nil {
		return fmt.Errorf("workflow service is not initialized")
	}
	wf, _, err := s.workflows.Get(id)
	if err != nil {
		return err
	}
	return s.RunWorkflow(wf)
}

func (s *RuntimeService) RunByIDAndWait(ctx context.Context, id string) (map[string]any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.workflows == nil {
		return nil, fmt.Errorf("workflow service is not initialized")
	}
	wf, _, err := s.workflows.Get(id)
	if err != nil {
		return nil, err
	}
	return s.RunWorkflowAndWait(ctx, wf)
}

func (s *RuntimeService) RunWorkflowAndWait(ctx context.Context, wf Workflow) (map[string]any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	parentWfID := node.ParentWorkflowIDFromContext(ctx)
	run, err := s.startWorkflowWithParent(wf, parentWfID)
	if err != nil {
		return nil, err
	}

	select {
	case <-run.done:
		return cloneVariables(run.variables), run.err
	case <-ctx.Done():
		// The workflow ID may already belong to a newer run.
		run.cancel()
		timer := time.NewTimer(childStopGraceTimeout)
		defer timer.Stop()
		select {
		case <-run.done:
		case <-timer.C:
		}
		return nil, ctx.Err()
	}
}

func (s *RuntimeService) RunWorkflow(wf Workflow) error {
	_, err := s.startWorkflow(wf)
	return err
}

func (s *RuntimeService) registerRun(run *activeRun) error {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	id := run.snapshot.ID
	if _, exists := s.runs[id]; exists {
		return fmt.Errorf("workflow is already running")
	}
	run.snapshot.RunID = generateRandomID(24)
	run.snapshot.Seq = s.nextSeqLocked()
	s.runs[id] = run
	return nil
}

func (s *RuntimeService) startWorkflow(wf Workflow) (*activeRun, error) {
	return s.startWorkflowWithParent(wf, "")
}

func (s *RuntimeService) startWorkflowWithParent(wf Workflow, parentWfID string) (*activeRun, error) {
	if wf.ID == "" {
		return nil, fmt.Errorf("workflow ID is required")
	}
	if !isSafeSingleSegment(wf.ID) {
		return nil, fmt.Errorf("invalid workflow ID")
	}

	// Validate before running
	vResult := s.workflows.ValidateForRun(wf)
	if !vResult.Valid {
		return nil, fmt.Errorf("workflow validation failed: %s", strings.Join(vResult.Errors, "; "))
	}

	ctx, cancel := context.WithCancel(context.Background())
	run := &activeRun{
		cancel:   cancel,
		snapshot: WorkflowRunStatus{ID: wf.ID, Name: wf.Name, Status: "running"},
		done:     make(chan struct{}),
	}
	if err := s.registerRun(run); err != nil {
		cancel()
		return nil, err
	}

	// Open a buffered log file handle that will stay open for the entire run.
	wfLogPath := filepath.Join(s.dataDir, "logs", "workflow", wf.ID+".txt")
	if f, ferr := os.OpenFile(wfLogPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644); ferr == nil {
		wlf := &workflowLogFile{f: f, buf: bufio.NewWriterSize(f, 32*1024)}
		if info, err := f.Stat(); err == nil {
			wlf.info = info
			wlf.offset = info.Size()
		}
		s.mu.Lock()
		s.logFiles[wf.ID] = wlf
		s.mu.Unlock()
	}

	go func() {
		defer close(run.done)
		defer cancel()

		// Log start separator
		s.OnLog(wf.ID, "info", "==========================================", "")
		s.OnLog(wf.ID, "info", ">>> NEW WORKFLOW SESSION STARTED <<<", "")
		s.OnLog(wf.ID, "info", "==========================================", "")

		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}

		vars, err := s.runner.RunWithResult(ctx, wf)

		// Update last_run_at timestamp
		now := time.Now()
		if updateErr := s.database.UpdateLastRun(wf.ID, now); updateErr != nil {
			logger.Error("Error updating last_run_at", "id", wf.ID, "error", updateErr)
		}

		// Keep the handle visible to Logs until buffered writes are flushed.
		s.mu.RLock()
		wlf := s.logFiles[wf.ID]
		s.mu.RUnlock()
		if wlf != nil {
			wlf.close() // flush buffer + close fd outside the lock
		}

		// Propagate executed dependencies to parent workflow (if invoked via Runner)
		// before clearing this child workflow's tracker state.
		if parentWfID != "" && parentWfID != wf.ID {
			node.GlobalTracker.PropagateExecuted(wf.ID, parentWfID)
		}

		// Release dependency tracking data for this workflow to prevent memory accumulation.
		node.GlobalTracker.ClearWorkflow(wf.ID)

		// Commit once under the same lock as Stop. Keep the ID reserved until
		// the final update has been sent to both streams.
		s.mu.Lock()
		delete(s.logFiles, wf.ID)
		if cancelErr := ctx.Err(); cancelErr != nil {
			err = cancelErr
		}
		switch {
		case errors.Is(err, context.Canceled), errors.Is(err, node.ErrNodeStopped):
			run.snapshot.Status = "stopped"
		case err == nil, errors.Is(err, node.ErrWorkflowComplete):
			run.snapshot.Status = "done"
		default:
			run.snapshot.Status = "error"
		}
		run.snapshot.Seq = s.nextSeqLocked()
		run.snapshot.LastRunAt = &now
		run.variables = vars
		run.err = err
		s.mu.Unlock()

		s.publishStatus(run.snapshot)
		s.mu.Lock()
		s.last[wf.ID] = run.snapshot
		delete(s.runs, wf.ID)
		s.mu.Unlock()
	}()

	return run, nil
}

func (s *RuntimeService) currentStatus(id string) (WorkflowRunStatus, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	run := s.runs[id]
	if run == nil {
		return WorkflowRunStatus{}, false
	}
	return run.snapshot, true
}

func (s *RuntimeService) IsRunning(id string) bool {
	snapshot, ok := s.currentStatus(id)
	return ok && snapshot.Status == "running"
}

func (s *RuntimeService) Stop(id string) error {
	return s.StopRun(id, "")
}

func (s *RuntimeService) StopRun(id, runID string) error {
	logger.Info("RuntimeService.Stop called", "id", id)
	s.mu.Lock()
	run := s.runs[id]
	if runID != "" && (run == nil || run.snapshot.RunID != runID) {
		s.mu.Unlock()
		return fmt.Errorf("workflow run has changed")
	}
	if run != nil && run.snapshot.Status == "running" {
		run.cancel()
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	if run == nil {
		_, repaired := s.reconcileStaleStatus(id, true)
		if repaired {
			return nil
		}
	}
	return fmt.Errorf("workflow is not running")
}

// A stale read must never write "stopped" over a workflow that just started.
func (s *RuntimeService) reconcileStaleStatus(id string, notify bool) (WorkflowRunStatus, bool) {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	if snapshot, ok := s.currentStatus(id); ok {
		return snapshot, false
	}
	snapshot := s.storedStatus(id)
	if snapshot.Status != "running" {
		return snapshot, false
	}
	snapshot.Status = "stopped"
	s.mu.Lock()
	snapshot.Seq = s.nextSeqLocked()
	s.mu.Unlock()
	if notify {
		snapshot.Name = id
		s.publishStatus(snapshot)
	} else if err := s.database.UpdateStatus(id, snapshot.Status, snapshot.Iteration); err != nil {
		logger.Error("Failed to reconcile workflow status", "id", id, "error", err)
	}
	return snapshot, true
}

func (s *RuntimeService) Status(id string) WorkflowRunStatus {
	s.mu.RLock()
	last, ok := s.last[id]
	if run := s.runs[id]; run != nil {
		last, ok = run.snapshot, true
	}
	s.mu.RUnlock()
	if ok {
		return last
	}
	snapshot := s.storedStatus(id)
	if snapshot.Status == "running" {
		snapshot, _ = s.reconcileStaleStatus(id, false)
	}
	return snapshot
}

func (s *RuntimeService) storedStatus(id string) WorkflowRunStatus {
	info, err := s.database.GetStatus(id)
	if err != nil {
		return WorkflowRunStatus{ID: id, Status: "idle"}
	}

	if info.Status == "" {
		info.Status = "idle"
	}

	return WorkflowRunStatus{
		ID:        id,
		Status:    info.Status,
		Iteration: info.Iteration,
		LastRunAt: info.LastRunAt,
	}
}

// Snapshots includes completed runs so a reconnect can recover a missed
// terminal event. A run in progress supersedes its previous result.
func (s *RuntimeService) Snapshots() []WorkflowRunStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]WorkflowRunStatus, 0, len(s.last)+len(s.runs))
	for id, status := range s.last {
		if s.runs[id] == nil {
			items = append(items, status)
		}
	}
	for _, run := range s.runs {
		items = append(items, run.snapshot)
	}
	return items
}

func (s *RuntimeService) Running() []WorkflowRunStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()

	items := make([]WorkflowRunStatus, 0, len(s.runs))
	for _, run := range s.runs {
		if run.snapshot.Status == "running" {
			items = append(items, run.snapshot)
		}
	}
	return items
}

func (s *RuntimeService) Logs(id string) []LogEntry {
	if !isSafeSingleSegment(id) {
		return []LogEntry{}
	}
	// Flush buffered writes before reading so the file reflects the latest data.
	s.mu.RLock()
	wlf, hasHandle := s.logFiles[id]
	s.mu.RUnlock()
	if hasHandle {
		wlf.flush()
	}

	// Try to read from file first
	filePath := filepath.Join(s.dataDir, "logs", "workflow", id+".txt")
	file, err := os.Open(filePath)
	if err == nil {
		defer file.Close()

		fileLogs := make([]LogEntry, 0, maxWorkflowLogs)
		reader := bufio.NewReader(file)
		for {
			line, readErr := reader.ReadString('\n')
			if line != "" {
				if entry, ok := parseWorkflowLogLine(strings.TrimRight(line, "\r\n")); ok {
					fileLogs = appendLogWindow(fileLogs, entry, maxWorkflowLogs)
				}
			}

			if readErr == io.EOF {
				break
			}
			if readErr != nil {
				logger.Error("Failed to read workflow log file", "id", id, "error", readErr)
				break
			}
		}
		return fileLogs
	}

	// Fallback to memory if file not found or error
	s.mu.RLock()
	defer s.mu.RUnlock()
	logs := s.logs[id]
	out := make([]LogEntry, len(logs))
	copy(out, logs)
	return out
}

func appendLogWindow(logs []LogEntry, entry LogEntry, limit int) []LogEntry {
	if limit <= 0 {
		return logs
	}
	if len(logs) < limit {
		return append(logs, entry)
	}
	copy(logs, logs[1:])
	logs[len(logs)-1] = entry
	return logs
}

func parseWorkflowLogLine(line string) (LogEntry, bool) {
	if strings.TrimSpace(line) == "" {
		return LogEntry{}, false
	}

	entry := LogEntry{}
	// Try to parse as JSON (new format)
	if err := json.Unmarshal([]byte(line), &entry); err == nil {
		return entry, true
	}

	// Fallback to old text format parsing for backward compatibility
	if len(line) < 25 {
		return LogEntry{}, false
	}

	// Extract timestamp: [2026-04-26 13:09:47.763]
	tStr := line[1:24]
	t, err := time.ParseInLocation("2006-01-02 15:04:05.000", tStr, time.Local)
	if err == nil {
		entry.Time = t
	}

	if len(line) <= 26 {
		return LogEntry{}, false
	}
	remaining := line[26:]

	// Extract level: [INFO]
	if strings.HasPrefix(remaining, "[") {
		lvlEnd := strings.Index(remaining, "]")
		if lvlEnd != -1 {
			entry.Level = strings.ToLower(remaining[1:lvlEnd])
			if len(remaining) > lvlEnd+2 {
				msgPart := remaining[lvlEnd+2:]
				rawIdx := strings.Index(msgPart, " | RAW: ")
				if rawIdx != -1 {
					entry.Message = msgPart[:rawIdx]
					entry.Raw = msgPart[rawIdx+8:]
				} else {
					entry.Message = msgPart
				}
			}
		}
	}
	return entry, true
}

func (s *RuntimeService) DeleteLogs(id string) error {
	if !isSafeSingleSegment(id) {
		return fmt.Errorf("invalid workflow ID")
	}
	// 1. Close open log handle (if any) and clear caches
	s.mu.Lock()
	wlf := s.logFiles[id]
	delete(s.logFiles, id)
	delete(s.logs, id)
	delete(s.last, id)
	s.mu.Unlock()
	if wlf != nil {
		wlf.close()
	}

	// 2. Delete the log file
	filePath := filepath.Join(s.dataDir, "logs", "workflow", id+".txt")
	if _, err := os.Stat(filePath); err == nil {
		if err := os.Remove(filePath); err != nil {
			return fmt.Errorf("failed to delete log file: %w", err)
		}
	}

	// 3. Delete cached log media directory (if any)
	_ = os.RemoveAll(s.workflowMediaDir(id))

	return nil
}
