package pnode

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ekken/internal/features/plugins/kind"
)

const handshakeTimeout = 5 * time.Second

type handshake struct {
	Version             int    `json:"version"`
	DataDir             string `json:"data_dir,omitempty"`
	SessionInvalidation bool   `json:"session_invalidation,omitempty"`
}

type instance struct {
	*process
	ready chan struct{}
	err   error
}

type service struct {
	plugin              kind.Plugin
	spec                PluginSpec
	unregisterConnector func()

	mu      sync.Mutex
	current *instance
	closed  bool
}

func serviceEnvironment() []string {
	// A nil Env would expose the entire host environment to the plugin.
	env := []string{}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "ALL_PROXY",
			"http_proxy", "https_proxy", "no_proxy", "all_proxy":
			env = append(env, entry)
		}
	}
	return env
}

func (s *service) start(ctx context.Context) (*instance, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return nil, errProcessStopped
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.current != nil {
		select {
		case <-s.current.done:
			select {
			case <-s.current.exited:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		default:
			return s.current, nil
		}
	}

	command, err := kind.ResolveCommand(s.plugin.SourcePath, s.spec.Runner.Command)
	if err != nil {
		return nil, err
	}

	dataDir, err := filepath.Abs(s.plugin.DataPath)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}

	cmd := exec.Command(command)
	cmd.Dir = s.plugin.SourcePath
	cmd.Env = serviceEnvironment()
	var invalidateSession func(string) error
	if s.spec.Connector != nil && s.spec.Connector.SessionInvalidation {
		invalidateSession = s.invalidateConnectorSession
	}
	p, err := startProcess(cmd, invalidateSession)
	if err != nil {
		return nil, err
	}
	i := &instance{process: p, ready: make(chan struct{})}
	s.current = i
	go i.handshake(dataDir)
	return i, nil
}

func (s *service) releaseSubscription(id uint64) {
	s.mu.Lock()
	i := s.current
	s.mu.Unlock()
	if i == nil {
		return
	}
	select {
	case <-i.ready:
		if i.err != nil {
			return
		}
	default:
		return
	}
	i.cancel(cancelRequest{SubscriptionID: id})
}

func (i *instance) handshake(dataDir string) {
	defer close(i.ready)
	ctx, cancel := context.WithTimeout(context.Background(), handshakeTimeout)
	defer cancel()

	var negotiated handshake
	err := i.call(ctx, "initialize", handshake{
		Version: protocolVersion, DataDir: dataDir, SessionInvalidation: i.invalidateSession != nil,
	}, &negotiated)
	if err == nil && negotiated.Version != protocolVersion {
		err = errors.New("unsupported plugin service protocol version")
	}
	if err != nil {
		i.err = err
		i.stop(err)
	}
}

func (s *service) call(ctx context.Context, method string, params, result any) error {
	i, err := s.start(ctx)
	if err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-i.ready:
		if i.err != nil {
			return i.err
		}
		return i.call(ctx, method, params, result)
	}
}

func (s *service) close() {
	s.mu.Lock()
	s.closed = true
	i := s.current
	s.mu.Unlock()
	if i != nil {
		i.stop(errProcessStopped)
		<-i.exited
	}
}
