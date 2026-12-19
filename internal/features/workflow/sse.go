package workflow

import (
	"fmt"
	"sync"
	"sync/atomic"
)

type SSEServicer interface {
	Subscribe(id string) (string, <-chan SSEMessage)
	Unsubscribe(id, subID string)
	Send(id string, msg SSEMessage)
	SubscribeGlobal() (string, <-chan SSEMessage)
	UnsubscribeGlobal(subID string)
	SendGlobal(msg SSEMessage)
}

type WorkflowEventStream struct {
	// Hold mu through each send so Finish cannot close a channel in use.
	mu        sync.RWMutex
	workflows map[string]map[string]*subscriber
	global    *GlobalEventStream
}

func NewWorkflowEventStream() *WorkflowEventStream {
	return &WorkflowEventStream{
		workflows: make(map[string]map[string]*subscriber),
		global:    NewGlobalEventStream(),
	}
}

func (s *WorkflowEventStream) Subscribe(id string) (string, <-chan SSEMessage) {
	subID := fmt.Sprintf("sub-%s-%d", id, globalSubCounter.Add(1))
	sub := newSubscriber(2048)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.workflows[id] == nil {
		s.workflows[id] = make(map[string]*subscriber)
	}
	s.workflows[id][subID] = sub

	return subID, sub.ch
}

func (s *WorkflowEventStream) Unsubscribe(id, subID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	subs := s.workflows[id]
	delete(subs, subID)
	if len(subs) == 0 {
		delete(s.workflows, id)
	}
}

func (s *WorkflowEventStream) Send(id string, msg SSEMessage) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, sub := range s.workflows[id] {
		sub.send(msg)
	}
}

// Finish explicitly disconnects all subscribers. A subscription can span multiple runs.
func (s *WorkflowEventStream) Finish(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sub := range s.workflows[id] {
		close(sub.ch)
	}
	delete(s.workflows, id)
}

func (s *WorkflowEventStream) SubscribeGlobal() (string, <-chan SSEMessage) {
	return s.global.Subscribe()
}

func (s *WorkflowEventStream) UnsubscribeGlobal(subID string) {
	s.global.Unsubscribe(subID)
}

func (s *WorkflowEventStream) SendGlobal(msg SSEMessage) {
	s.global.Send(msg)
}

var globalSubCounter atomic.Int64

type GlobalEventStream struct {
	mu   sync.RWMutex
	subs map[string]*subscriber
}

func NewGlobalEventStream() *GlobalEventStream {
	return &GlobalEventStream{
		subs: make(map[string]*subscriber),
	}
}

func (s *GlobalEventStream) Subscribe() (string, <-chan SSEMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()

	subID := fmt.Sprintf("global-%d", globalSubCounter.Add(1))
	sub := newSubscriber(4096)
	s.subs[subID] = sub

	return subID, sub.ch
}

func (s *GlobalEventStream) Unsubscribe(subID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.subs, subID)
}

func (s *GlobalEventStream) Send(msg SSEMessage) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, sub := range s.subs {
		sub.send(msg)
	}
}
