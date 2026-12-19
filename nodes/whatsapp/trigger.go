package whatsapp

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"ekken/internal/features/workflow/node"
)

type WhatsAppTriggerNode struct {
	action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "whatsapp_incoming",
				Tags:        []string{"Trigger", "Apps"},
				Label:       "WhatsApp Incoming",
				Icon:        "https://cdn.jsdelivr.net/gh/glincker/thesvg@main/public/icons/whatsapp/mono.svg",
				Description: "Trigger workflow when a WhatsApp message is received.",
			},
			DefaultAction: "on_message",
			Actions: []node.Action{
				{
					Type:         "on_message",
					Label:        "On Message",
					Description:  "Triggered on incoming WhatsApp messages",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{
							Key:      "qr_token",
							Type:     "string",
							Required: true,
							Label:    "QR Token",
							Default:  "",
						},
						{
							Key:      "allowed_numbers",
							Type:     "string",
							Required: false,
							Label:    "Allowed Numbers",
							Default:  "",
						},
						{
							Key:      "message_pattern",
							Type:     "string",
							Required: false,
							Label:    "Message Pattern (Regex)",
							Default:  "",
						},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{Key: "qr_token", Component: "input", Flex: 24, Options: map[string]any{"credential_picker": true, "placeholder": "Select WhatsApp QR Token"}},
						},
						{
							{Key: "allowed_numbers", Component: "input", Flex: 24, Options: map[string]any{"placeholder": "e.g. 62812345678,62898765432"}},
						},
						{
							{Key: "message_pattern", Component: "input", Flex: 24, Options: map[string]any{"placeholder": "e.g. ^info.*"}},
						},
					},
				},
			},
			OutputHandles: []string{"success"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &WhatsAppTriggerNode{action: action}
		},
	})
}

func (n *WhatsAppTriggerNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	qrTokenRaw, _ := node.FieldValue(n.action, "qr_token").(string)
	sessionID := node.ParseTemplate(qrTokenRaw, ctx.Variables)
	if strings.TrimSpace(sessionID) == "" {
		return node.NodeExecutionResult{}, fmt.Errorf("QR Token is required and must resolve to a valid session ID")
	}

	allowedNumbersStr, _ := node.FieldValue(n.action, "allowed_numbers").(string)
	messagePattern, _ := node.FieldValue(n.action, "message_pattern").(string)

	var patternRegex *regexp.Regexp
	if strings.TrimSpace(messagePattern) != "" {
		var err error
		patternRegex, err = regexp.Compile(messagePattern)
		if err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("invalid message pattern regex: %w", err)
		}
	}

	var allowedNumbers []string
	if strings.TrimSpace(allowedNumbersStr) != "" {
		parts := strings.Split(allowedNumbersStr, ",")
		for _, part := range parts {
			cleaned := strings.TrimSpace(part)
			cleaned = strings.TrimPrefix(cleaned, "+")
			if cleaned != "" {
				allowedNumbers = append(allowedNumbers, cleaned)
			}
		}
	}

	select {
	case <-ctx.Stop:
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	default:
	}

	parentCtx := ctx.Context
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	acquireCtx, cancelAcquire := context.WithCancel(parentCtx)
	stopWatcherDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Stop:
			cancelAcquire()
		case <-stopWatcherDone:
		}
	}()

	_, releaseConn, err := GlobalManager.Acquire(acquireCtx, sessionID)
	close(stopWatcherDone)
	cancelAcquire()
	if err != nil {
		select {
		case <-ctx.Stop:
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		default:
		}
		if errors.Is(err, context.Canceled) {
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		}
		return node.NodeExecutionResult{}, err
	}
	defer releaseConn()

	msgChan := make(chan *WhatsAppMessage, 1)

	listenerID := fmt.Sprintf("trigger-%s-%d", ctx.WorkflowID, ctx.Iteration)
	cleanup := GlobalManager.RegisterListener(sessionID, listenerID, func(msg *WhatsAppMessage) {
		if len(allowedNumbers) > 0 {
			senderPhone := strings.Split(msg.Sender, "@")[0]
			matched := false
			for _, num := range allowedNumbers {
				if senderPhone == num {
					matched = true
					break
				}
			}
			if !matched {
				return
			}
		}

		if patternRegex != nil {
			if !patternRegex.MatchString(msg.MessageText) {
				return
			}
		}

		select {
		case msgChan <- msg:
		default:
		}
	})
	defer cleanup()

	select {
	case <-ctx.Stop:
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	case msg := <-msgChan:
		return node.NodeExecutionResult{
			Handle:   "success",
			Response: msg,
			Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
		}, nil
	}
}
