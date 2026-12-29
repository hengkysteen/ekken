package botfather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ekken/internal/features/workflow/node"
)

func TestTelegramNodesRegistered(t *testing.T) {
	for _, tc := range []struct {
		nodeType string
		action   string
		trigger  bool
	}{
		{"botfather", "send_message", false},
		{"botfather_incoming", "on_message", true},
	} {
		spec, ok := node.GlobalRegistry.GetSpec(tc.nodeType)
		if !ok || spec.DefaultAction != tc.action || spec.Icon != telegramIcon {
			t.Fatalf("unexpected spec for %s: %+v", tc.nodeType, spec)
		}
		if (spec.Tags[0] == "Trigger") != tc.trigger {
			t.Errorf("unexpected tags for %s: %v", tc.nodeType, spec.Tags)
		}
	}
}

func TestReceiveAndReply(t *testing.T) {
	const token = "1234:example_token"
	const chatID int64 = -1001234567890
	t.Cleanup(func() {
		botCursors.Lock()
		defer botCursors.Unlock()
		delete(botCursors.byID, "1234")
	})
	polls := []int64{0, 51, 52, 52}
	pollCount := 0
	api := fakeTelegram(func(w http.ResponseWriter, r *http.Request) {
		var params struct {
			ChatID         int64    `json:"chat_id"`
			Text           string   `json:"text"`
			Offset         int64    `json:"offset"`
			Timeout        int      `json:"timeout"`
			Limit          int      `json:"limit"`
			AllowedUpdates []string `json:"allowed_updates"`
		}
		if err := json.NewDecoder(r.Body).Decode(&params); err != nil || r.Method != http.MethodPost {
			t.Errorf("invalid Telegram request: %v", err)
		}
		switch r.URL.Path {
		case "/bot" + token + "/getUpdates":
			if pollCount >= len(polls) || params.Offset != polls[pollCount] {
				t.Errorf("unexpected offset %d on poll %d", params.Offset, pollCount)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			pollCount++
			if params.Timeout != 30 || params.Limit != 1 || strings.Join(params.AllowedUpdates, ",") != "message" {
				t.Errorf("unexpected getUpdates parameters: %+v", params)
			}
			switch pollCount {
			case 1:
				fmt.Fprint(w, `{"ok":true,"result":[{"update_id":50,"edited_message":{}}]}`)
			case 3:
				fmt.Fprint(w, `{"ok":true,"result":[]}`)
			default:
				fmt.Fprintf(w, `{"ok":true,"result":[{"update_id":%d,"message":{"message_id":7,"chat":{"id":%d},"from":{"id":10,"first_name":"Rina"},"text":"Halo"}}]}`, params.Offset, chatID)
			}
		case "/bot" + token + "/sendMessage":
			if params.ChatID != chatID || params.Text != "Hai Rina! Kamu bilang: Halo" {
				t.Errorf("unexpected sendMessage parameters: %+v", params)
			}
			fmt.Fprintf(w, `{"ok":true,"result":{"message_id":8,"chat":{"id":%d}}}`, chatID)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wf := &node.NodeContext{Context: ctx, Variables: map[string]any{"telegram_token": token}}
	incoming := botFatherNode{api: api, action: node.Action{Type: "on_message", Fields: []node.NodeField{
		{Key: "bot_token", Value: "{{ telegram_token }}"},
	}}}
	for _, id := range []int64{51, 52} {
		received, err := incoming.Execute(wf)
		if err != nil {
			t.Fatal(err)
		}
		output := received.Response.(map[string]any)
		if output["update_id"] != id || output["chat_id"] != chatID || output["message_id"] != int64(7) {
			t.Fatalf("unexpected incoming message: %#v", output)
		}
		wf.Variables["incoming"] = output
	}

	sender := botFatherNode{api: api, action: node.Action{Type: "send_message", Fields: []node.NodeField{
		{Key: "bot_token", Value: "{{ telegram_token }}"},
		{Key: "chat_id", Value: "{{ incoming.chat_id }}"},
		{Key: "message", Value: "Hai {{ incoming.from.first_name }}! Kamu bilang: {{ incoming.text }}"},
	}}}
	sent, err := sender.Execute(wf)
	if err != nil {
		t.Fatal(err)
	}
	if output := sent.Response.(map[string]any); output["message_id"] != int64(8) || output["chat_id"] != chatID {
		t.Fatalf("unexpected sent message: %#v", output)
	}
}

func TestIncomingStopAndConcurrentListener(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	api := fakeTelegram(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(canceled)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stop := make(chan struct{})
	incoming := botFatherNode{api: api, action: node.Action{
		Type: "on_message", Fields: []node.NodeField{{Key: "bot_token", Value: "5678:example_token"}},
	}}
	result := make(chan error, 1)
	go func() {
		_, err := incoming.Execute(&node.NodeContext{Context: ctx, Stop: stop})
		result <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("polling did not start")
	}
	if _, err := incoming.Execute(&node.NodeContext{Context: ctx}); err == nil || !strings.Contains(err.Error(), "already listening") {
		t.Errorf("expected a concurrent listener conflict, got %v", err)
	}
	close(stop)
	select {
	case err := <-result:
		if !errors.Is(err, node.ErrNodeStopped) {
			t.Errorf("expected stop error, got %v", err)
		}
	case <-ctx.Done():
		t.Fatal("polling did not stop")
	}
	select {
	case <-canceled:
	case <-ctx.Done():
		t.Fatal("HTTP request was not canceled")
	}
}

func TestBotTokenRedactedFromRequestError(t *testing.T) {
	const token = "1234:example_token"
	api := botAPI{
		baseURL: "https://api.telegram.org",
		client: &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
			return nil, fmt.Errorf("cannot reach %s", r.URL)
		})},
	}
	err := api.call(context.Background(), token, "sendMessage", nil, nil)
	if err == nil || strings.Contains(err.Error(), token) {
		t.Fatal("expected an error without the bot token")
	}
}

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	defer r.Body.Close()
	return f(r)
}

func fakeTelegram(handler http.HandlerFunc) botAPI {
	return botAPI{
		baseURL: "https://api.telegram.org",
		client: &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
			recorder := httptest.NewRecorder()
			handler(recorder, r)
			if err := r.Context().Err(); err != nil {
				return nil, err
			}
			return recorder.Result(), nil
		})},
	}
}
