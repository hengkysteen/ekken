package whatsapp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
)

const accountHelperText = "Connect your WhatsApp account in Credentials → App Connector, then select it here."

type WhatsAppActionNode struct {
	action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "whatsapp",
				Tags:        []string{"Apps"},
				Label:       "WhatsApp",
				Icon:        "https://www.svgrepo.com/show/510342/whatsapp.svg",
				Description: "Send a message via WhatsApp.",
			},
			DefaultAction: "send_message",
			Actions: []node.Action{
				{
					Type:        "send_message",
					Label:       "Send Message",
					Description: "Send a text message to a WhatsApp number",
					Fields: []node.NodeField{
						{
							Key:      "qr_token",
							Type:     "string",
							Required: true,
							Label:    "QR Token",
						},
						{
							Key:      "to",
							Type:     "string",
							Required: true,
							Label:    "Phone Number / JID",
						},
						{
							Key:      "message",
							Type:     "string",
							Required: true,
							Label:    "Message",
						},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "qr_token", Component: "input", Flex: 24, Options: map[string]any{"credential_picker": true, "helper_text": accountHelperText}},
						},
						{
							{Key: "to", Component: "input", Flex: 24, Options: map[string]any{"helper": "Phone Number required country code"}},
						},
						{
							{Key: "message", Component: "textarea", Flex: 24},
						},
					},
				},
				{
					Type:        "send_group",
					Label:       "Send Group",
					Description: "Send a text message to a WhatsApp group",
					Fields: []node.NodeField{
						{
							Key:      "qr_token",
							Type:     "string",
							Required: true,
							Label:    "QR Token",
						},
						{
							Key:      "group_jid",
							Type:     "string",
							Required: true,
							Label:    "Group",
						},
						{
							Key:      "message",
							Type:     "string",
							Required: true,
							Label:    "Message",
						},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "qr_token", Component: "input", Flex: 24, Options: map[string]any{"credential_picker": true, "helper_text": accountHelperText}},
						},
						{
							{Key: "group_jid", Component: "select", Flex: 24, Options: map[string]any{"helper": "Select a group from the linked WhatsApp account", "placeholder": "Select group", "remote_select": map[string]any{"endpoint": "/api/whatsapp/groups", "method": "GET", "query_param": "session"}, "remote_select_format_options": true, "depend_field": "qr_token", "clearable": true, "filterable": true}},
						},
						{
							{Key: "message", Component: "textarea", Flex: 24},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &WhatsAppActionNode{action: action}
		},
	})
}

func (n *WhatsAppActionNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	qrTokenRaw, _ := node.FieldValue(n.action, "qr_token").(string)
	sessionID := node.ParseTemplate(qrTokenRaw, ctx.Variables)
	if strings.TrimSpace(sessionID) == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("QR Token is required and must resolve to a valid session ID")
	}

	messageRaw, _ := node.FieldValue(n.action, "message").(string)
	message := node.ParseTemplate(messageRaw, ctx.Variables)

	if message == "" {
		return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("message body 'message' is required")
	}

	select {
	case <-ctx.Stop:
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	default:
	}

	sendCtx, cancel := context.WithTimeout(ctx.Context, 30*time.Second)
	defer cancel()

	var err error
	switch n.action.Type {
	case "send_group":
		groupRaw, _ := node.FieldValue(n.action, "group_jid").(string)
		groupJID := node.ParseTemplate(groupRaw, ctx.Variables)
		if groupJID == "" {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("group 'group_jid' is required")
		}
		err = GlobalManager.SendGroupMessage(sendCtx, sessionID, groupJID, message)
	default:
		toRaw, _ := node.FieldValue(n.action, "to").(string)
		to := node.ParseTemplate(toRaw, ctx.Variables)
		if to == "" {
			return node.NodeExecutionResult{Handle: "error"}, fmt.Errorf("recipient number 'to' is required")
		}
		err = GlobalManager.SendMessage(sendCtx, sessionID, to, message)
	}
	if err != nil {
		return node.NodeExecutionResult{Handle: "error"}, err
	}

	return node.NodeExecutionResult{Handle: "success"}, nil
}
