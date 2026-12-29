package pnode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"ekken/internal/features/plugins/kind"
	"ekken/internal/features/workflow/node"
)

const maxPluginOutput = 8 << 20

var errPluginOutputLimit = errors.New("plugin output exceeds 8 MiB")

type pluginOutput struct {
	buffer   bytes.Buffer
	exceeded bool
}

func (o *pluginOutput) Write(p []byte) (int, error) {
	remaining := maxPluginOutput - o.buffer.Len()
	if len(p) > remaining {
		o.exceeded = true
		n, _ := o.buffer.Write(p[:remaining])
		return n, errPluginOutputLimit
	}
	return o.buffer.Write(p)
}

// NewExecutor creates a new node plugin executor.
func NewExecutor(command string, execTimeout time.Duration) *Executor {
	return &Executor{
		command:     command,
		execTimeout: execTimeout,
	}
}

// SetSourcePath sets the plugin source directory.
func (e *Executor) SetSourcePath(path string) {
	e.sourcePath = path
}

// Execute runs the plugin with the given configuration.
func (e *Executor) Execute(manifest interface{}, config map[string]interface{}, data map[string]interface{}) (kind.ExecuteResult, error) {
	return e.ExecuteWithContext(context.Background(), manifest, config, data)
}

// ExecuteWithContext runs the plugin and lets the workflow cancellation stop the process.
func (e *Executor) ExecuteWithContext(ctx context.Context, manifest interface{}, config map[string]interface{}, data map[string]interface{}) (kind.ExecuteResult, error) {
	var nodeType string
	switch m := manifest.(type) {
	case string:
		nodeType = m
	case interface{ GetNodeType() string }:
		nodeType = m.GetNodeType()
	default:
		nodeType = "unknown"
	}

	command, err := e.resolveCommand()
	if err != nil {
		return kind.ExecuteResult{}, err
	}

	if ctx == nil {
		ctx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(ctx, e.execTimeout)
	defer cancel()

	cmd := exec.CommandContext(callCtx, command)
	cmd.Dir = e.sourcePath
	cmd.WaitDelay = time.Second

	// Convert generic context to node-specific ExecuteContext
	execCtx := ExecuteContext{}
	if workflowID, ok := data["workflow_id"].(string); ok {
		execCtx.WorkflowID = workflowID
	}
	if iteration, ok := data["iteration"].(int); ok {
		execCtx.Iteration = iteration
	}
	if variables, ok := data["variables"].(map[string]interface{}); ok {
		execCtx.Variables = variables
	}

	req := ExecuteRequest{
		Kind:    "node",
		TypeID:  nodeType,
		Config:  cloneMap(config),
		Context: execCtx,
	}

	payload, err := json.Marshal(req)
	if err != nil {
		return kind.ExecuteResult{}, fmt.Errorf("marshal plugin request: %w", err)
	}

	cmd.Stdin = bytes.NewReader(payload)
	var stdout, stderr pluginOutput
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()
	if stdout.exceeded || stderr.exceeded {
		return kind.ExecuteResult{}, errPluginOutputLimit
	}
	if err != nil {
		if callCtx.Err() == context.Canceled {
			return kind.ExecuteResult{}, context.Canceled
		}
		if callCtx.Err() == context.DeadlineExceeded {
			return kind.ExecuteResult{}, fmt.Errorf("plugin timed out")
		}
		msg := strings.TrimSpace(stderr.buffer.String())
		if msg == "" {
			msg = err.Error()
		}
		return kind.ExecuteResult{}, fmt.Errorf("plugin failed: %s", msg)
	}

	var resp ExecuteResponse
	if err := json.Unmarshal(stdout.buffer.Bytes(), &resp); err != nil {
		return kind.ExecuteResult{}, fmt.Errorf("plugin returned invalid JSON: %v", err)
	}

	if resp.Error != "" {
		return kind.ExecuteResult{}, errors.New(resp.Error)
	}

	handle := resp.Handle
	if handle == "" {
		handle = "success"
	}

	return kind.ExecuteResult{
		Handle:   handle,
		Response: resp.Response,
		Metadata: resp.Metadata,
	}, nil
}

func (e *Executor) resolveCommand() (string, error) {
	command := e.command
	if command == "" {
		return "", fmt.Errorf("plugin has empty backend command")
	}
	if e.sourcePath == "" {
		return "", fmt.Errorf("plugin source directory is required")
	}
	root, err := filepath.Abs(e.sourcePath)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(command) {
		if !filepath.IsLocal(command) {
			return "", fmt.Errorf("plugin command must be inside its directory")
		}
		command = filepath.Join(root, command)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	command, err = filepath.EvalSymlinks(command)
	if err != nil {
		return "", err
	}
	relative, err := filepath.Rel(root, command)
	if err != nil || !filepath.IsLocal(relative) || relative == "." {
		return "", fmt.Errorf("plugin command must be inside its directory")
	}
	info, err := os.Stat(command)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("plugin command must be a regular file")
	}
	return command, nil
}

func cloneMap(in map[string]interface{}) map[string]interface{} {
	if in == nil {
		return map[string]interface{}{}
	}
	out := make(map[string]interface{}, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// PluginProcessExecutor adapts the Executor to node.NodeExecutor interface.
type PluginProcessExecutor struct {
	executor *Executor
	nodeType string
	config   map[string]interface{}
}

// Execute implements node.NodeExecutor.
func (p *PluginProcessExecutor) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	result, err := p.executor.ExecuteWithContext(ctx.Context, p.nodeType, p.config, map[string]interface{}{
		"workflow_id": ctx.WorkflowID,
		"iteration":   ctx.Iteration,
		"variables":   ctx.Variables,
	})

	if err != nil {
		return node.NodeExecutionResult{}, err
	}

	// Extract Type from metadata if present
	var responseType *node.NodeResponseType
	if result.Metadata != nil {
		if typeVal, ok := result.Metadata["type"]; ok {
			if typeData, err := json.Marshal(typeVal); err == nil {
				var nt node.NodeResponseType
				if json.Unmarshal(typeData, &nt) == nil {
					responseType = &nt
				}
			}
		}
	}

	return node.NodeExecutionResult{
		Handle:   result.Handle,
		Response: result.Response,
		Type:     responseType,
	}, nil
}
