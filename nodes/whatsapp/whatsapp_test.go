package whatsapp

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"ekken/internal/features/workflow/node"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestWhatsAppManagerInit(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "ekken-whatsapp-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	manager := &WhatsAppManager{
		clients:    make(map[string]*whatsmeow.Client),
		containers: make(map[string]*sqlstore.Container),
		status:     make(map[string]string),
		qrCodes:    make(map[string]string),
		listeners:  make(map[string]listenerInfo),
		qrCancels:  make(map[string]context.CancelFunc),
	}

	err = manager.Init(tempDir)
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	status, qr := manager.GetStatus("test_sess")
	if status != "" {
		t.Errorf("expected empty status, got '%s'", status)
	}
	if qr != "" {
		t.Errorf("expected empty QR, got '%s'", qr)
	}
}

func TestWhatsAppTriggerSpecHasResponse(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("whatsapp_incoming")
	if !ok {
		t.Fatal("whatsapp_incoming spec is not registered")
	}
	if spec.DefaultAction != "on_message" {
		t.Fatalf("DefaultAction = %q, want on_message", spec.DefaultAction)
	}
	if len(spec.Actions) != 1 {
		t.Fatalf("len(Actions) = %d, want 1", len(spec.Actions))
	}
	action := spec.Actions[0]
	if !action.HasResponse {
		t.Fatal("whatsapp_incoming on_message must have response")
	}
	if action.ResponseType == nil || action.ResponseType.Mime != "application/json" || action.ResponseType.Charset != "utf-8" {
		t.Fatalf("ResponseType = %#v, want application/json; charset=utf-8", action.ResponseType)
	}
}

func TestWhatsAppActionSpecIncludesSendGroup(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("whatsapp")
	if !ok {
		t.Fatal("whatsapp spec is not registered")
	}

	var sendGroup *node.Action
	for i := range spec.Actions {
		if spec.Actions[i].Type == "send_group" {
			sendGroup = &spec.Actions[i]
			break
		}
	}
	if sendGroup == nil {
		t.Fatal("whatsapp spec must include send_group action")
	}

	fieldKeys := map[string]bool{}
	for _, field := range sendGroup.Fields {
		fieldKeys[field.Key] = true
	}
	for _, key := range []string{"qr_token", "group_jid", "message"} {
		if !fieldKeys[key] {
			t.Fatalf("send_group missing field %q", key)
		}
	}

	if len(sendGroup.AutoLayout) < 2 || len(sendGroup.AutoLayout[1]) != 1 {
		t.Fatalf("send_group AutoLayout does not include group select row: %#v", sendGroup.AutoLayout)
	}
	groupLayout := sendGroup.AutoLayout[1][0]
	if groupLayout.Key != "group_jid" || groupLayout.Component != "select" {
		t.Fatalf("group layout = %#v, want group_jid select", groupLayout)
	}
	options, ok := groupLayout.Options.(map[string]any)
	if !ok {
		t.Fatalf("group layout options = %#v, want map", groupLayout.Options)
	}
	remoteSelect, ok := options["remote_select"].(map[string]any)
	if !ok {
		t.Fatalf("group select remote_select = %#v, want map", options["remote_select"])
	}
	if remoteSelect["endpoint"] != "/api/whatsapp/groups" || remoteSelect["query_param"] != "session" {
		t.Fatalf("group select remote_select = %#v", remoteSelect)
	}
	if options["depend_field"] != "qr_token" {
		t.Fatalf("group select depend_field = %#v, want qr_token", options["depend_field"])
	}
}

