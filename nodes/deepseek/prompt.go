package deepseek

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
)

func (n *DeepSeekNode) sendPrompt(ctx context.Context, workflow *node.NodeContext) (map[string]any, error) {
	promptValue, _ := node.FieldValue(n.Action, "prompt").(string)
	prompt := strings.TrimSpace(node.ParseTemplate(promptValue, workflow.Variables))
	if prompt == "" {
		return nil, fmt.Errorf("DeepSeek prompt is required")
	}
	wait, configured := node.FieldValue(n.Action, "wait_for_response").(bool)
	wait = !configured || wait
	newChat, _ := node.FieldValue(n.Action, "new_chat").(bool)
	conversation, _ := node.FieldValue(n.Action, "conversation_url").(string)
	target := strings.TrimSpace(node.ParseTemplate(conversation, workflow.Variables))
	if newChat {
		target = deepSeekURL
	} else if target != "" && conversationURL(target) == "" {
		return nil, fmt.Errorf("conversation_url must be a DeepSeek Web chat URL")
	}

	started := time.Now()
	if err := openDeepSeek(ctx, target); err != nil {
		return nil, fmt.Errorf("open DeepSeek chat: %w", err)
	}
	ready, err := pollPromptPage(ctx, "wait for the DeepSeek composer", func(state promptPage) (bool, error) {
		return state.HasComposer && !state.Generating, nil
	})
	if err != nil {
		return nil, err
	}
	if ready.Draft != "" && normalizePrompt(ready.Draft) != normalizePrompt(prompt) {
		return nil, fmt.Errorf("DeepSeek composer has an unsent draft; clear it or enable New Chat")
	}

	focused, err := readPromptPage(ctx, "focus")
	if err != nil || !focused.Focused {
		return nil, fmt.Errorf("could not focus the DeepSeek composer")
	}
	if err := chromedp.Run(ctx, input.InsertText(strings.ReplaceAll(prompt, "\r\n", "\n"))); err != nil {
		return nil, fmt.Errorf("enter DeepSeek prompt: %w", err)
	}
	before, err := readPromptPage(ctx, "send")
	if err != nil {
		return nil, fmt.Errorf("read DeepSeek composer: %w", err)
	}
	if err := before.validate(); err != nil {
		return nil, err
	}
	if before.Generating || normalizePrompt(before.Draft) != normalizePrompt(prompt) {
		return nil, fmt.Errorf("DeepSeek composer is busy or did not retain the prompt")
	}
	if before.SendPoint != nil {
		err = chromedp.Run(ctx, chromedp.MouseClickXY(before.SendPoint.X, before.SendPoint.Y))
	} else if !before.HasSendControl && before.Focused {
		err = chromedp.Run(ctx, chromedp.KeyEvent("\r"))
	} else {
		return nil, fmt.Errorf("DeepSeek send control is unavailable")
	}
	if err != nil {
		return nil, fmt.Errorf("submit DeepSeek prompt: %w", err)
	}

	result, err := waitForReply(ctx, before, prompt, wait)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"status": "submitted", "prompt": prompt, "conversation_url": conversationURL(result.URL),
		"duration_ms": time.Since(started).Milliseconds(),
	}
	if wait {
		payload["status"] = "success"
		payload["response"] = result.Reply
	}
	return payload, nil
}

func conversationURL(raw string) string {
	if !isDeepSeekURL(raw) {
		return ""
	}
	parsed, _ := url.Parse(raw)
	session, ok := strings.CutPrefix(strings.TrimSuffix(parsed.Path, "/"), "/a/chat/s/")
	if !ok || session == "" || strings.Contains(session, "/") || session == "." || session == ".." {
		return ""
	}
	return raw
}

func normalizePrompt(value string) string {
	return strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\u00a0", " ").Replace(value))
}

func waitForReply(ctx context.Context, before promptPage, prompt string, wait bool) (promptPage, error) {
	var confirmedAt time.Time
	var candidate promptPage
	stable := 0
	return pollPromptPage(ctx, "wait for the new DeepSeek reply", func(state promptPage) (bool, error) {
		if state.Error != "" && state.Error != before.Error && !state.Generating {
			return false, fmt.Errorf("DeepSeek reported an error: %s", state.Error)
		}
		newUser := addedMessage(state.UserID, before.UserID, state.UserCount, before.UserCount) &&
			normalizePrompt(state.UserText) == normalizePrompt(prompt)
		newReply := addedMessage(state.ReplyID, before.ReplyID, state.ReplyCount, before.ReplyCount)
		chatURL := conversationURL(state.URL)
		if confirmedAt.IsZero() && (newUser || (state.HasComposer && state.Draft == "" &&
			(state.Generating || newReply || (chatURL != "" && state.URL != before.URL)))) {
			confirmedAt = time.Now()
		}
		if confirmedAt.IsZero() {
			return false, nil
		}
		urlReady := chatURL != "" || time.Since(confirmedAt) >= 2*time.Second
		if !wait {
			return urlReady, nil
		}
		if !newReply || state.Reply == "" || state.Generating || (newUser && !state.ReplyAfterUser) {
			stable = 0
			return false, nil
		}
		if state.Reply == candidate.Reply && state.ReplyCount == candidate.ReplyCount && state.ReplyID == candidate.ReplyID {
			stable++
		} else {
			candidate, stable = state, 1
		}
		return stable >= 3 && urlReady, nil
	})
}

func addedMessage(currentID, previousID string, currentCount, previousCount int) bool {
	if currentID != "" && previousID != "" {
		return currentID != previousID
	}
	return currentCount > previousCount
}

type promptPage struct {
	URL, Draft, UserText, UserID, Reply, ReplyID, Error             string
	UserCount, ReplyCount                                           int
	Trusted, HasComposer, Focused, SignedOut, Challenge, Generating bool
	HasSendControl, ReplyAfterUser                                  bool
	SendPoint                                                       *struct{ X, Y float64 }
}

