package telegram

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
)

var jsonResponse = &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"}

type executor struct {
	action node.Action
	run    func(context.Context, *account, node.Action, map[string]any) (any, error)
}

func init() {
	registerNode("telegram", "Apps", "send_message", "Send Message", "Send a text message from a Telegram account.", false, sendMessage)
	registerNode("telegram_incoming", "Trigger", "on_message", "On Message", "Wait for an incoming Telegram message.", true, waitForMessage)
}

func registerNode(kind, tag, action, label, description string, trigger bool, run func(context.Context, *account, node.Action, map[string]any) (any, error)) {
	chatLabel := "Destination"
	placeholder := "Choose a chat or enter @username or a t.me link"
	if trigger {
		chatLabel = "Chat Filter"
		placeholder = "Any chat"
	}
	fields := []node.NodeField{
		{Key: "credential", Type: "string", Required: true, Label: "Telegram Credential"},
		{Key: "chat", Type: "string", Required: !trigger, Label: chatLabel},
	}
	layout := [][]node.AutoLayout{
		{{Key: "credential", Component: "input", Flex: 24, Options: map[string]any{
			"credential_picker": true, "credential_provider": provider,
			"placeholder": "Select a Telegram credential",
			"helper_text": "Connect your Telegram account in Credentials → App Connector, then select it here.",
		}}},
		{{Key: "chat", Component: "select", Flex: 24, Options: map[string]any{
			"placeholder": placeholder, "filterable": true, "allow_create": true, "clearable": true,
			"depend_field": "credential",
			"remote_select": map[string]any{
				"endpoint": "/api/telegram/chats", "query_param": "session", "fetch_on_open": true,
			},
		}}},
	}
	handles := []string{"success"}
	if !trigger {
		fields = append(fields, node.NodeField{Key: "message", Type: "string", Required: true, Label: "Message"})
		layout = append(layout, []node.AutoLayout{{Key: "message", Component: "textarea", Flex: 24}})
		handles = append(handles, "error")
	}
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta:          node.Meta{Type: kind, Tags: []string{tag}, Label: "Telegram", Icon: icon, Description: description},
			DefaultAction: action,
			Actions: []node.Action{{
				Type: action, Label: label, Description: description, HasResponse: true, ResponseType: jsonResponse,
				Fields: fields, AutoLayout: layout,
			}},
			OutputHandles: handles,
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &executor{action: action, run: run}
		},
	})
}

func (n *executor) Execute(nc *node.NodeContext) (node.NodeExecutionResult, error) {
	select {
	case <-nc.Stop:
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	default:
	}
	parent := nc.Context
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	go func() {
		select {
		case <-nc.Stop:
			cancel()
		case <-ctx.Done():
		}
	}()

	sessionID := strings.TrimSpace(field(n.action, "credential", nc.Variables))
	if !sessionIDPattern.MatchString(sessionID) {
		return node.NodeExecutionResult{}, errors.New("Select a Telegram credential")
	}
	if module.manager == nil {
		return node.NodeExecutionResult{}, errConfig
	}
	connectCtx, finishConnect := context.WithTimeout(ctx, 30*time.Second)
	a, err := module.manager.account(connectCtx, sessionID)
	finishConnect()
	var value any
	if err == nil {
		value, err = n.run(ctx, a, n.action, nc.Variables)
	}
	select {
	case <-nc.Stop:
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	default:
	}
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}
	return node.NodeExecutionResult{Handle: "success", Response: value, Type: jsonResponse}, nil
}

func field(action node.Action, key string, variables map[string]any) string {
	raw, _ := node.FieldValue(action, key).(string)
	return node.ParseTemplate(raw, variables)
}

func sendMessage(ctx context.Context, account *account, action node.Action, variables map[string]any) (any, error) {
	destination := strings.TrimSpace(field(action, "chat", variables))
	message := field(action, "message", variables)
	if destination == "" || strings.TrimSpace(message) == "" {
		return nil, errors.New("Telegram destination and message are required")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	chatID, messageID, err := account.send(ctx, destination, message)
	if err != nil {
		return nil, err
	}
	return map[string]any{"chat_id": chatID, "message_id": messageID}, nil
}

func waitForMessage(ctx context.Context, account *account, action node.Action, variables map[string]any) (any, error) {
	var filterID int64
	destination := normalizeDestination(field(action, "chat", variables))
	if destination != "" {
		id, err := strconv.ParseInt(destination, 10, 64)
		if err == nil && id != 0 {
			filterID = id
		} else {
			resolveCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			peer, err := account.resolve(resolveCtx, destination)
			cancel()
			if err != nil {
				return nil, telegramError(err)
			}
			filterID = int64(peer.TDLibPeerID())
		}
	}
	events, unsubscribe := account.subscribe(filterID)
	defer unsubscribe()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-account.done:
		return nil, account.err
	case event := <-events:
		return event, nil
	}
}
