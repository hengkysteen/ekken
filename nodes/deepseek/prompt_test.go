package deepseek

import (
	"testing"

	"ekken/internal/features/workflow/node"
)

func TestDeepSeekSendPrompt(t *testing.T) {
	const chatURL = deepSeekURL + "a/chat/s/test-chat"
	const chatPage = `<main>
		<section id="messages">
			<div class="ds-user-message">Earlier prompt</div>
			<div class="ds-markdown">Earlier answer</div>
		</section>
		<textarea id="chat-input"></textarea>
		<button type="button" aria-label="Send message">Send</button>
		<button class="chat-input-stop-button" hidden>Stop</button>
	</main>
	<script>
	const composer = document.querySelector('#chat-input');
	const messages = document.querySelector('#messages');
	const stop = document.querySelector('.chat-input-stop-button');
	let sends = 0;
	document.querySelector('[aria-label="Send message"]').onclick = () => {
		const user = document.createElement('div');
		user.className = 'ds-user-message';
		user.textContent = composer.value;
		composer.value = '';
		messages.append(user);
		history.pushState({}, '', '/a/chat/s/test-chat');
		stop.hidden = false;
		const turn = document.createElement('article');
		turn.dataset.messageAuthorRole = 'assistant';
		turn.dataset.messageId = 'reply-' + (++sends);
		turn.innerHTML = '<div class="ds-think-content"><div class="ds-markdown">Thinking</div></div>' +
			'<div class="ds-markdown">Partial answer</div>';
		messages.append(turn);
		setTimeout(() => {
			turn.lastElementChild.textContent = 'Final answer ' + sends;
			stop.hidden = true;
		}, 1300);
	};
	</script>`
	ctx := fixtureBrowser(t, deepSeekURL, map[string]string{deepSeekURL: chatPage, chatURL: chatPage})
	ctx.Variables = map[string]any{"topic": "café"}

	for _, tc := range []struct {
		prompt, wantPrompt, status, reply string
		wait                              bool
	}{
		{"Explain {{ topic }}.\nSecond line.", "Explain café.\nSecond line.", "success", "Final answer 1", true},
		{"One more", "One more", "success", "Final answer 2", true},
		{"Submit only", "Submit only", "submitted", "", false},
	} {
		action := &DeepSeekNode{Action: node.Action{Type: "send_prompt", Fields: []node.NodeField{
			{Key: "prompt", Value: tc.prompt}, {Key: "wait_for_response", Value: tc.wait},
		}}}
		result, err := action.Execute(ctx)
		if err != nil {
			t.Fatalf("send %q: %v", tc.prompt, err)
		}
		payload, ok := result.Response.(map[string]any)
		if !ok || result.Handle != "success" || payload["status"] != tc.status || payload["prompt"] != tc.wantPrompt ||
			payload["conversation_url"] != chatURL {
			t.Fatalf("send %q returned %+v", tc.prompt, result)
		}
		if reply, exists := payload["response"]; exists != tc.wait || (exists && reply != tc.reply) {
			t.Fatalf("send %q returned reply %q, want %q", tc.prompt, reply, tc.reply)
		}
	}
}

func TestDeepSeekConversationURL(t *testing.T) {
	const chatURL = deepSeekURL + "a/chat/s/test-chat"
	if got := conversationURL(chatURL); got != chatURL {
		t.Fatalf("expected a DeepSeek chat URL, got %q", got)
	}
	for _, raw := range []string{
		deepSeekURL + "sign_in", "https://chat.deepseek.com.invalid/a/chat/s/test-chat",
		"https://user@chat.deepseek.com/a/chat/s/test-chat", deepSeekURL + "a/chat/s/abc%2Fdef",
	} {
		if got := conversationURL(raw); got != "" {
			t.Errorf("accepted unexpected conversation URL %q", got)
		}
	}
}