func TestWhatsAppTriggerNode_Execute(t *testing.T) {
	GlobalManager.status["test_sess"] = "Connected"
	GlobalManager.listeners = make(map[string]listenerInfo)

	tests := []struct {
		name           string
		allowedNumbers string
		messagePattern string
		senderNum      string
		messageText    string
		expectTrigger  bool
		timeout        time.Duration
	}{
		{
			name:           "matching allowed number and pattern",
			allowedNumbers: "62812345678,62898765432",
			messagePattern: "^info.*",
			senderNum:      "62812345678",
			messageText:    "info check",
			expectTrigger:  true,
			timeout:        1 * time.Second,
		},
		{
			name:           "non-matching sender number",
			allowedNumbers: "62812345678,62898765432",
			messagePattern: "^info.*",
			senderNum:      "62811111111",
			messageText:    "info check",
			expectTrigger:  false,
			timeout:        100 * time.Millisecond,
		},
		{
			name:           "non-matching message pattern",
			allowedNumbers: "62812345678,62898765432",
			messagePattern: "^info.*",
			senderNum:      "62812345678",
			messageText:    "hello check",
			expectTrigger:  false,
			timeout:        100 * time.Millisecond,
		},
		{
			name:           "no filters matches anything",
			allowedNumbers: "",
			messagePattern: "",
			senderNum:      "62811111111",
			messageText:    "any message",
			expectTrigger:  true,
			timeout:        1 * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := &WhatsAppTriggerNode{
				action: node.ActionFromMap(map[string]any{
					"qr_token":        "{{ cred.wa_test }}",
					"allowed_numbers": tt.allowedNumbers,
					"message_pattern": tt.messagePattern,
				}),
			}

			stopChan := make(chan struct{})
			ctx := &node.NodeContext{
				WorkflowID: "test-wf",
				Iteration:  1,
				Stop:       stopChan,
				Context:    context.Background(),
				Variables: map[string]any{
					"cred.wa_test": "test_sess",
				},
			}

			resultChan := make(chan struct {
				res node.NodeExecutionResult
				err error
			}, 1)

			go func() {
				res, err := n.Execute(ctx)
				resultChan <- struct {
					res node.NodeExecutionResult
					err error
				}{res, err}
			}()

			time.Sleep(20 * time.Millisecond)

			senderJID := types.NewJID(tt.senderNum, types.DefaultUserServer)
			evt := &events.Message{
				Info: types.MessageInfo{
					MessageSource: types.MessageSource{
						Sender: senderJID,
						Chat:   senderJID,
					},
					Timestamp: time.Now(),
				},
				Message: &waE2E.Message{
					Conversation: proto.String(tt.messageText),
				},
			}
			GlobalManager.handleWhatsAppEvent("test_sess", evt)

			select {
			case outcome := <-resultChan:
				if tt.expectTrigger {
					if outcome.err != nil {
						t.Errorf("unexpected error: %v", outcome.err)
					}
					if outcome.res.Handle != "success" {
						t.Errorf("expected handle 'success', got '%s'", outcome.res.Handle)
					}
					respMsg, ok := outcome.res.Response.(*WhatsAppMessage)
					if !ok {
						t.Errorf("expected response to be *WhatsAppMessage")
					} else {
						if respMsg.MessageText != tt.messageText {
							t.Errorf("expected text '%s', got '%s'", tt.messageText, respMsg.MessageText)
						}
					}
				} else {
					t.Errorf("expected trigger to time out/not execute, but it returned result: %v", outcome)
				}
			case <-time.After(tt.timeout):
				if tt.expectTrigger {
					t.Errorf("expected trigger but timed out")
				}
				close(stopChan)
			}
		})
	}
}

func TestWhatsAppActionNode_Execute(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "ekken-whatsapp-action-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	err = GlobalManager.Init(tempDir)
	if err != nil {
		t.Fatalf("failed to init GlobalManager: %v", err)
	}

	defer func() {
		GlobalManager.mu.Lock()
		for _, client := range GlobalManager.clients {
			client.Disconnect()
		}
		GlobalManager.clients = make(map[string]*whatsmeow.Client)
		GlobalManager.containers = make(map[string]*sqlstore.Container)
		GlobalManager.status = make(map[string]string)
		GlobalManager.qrCodes = make(map[string]string)
		GlobalManager.mu.Unlock()
	}()

	// 1. Test missing qr_token
	nMissingToken := &WhatsAppActionNode{
		action: node.ActionFromMap(map[string]any{
			"qr_token": "",
			"to":       "62812345678",
			"message":  "hello",
		}),
	}
	ctx := &node.NodeContext{
		Stop:      make(chan struct{}),
		Context:   context.Background(),
		Variables: make(map[string]any),
	}
	_, err = nMissingToken.Execute(ctx)
	if err == nil {
		t.Error("expected error for missing qr_token, got none")
	}

	// 2. Test missing 'to' or 'message'
	nMissingFields := &WhatsAppActionNode{
		action: node.ActionFromMap(map[string]any{
			"qr_token": "{{ cred.wa_test }}",
			"to":       "",
			"message":  "",
		}),
	}
	ctx.Variables["cred.wa_test"] = "test_sess"
	res, err := nMissingFields.Execute(ctx)
	if err == nil {
		t.Error("expected error for missing recipient 'to', got none")
	}
	if res.Handle != "error" {
		t.Errorf("expected handle 'error', got '%s'", res.Handle)
	}

	// 3. Test disconnected state error propagation
	GlobalManager.status["test_sess"] = "Disconnected"
	nValidInputs := &WhatsAppActionNode{
		action: node.ActionFromMap(map[string]any{
			"qr_token": "{{ cred.wa_test }}",
			"to":       "62812345678",
			"message":  "hello",
		}),
	}
	res, err = nValidInputs.Execute(ctx)
	if err == nil {
		t.Error("expected error due to disconnected client, got none")
	}
	if !strings.Contains(err.Error(), "not connected") && !strings.Contains(err.Error(), "not initialized") {
		t.Errorf("unexpected error: %v", err)
	}
	if res.Handle != "error" {
		t.Errorf("expected handle 'error', got '%s'", res.Handle)
	}

}
