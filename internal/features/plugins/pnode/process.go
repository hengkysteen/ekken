package pnode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"

	"ekken/internal/features/credential"
)

const (
	protocolVersion = 1
	maxFrameSize    = 8 << 20
	maxPendingCalls = 16
)

var (
	errProcessStopped = errors.New("plugin service stopped")
	errServiceBusy    = errors.New("plugin service has too many pending requests")
)

// Each frame is a JSON object followed by a newline. Requests carry an ID,
// while a cancellation notification names the ID of an outstanding request.
type request struct {
	ID     uint64 `json:"id,omitempty"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type response struct {
	ID     uint64          `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
}

type cancelRequest struct {
	ID             uint64 `json:"id,omitempty"`
	SubscriptionID uint64 `json:"subscription_id,omitempty"`
}

type process struct {
	cmd               *exec.Cmd
	stdin             io.WriteCloser
	stdout            io.ReadCloser
	queue             chan []byte
	callSlots         chan struct{}
	eventSlots        chan struct{}
	done              chan struct{}
	exited            chan struct{}
	invalidateSession func(string) error

	mu      sync.Mutex
	nextID  uint64
	pending map[uint64]chan response
	err     error
}

func startProcess(cmd *exec.Cmd, invalidateSession func(string) error) (*process, error) {
	childInput, stdin, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer childInput.Close()
	stdout, childOutput, err := os.Pipe()
	if err != nil {
		stdin.Close()
		return nil, err
	}
	defer childOutput.Close()
	cmd.Stdin, cmd.Stdout = childInput, childOutput
	if err := cmd.Start(); err != nil {
		stdin.Close()
		stdout.Close()
		return nil, err
	}

	p := &process{
		cmd:               cmd,
		stdin:             stdin,
		stdout:            stdout,
		queue:             make(chan []byte, 4*maxPendingCalls),
		callSlots:         make(chan struct{}, maxPendingCalls),
		eventSlots:        make(chan struct{}, maxPendingCalls),
		done:              make(chan struct{}),
		exited:            make(chan struct{}),
		pending:           make(map[uint64]chan response),
		invalidateSession: invalidateSession,
	}
	go p.writeRequests()
	go p.readResponses()
	go func() {
		_ = cmd.Wait()
		p.stop(errProcessStopped)
		close(p.exited)
	}()
	return p, nil
}

func (p *process) call(ctx context.Context, method string, params, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	p.mu.Lock()
	if p.err != nil {
		p.mu.Unlock()
		return p.err
	}
	slots := p.callSlots
	if method == "node.wait" {
		slots = p.eventSlots
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	default:
		p.mu.Unlock()
		return errServiceBusy
	}
	p.nextID++
	id := p.nextID
	replies := make(chan response, 1)
	p.pending[id] = replies
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
	}()

	frame, err := marshalFrame(request{ID: id, Method: method, Params: params})
	if err != nil {
		return err
	}
	select {
	case p.queue <- frame:
	case <-ctx.Done():
		return ctx.Err()
	case <-p.done:
		return p.err
	}

	select {
	case reply := <-replies:
		if reply.Error != "" {
			switch reply.Error {
			case "connector_session_invalidated":
				if p.invalidateSession != nil {
					return credential.ErrConnectorSessionInvalidated
				}
			case "connector_connection_timeout":
				return errors.New("connector connection timed out")
			case "connector_connection_failed":
				return errors.New("could not connect to the connector service")
			case "event_queue_full":
				return errors.New("incoming messages exceeded the plugin event queue capacity")
			}
			// A runner can include private inputs in its error text.
			return errors.New("plugin service rejected the request")
		}
		if result != nil && json.Unmarshal(reply.Result, result) != nil {
			return errors.New("invalid plugin service result")
		}
		return nil
	case <-ctx.Done():
		p.cancel(cancelRequest{ID: id})
		return ctx.Err()
	case <-p.done:
		return p.err
	}
}

func marshalFrame(value request) ([]byte, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode plugin service request: %w", err)
	}
	if len(encoded) >= maxFrameSize {
		return nil, errors.New("plugin service request exceeds 8 MiB")
	}
	return append(encoded, '\n'), nil
}

func (p *process) cancel(params cancelRequest) {
	frame, _ := marshalFrame(request{Method: "cancel", Params: params})
	select {
	case p.queue <- frame:
	case <-p.done:
	default:
		// A stalled runner cannot guarantee cancellation of the remote operation.
		p.stop(errServiceBusy)
	}
}

func (p *process) writeRequests() {
	for {
		select {
		case <-p.done:
			return
		case frame := <-p.queue:
			if _, err := p.stdin.Write(frame); err != nil {
				p.stop(errProcessStopped)
				return
			}
		}
	}
}

func (p *process) readResponses() {
	scanner := bufio.NewScanner(p.stdout)
	scanner.Buffer(make([]byte, 4096), maxFrameSize)
	for scanner.Scan() {
		var reply response
		if json.Unmarshal(scanner.Bytes(), &reply) != nil {
			p.stop(errors.New("invalid plugin service response frame"))
			break
		}
		if reply.ID == 0 && reply.Method == "connector.session_invalidated" && p.invalidateSession != nil &&
			len(reply.Result) == 0 && reply.Error == "" {
			var params credential.ServiceConnectorRequest
			if json.Unmarshal(reply.Params, &params) != nil || p.invalidateSession(params.SessionID) != nil {
				p.stop(errors.New("could not remove the ended connector session"))
				break
			}
			continue
		}
		if reply.ID == 0 || reply.Method != "" ||
			(len(reply.Result) == 0) == (reply.Error == "") {
			p.stop(errors.New("invalid plugin service response frame"))
			break
		}
		p.mu.Lock()
		if call := p.pending[reply.ID]; call != nil {
			delete(p.pending, reply.ID)
			call <- reply
		}
		p.mu.Unlock()
	}
	if scanner.Err() != nil {
		p.stop(errors.New("could not read plugin service response frame"))
	}
	p.stop(errProcessStopped)
}

func (p *process) stop(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return
	}
	p.err = err
	close(p.done)
	_ = p.cmd.Process.Kill()
	_ = p.stdin.Close()
	_ = p.stdout.Close()
}
