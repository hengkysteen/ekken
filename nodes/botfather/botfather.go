package botfather

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"ekken/internal/features/workflow/node"
)

const telegramIcon = "https://www.svgrepo.com/show/325679/telegram.svg"

var jsonResponse = &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"}
var tokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)

type botFatherNode struct {
	action node.Action
	api    botAPI
}

func init() {
	tokenField := node.NodeField{Key: "bot_token", Type: "string", Required: true, Label: "Bot Token"}
	tokenInput := node.AutoLayout{
		Key: "bot_token", Component: "input", Flex: 24,
		Options: map[string]any{"credential_picker": true, "input_type": "password", "placeholder": "Select your BotFather token"},
	}
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type: "botfather", Label: "BotFather", Icon: telegramIcon,
				Tags: []string{"Apps"}, Description: "Send messages with a Telegram bot.",
			},
			DefaultAction: "send_message",
			Actions: []node.Action{{
				Type: "send_message", Label: "Send Message",
				Description: "Send a text message to a Telegram chat.",
				HasResponse: true, ResponseType: jsonResponse,
				Fields: []node.NodeField{
					tokenField,
					{Key: "chat_id", Type: "string", Required: true, Label: "Chat ID"},
					{Key: "message", Type: "string", Required: true, Label: "Message"},
				},
				AutoLayout: [][]node.AutoLayout{
					{tokenInput},
					{{Key: "chat_id", Component: "input", Flex: 24, Options: map[string]any{"placeholder": "{{ incoming.chat_id }} or @channel"}}},
					{{Key: "message", Component: "textarea", Flex: 24}},
				},
			}},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: botFatherExecutor("send_message"),
	})
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type: "botfather_incoming", Label: "BotFather", Icon: telegramIcon,
				Tags: []string{"Trigger", "Apps"}, Description: "Wait for messages sent to a Telegram bot.",
			},
			DefaultAction: "on_message",
			Actions: []node.Action{{
				Type: "on_message", Label: "On Message",
				Description: "Wait for an incoming Telegram message.",
				HasResponse: true, ResponseType: jsonResponse,
				Fields:     []node.NodeField{tokenField},
				AutoLayout: [][]node.AutoLayout{{tokenInput}},
			}},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: botFatherExecutor("on_message"),
	})
}

func botFatherExecutor(defaultAction string) func(node.Action) node.NodeExecutor {
	return func(action node.Action) node.NodeExecutor {
		if action.Type == "" {
			action.Type = defaultAction
		}
		return &botFatherNode{action: action, api: telegramAPI}
	}
}

func (n *botFatherNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	select {
	case <-ctx.Stop:
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	default:
	}
	parent := ctx.Context
	if parent == nil {
		parent = context.Background()
	}
	requestCtx, cancel := context.WithCancel(parent)
	defer cancel()
	if ctx.Stop != nil {
		go func() {
			select {
			case <-ctx.Stop:
				cancel()
			case <-requestCtx.Done():
			}
		}()
	}

	token := strings.TrimSpace(n.field(ctx, "bot_token"))
	if !tokenPattern.MatchString(token) {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("Bot Token must resolve to a valid Telegram bot token")
	}
	var output map[string]any
	var err error
	switch n.action.Type {
	case "send_message":
		output, err = n.sendMessage(requestCtx, ctx, token)
	case "on_message":
		output, err = n.api.waitForMessage(requestCtx, token)
	default:
		err = fmt.Errorf("unknown Telegram action: %s", n.action.Type)
	}
	if err != nil {
		select {
		case <-ctx.Stop:
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		default:
			return node.NodeExecutionResult{Handle: "error"}, err
		}
	}
	return node.NodeExecutionResult{Handle: "success", Response: output, Type: jsonResponse}, nil
}

func (n *botFatherNode) field(ctx *node.NodeContext, key string) string {
	value, _ := node.FieldValue(n.action, key).(string)
	return node.ParseTemplate(value, ctx.Variables)
}

func (n *botFatherNode) sendMessage(ctx context.Context, workflow *node.NodeContext, token string) (map[string]any, error) {
	chat := strings.TrimSpace(n.field(workflow, "chat_id"))
	var chatID any
	if id, err := strconv.ParseInt(chat, 10, 64); err == nil {
		chatID = id
	} else if strings.HasPrefix(chat, "@") && len(chat) > 1 {
		chatID = chat
	} else {
		return nil, fmt.Errorf("Chat ID must resolve to a numeric ID or @username")
	}
	text := n.field(workflow, "message")
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("Message is required")
	}

	var sent message
	if err := n.api.call(ctx, token, "sendMessage", map[string]any{"chat_id": chatID, "text": text}, &sent); err != nil {
		return nil, err
	}
	return sent.output(), nil
}
