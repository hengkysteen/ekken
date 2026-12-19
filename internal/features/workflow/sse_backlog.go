package workflow

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"sync"

	"ekken/internal/logger"
)

type subscriber struct {
	ch      chan SSEMessage
	mu      sync.Mutex
	pending *backlog
}

func newSubscriber(capacity int) *subscriber {
	return &subscriber{ch: make(chan SSEMessage, capacity)}
}

func (s *subscriber) send(msg SSEMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending != nil {
		s.pending.add(msg)
		return
	}
	// Mark the last available slot. Until the reader reaches it, all later
	// events go into the same backlog, even if the channel starts draining.
	if len(s.ch) == cap(s.ch)-1 {
		s.pending = &backlog{}
		msg.backlog = s
	}
	s.ch <- msg
}

type backlog struct {
	logs     []SSEMessage
	statuses map[string]SSEMessage
}

func (b *backlog) add(msg SSEMessage) {
	if msg.Type == "status_update" {
		if b.statuses == nil {
			b.statuses = make(map[string]SSEMessage)
		}
		data, _ := msg.Data.(map[string]any)
		id, _ := data["id"].(string)
		b.statuses[id] = msg
		return
	}
	if msg.logRange.file != nil {
		// Consecutive JSONL entries cost one range, regardless of payload size.
		if n := len(b.logs); n > 0 && b.logs[n-1].logRange.extend(msg.logRange) {
			return
		}
		msg.Data = nil
	}
	// Bound the fallback for unavailable files and discontinuities (e.g. delete).
	if len(b.logs) == maxWorkflowLogs {
		b.logs[0] = SSEMessage{}
		b.logs = b.logs[1:]
	}
	b.logs = append(b.logs, msg)
}

// Deliver writes a queued event and any overflow that followed it. Only the
// subscriber's HTTP handler reads files or waits on the network.
func (msg SSEMessage) Deliver(send func(SSEMessage) bool) bool {
	if !send(msg) {
		return false
	}
	s := msg.backlog
	if s == nil {
		return true
	}
	s.mu.Lock()
	batch := s.pending
	s.pending = nil
	s.mu.Unlock()

	for _, item := range batch.logs {
		if item.logRange.file != nil {
			if !item.logRange.replay(send) {
				return false
			}
		} else if !send(item) {
			return false
		}
	}
	for _, status := range batch.statuses {
		if !send(status) {
			return false
		}
	}
	return true
}

type logRange struct {
	file       *workflowLogFile
	start, end int64
}

func (r *logRange) extend(next logRange) bool {
	if r.file == nil || r.end != next.start || !os.SameFile(r.file.info, next.file.info) {
		return false
	}
	r.file = next.file
	r.end = next.end
	return true
}

func (r logRange) replay(send func(SSEMessage) bool) bool {
	r.file.flush()
	f, err := os.Open(r.file.f.Name())
	if err != nil {
		logger.Error("Cannot open workflow log for SSE replay", "error", err)
		return true
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, r.file.info) {
		// A log deleted and recreated while the client was behind is a new history.
		return true
	}
	reader := bufio.NewReader(io.NewSectionReader(f, r.start, r.end-r.start))
	for {
		line, err := reader.ReadBytes('\n')
		if err == io.EOF {
			return true
		}
		if err != nil {
			logger.Error("Cannot read workflow log for SSE replay", "error", err)
			return true
		}
		var entry LogEntry
		if err := json.Unmarshal(line, &entry); err != nil {
			logger.Error("Invalid workflow log during SSE replay", "error", err)
			continue
		}
		if !send(SSEMessage{Type: "log_entry", Data: entry}) {
			return false
		}
	}
}
