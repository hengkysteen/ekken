package workflow

// NodeActivity is transient editor state. An empty node ID clears the card.
type NodeActivity struct {
	ID     string `json:"id"`
	RunID  string `json:"run_id"`
	Seq    int64  `json:"seq"`
	NodeID string `json:"active_node_id"`
}

// Register and seed under one lock so a node transition cannot be lost
// between taking the snapshot and listening for updates.
func (s *RuntimeService) SubscribeActivity(id string) (<-chan NodeActivity, func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan NodeActivity, 1)
	if s.activitySubs[id] == nil {
		s.activitySubs[id] = make(map[chan NodeActivity]struct{})
	}
	s.activitySubs[id][ch] = struct{}{}
	if run := s.runs[id]; run != nil && run.activity.NodeID != "" {
		ch <- run.activity
	}
	return ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.activitySubs[id], ch)
		if len(s.activitySubs[id]) == 0 {
			delete(s.activitySubs, id)
		}
	}
}

func (s *RuntimeService) OnNodeActivity(id, nodeID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.runs[id]
	if run == nil || run.snapshot.Status != "running" {
		return
	}
	run.activity = NodeActivity{ID: id, RunID: run.snapshot.RunID, Seq: s.nextSeqLocked(), NodeID: nodeID}
	for ch := range s.activitySubs[id] {
		// Only writers hold mu. Replace a pending frame without ever
		// waiting on HTTP or taking a slot from the log/status queues.
		select {
		case <-ch:
		default:
		}
		ch <- run.activity
	}
}