func (p promptPage) validate() error {
	switch {
	case !p.Trusted:
		return fmt.Errorf("DeepSeek chat opened an unexpected page")
	case p.Challenge:
		return fmt.Errorf("DeepSeek requires verification in Chrome")
	case p.SignedOut:
		return fmt.Errorf("DeepSeek is signed out; run the Login action first")
	default:
		return nil
	}
}

func pollPromptPage(ctx context.Context, stage string, done func(promptPage) (bool, error)) (promptPage, error) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		state, err := readPromptPage(ctx, "")
		if err == nil {
			if err := state.validate(); err != nil {
				return promptPage{}, err
			}
			ready, err := done(state)
			if ready || err != nil {
				return state, err
			}
		}
		select {
		case <-ctx.Done():
			return promptPage{}, fmt.Errorf("could not %s: %w", stage, ctx.Err())
		case <-ticker.C:
		}
	}
}

func readPromptPage(ctx context.Context, action string) (promptPage, error) {
	var state promptPage
	err := chromedp.Run(ctx, chromedp.Evaluate("("+promptPageScript+")("+strconv.Quote(action)+")", &state))
	return state, err
}

const findComposerScript = `[...document.querySelectorAll('#chat-input, main textarea, textarea[placeholder*="DeepSeek" i]')]
		.find(el => visible(el) && !el.disabled && !el.readOnly && (el.matches('textarea') || el.isContentEditable))`

const promptPageScript = `(action) => {
	const visible = el => el && el.getClientRects().length && getComputedStyle(el).visibility === 'visible';
	const state = {
		URL: location.href,
		Trusted: location.origin === 'https://chat.deepseek.com',
		SignedOut: /^\/(?:sign_in|sign-in|login)\/?$/i.test(location.pathname),
		Challenge: /just a moment|verify you are human/i.test(document.title) ||
			!!document.querySelector('iframe[src*="challenges.cloudflare.com"]')
	};
	if (!state.Trusted || state.SignedOut || state.Challenge) return state;

	const composer = ` + findComposerScript + `;
	state.HasComposer = !!composer;
	state.Draft = (composer?.value ?? composer?.innerText ?? '').trim();
	state.Generating = [...document.querySelectorAll(
		'#chat-input-stop-button, .chat-input-stop-button, [data-testid="stop-button"], ' +
		'button[aria-label^="Stop generating" i], [role="button"][aria-label^="Stop response" i], ' +
		'[data-message-author-role="assistant"][aria-busy="true"]'
	)].some(visible);

	const userSelector = '[data-message-author-role="user"], .ds-user-message';
	const replySelector = '[data-message-author-role="assistant"], .ds-message-assistant, .ds-markdown';
	const reasoning = '.ds-think-content, .ds-thinking, [data-testid="reasoning-content"]';
	const messages = (selector, exclude) => [...document.querySelectorAll(selector)].filter(el =>
		visible(el) && !el.parentElement.closest(selector) && (!exclude || !el.closest(exclude)));
	const users = messages(userSelector);
	const replies = messages(replySelector, userSelector + ', ' + reasoning);
	const user = users.at(-1);
	const reply = replies.at(-1);
	const id = el => el?.closest('[data-message-id]')?.getAttribute('data-message-id') || el?.id || '';
	state.UserCount = users.length;
	state.ReplyCount = replies.length;
	state.UserID = id(user);
	state.ReplyID = id(reply);
	state.UserText = (user?.innerText || '').trim();
	state.ReplyAfterUser = !!(user && reply && (user.compareDocumentPosition(reply) & Node.DOCUMENT_POSITION_FOLLOWING));
	if (reply) {
		const prose = [...reply.querySelectorAll('.ds-markdown')].filter(el => visible(el) && !el.closest(reasoning));
		if (prose.length) {
			state.Reply = prose.map(el => el.innerText.trim()).filter(Boolean).join('\n\n');
		} else if (reply.querySelector(reasoning + ', button')) {
			const copy = reply.cloneNode(true);
			copy.querySelectorAll(reasoning + ', button, [role="button"]').forEach(el => el.remove());
			state.Reply = (copy.textContent || '').trim();
		} else {
			state.Reply = (reply.innerText || '').trim();
		}
	}
	state.Error = ([...document.querySelectorAll('[role="alert"], .ds-toast--error')].find(visible)?.innerText || '').trim();

	if (!composer || state.Generating) return state;
	if (action === 'focus') {
		composer.focus();
		if (composer.matches('textarea')) {
			composer.select();
		} else {
			const range = document.createRange();
			range.selectNodeContents(composer);
			const selection = window.getSelection();
			selection.removeAllRanges();
			selection.addRange(range);
		}
	}
	state.Focused = document.activeElement === composer;
	if (action === 'send') {
		const selector = '#chat-input-send-button, .chat-input-send-button, [data-testid="send-button"], ' +
			'button[aria-label="Send" i], [aria-label="Send message" i], [aria-label="发送"], [title="Send" i]';
		const send = [...document.querySelectorAll(selector)].find(visible) ||
			[...(composer.closest('form')?.querySelectorAll('button[type="submit"]') || [])].find(visible);
		state.HasSendControl = !!send;
		if (send && !send.disabled && send.getAttribute('aria-disabled') !== 'true') {
			send.scrollIntoView({block: 'nearest', inline: 'nearest'});
			const box = send.getBoundingClientRect();
			const x = box.left + box.width / 2;
			const y = box.top + box.height / 2;
			if (send.contains(document.elementFromPoint(x, y))) state.SendPoint = {X: x, Y: y};
		}
	}
	return state;
}`
