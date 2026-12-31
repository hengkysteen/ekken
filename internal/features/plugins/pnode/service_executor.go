package pnode

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"ekken/internal/features/credential"
	"ekken/internal/features/workflow/node"
)

type nodeRequest struct {
	NodeType       string         `json:"node_type"`
	Action         string         `json:"action"`
	Inputs         map[string]any `json:"inputs"`
	SubscriptionID uint64         `json:"subscription_id,omitempty"`
}

var nextSubscriptionID atomic.Uint64

type serviceExecutor struct {
	service *service
	spec    NodeSpec
	action  node.Action
	timeout time.Duration
}

func (e *serviceExecutor) Execute(nc *node.NodeContext) (node.NodeExecutionResult, error) {
	parent := nc.Context
	if parent == nil {
		parent = context.Background()
	}
	select {
	case <-nc.Stop:
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	default:
	}

	actionIndex := slices.IndexFunc(e.spec.Actions, func(a node.Action) bool {
		return a.Type == e.action.Type
	})
	if actionIndex < 0 {
		return node.NodeExecutionResult{}, fmt.Errorf("unknown action %q for node %q", e.action.Type, e.spec.Type)
	}

	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	if nc.Stop != nil {
		go func() {
			select {
			case <-nc.Stop:
				cancel()
			case <-ctx.Done():
			}
		}()
	}

	callContext := ctx
	method := "node.execute"
	if slices.Contains(e.spec.EventActions, e.action.Type) {
		method = "node.wait"
	} else if e.timeout > 0 {
		var cancelAction context.CancelFunc
		callContext, cancelAction = context.WithTimeout(ctx, e.timeout)
		defer cancelAction()
	}

	request := nodeRequest{
		NodeType: e.spec.Type,
		Action:   e.action.Type,
		Inputs:   make(map[string]any),
	}
	if method == "node.wait" && nc.InternalVariables != nil {
		key := "plugin.subscription." + e.service.spec.ID + "." + e.spec.Type + "." + e.action.Type
		id, ok := nc.InternalVariables[key].(uint64)
		if !ok {
			id = nextSubscriptionID.Add(1)
			nc.InternalVariables[key] = id
			nc.OnCleanup = append(nc.OnCleanup, func() { e.service.releaseSubscription(id) })
		}
		request.SubscriptionID = id
	}
	for _, fields := range [][]node.NodeField{e.spec.GlobalFields, e.spec.Actions[actionIndex].Fields} {
		for _, field := range fields {
			value := node.FieldValue(e.action, field.Key)
			if value == nil {
				value = field.Default
			}
			if field.Key == e.spec.ConnectorField {
				reference, ok := value.(string)
				if !ok || node.ConnectorResolver == nil {
					return node.NodeExecutionResult{}, credential.ErrConnectorCredential
				}
				session, err := node.ConnectorResolver(e.service.spec.ID, reference)
				if err != nil {
					return node.NodeExecutionResult{}, err
				}
				request.Inputs[field.Key] = session
				continue
			}
			if text, ok := value.(string); ok {
				value = node.ParseTemplate(text, nc.Variables)
			}
			request.Inputs[field.Key] = value
		}
	}

	var result node.NodeExecutionResult
	err := e.service.call(callContext, method, request, &result)
	select {
	case <-nc.Stop:
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	default:
	}
	if err != nil {
		return node.NodeExecutionResult{}, err
	}
	if result.Handle == "" {
		result.Handle = "success"
	}
	return result, nil
}
