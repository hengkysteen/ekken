package chatgpt

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"ekken/internal/features/workflow/node"
	"ekken/internal/logger"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

const (
	chatGPTBaseURL       = "https://chatgpt.com/"
	pollInterval         = 400 * time.Millisecond
	stableResponseChecks = 3
	submissionWait       = 15 * time.Second
	conversationURLWait  = 5 * time.Second
)

func (n *ChatGPTNode) sendPrompt(actionCtx context.Context, ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	promptRaw := stringField(n.Action, "prompt")
	prompt := strings.TrimSpace(node.ParseTemplate(promptRaw, ctx.Variables))
	if prompt == "" {
		return node.NodeExecutionResult{}, fmt.Errorf("prompt is required")
	}

	newChat := boolField(n.Action, "new_chat", false)
	waitForResponse := boolField(n.Action, "wait_for_response", true)
	conversationURL := strings.TrimSpace(node.ParseTemplate(stringField(n.Action, "conversation_url"), ctx.Variables))

	startedAt := time.Now()
	targetURL, err := resolveNavigationTarget(actionCtx, newChat, conversationURL)
	if err != nil {
		return node.NodeExecutionResult{}, err
	}
	if targetURL != "" {
		logger.DevPrintf("[ChatGPT] Navigating to %s...\n", targetURL)
		if err := navigateAndFocus(actionCtx, targetURL); err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("navigation failed: %w", err)
		}
	} else {
		if err := bringTabToFront(actionCtx); err != nil {
			return node.NodeExecutionResult{}, err
		}
	}

	if _, err := waitForPromptReady(actionCtx); err != nil {
		return node.NodeExecutionResult{}, err
	}

	if err := setPromptText(actionCtx, prompt); err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("failed to input prompt: %w", err)
	}

	initialState, err := readPageState(actionCtx)
	if err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("failed to read ChatGPT state before submit: %w", err)
	}

	if !initialState.HasDraft {
		return node.NodeExecutionResult{}, fmt.Errorf("ChatGPT composer did not retain the prompt")
	}
	if normalizePromptDraft(initialState.DraftText) != normalizePromptDraft(prompt) {
		return node.NodeExecutionResult{}, fmt.Errorf("ChatGPT composer text differs from the intended prompt")
	}

	if err := submitPrompt(actionCtx); err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("failed to submit prompt: %w", err)
	}

	finalState, err := waitForPromptResult(actionCtx, initialState, waitForResponse)
	if err != nil {
		return node.NodeExecutionResult{}, err
	}
	if !waitForResponse {
		return jsonSuccessResult(map[string]any{
			"status":           "submitted",
			"prompt":           prompt,
			"conversation_url": reusableConversationURL(finalState.URL),
			"duration_ms":      time.Since(startedAt).Milliseconds(),
		}), nil
	}

	responseText := finalState.LastResponse
	if copied, err := copyAssistantMarkdown(actionCtx, finalState); err == nil && copied != "" {
		responseText = copied
	}

	return jsonSuccessResult(map[string]any{
		"status":           "success",
		"prompt":           prompt,
		"response":         responseText,
		"conversation_url": reusableConversationURL(finalState.URL),
		"duration_ms":      time.Since(startedAt).Milliseconds(),
	}), nil
}

func resolveNavigationTarget(ctx context.Context, newChat bool, conversationURL string) (string, error) {
	var currentURL string
	if !newChat {
		if err := chromedp.Run(ctx, chromedp.Location(&currentURL)); err != nil {
			return "", err
		}
	}
	return navigationTarget(currentURL, newChat, conversationURL)
}

func navigationTarget(currentURL string, newChat bool, conversationURL string) (string, error) {
	if newChat {
		return chatGPTBaseURL, nil
	}
	if conversationURL != "" {
		normalized, err := normalizeTargetURL(conversationURL)
		if err != nil {
			return "", err
		}
		if strings.TrimRight(currentURL, "/") == strings.TrimRight(normalized, "/") {
			return "", nil
		}
		return normalized, nil
	}
	if !isChatGPTURL(currentURL) {
		return chatGPTBaseURL, nil
	}
	return "", nil
}

func isConversationURL(rawURL string) bool {
	parsed, err := url.Parse(rawURL)
	return err == nil && strings.Contains(parsed.Path, "/c/") && !strings.HasSuffix(parsed.Path, "/c/")
}

func reusableConversationURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	if _, id, found := strings.Cut(parsed.Path, "/c/"); found && strings.HasPrefix(id, "local-chatgpt:") {
		return ""
	}
	return rawURL
}

func normalizeTargetURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid conversation_url: %q", raw)
	}
	if !isChatGPTURL(parsed.String()) {
		return "", fmt.Errorf("conversation_url must point to chatgpt.com or chat.openai.com")
	}
	return parsed.String(), nil
}

func isChatGPTURL(rawURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Scheme != "https" {
		return false
	}
	return strings.EqualFold(parsed.Hostname(), "chatgpt.com") || strings.EqualFold(parsed.Hostname(), "chat.openai.com")
}

func bringTabToFront(ctx context.Context) error {
	return chromedp.Run(ctx, chromedp.ActionFunc(func(c context.Context) error {
		_ = page.BringToFront().Do(c)
		_ = emulation.SetFocusEmulationEnabled(true).Do(c)
		return nil
	}))
}

func navigateAndFocus(ctx context.Context, targetURL string) error {
	return chromedp.Run(ctx,
		chromedp.ActionFunc(func(c context.Context) error {
			_ = page.BringToFront().Do(c)
			_ = emulation.SetFocusEmulationEnabled(true).Do(c)
			return nil
		}),
		chromedp.Navigate(targetURL),
	)
}

func waitForPromptReady(ctx context.Context) (pageState, error) {
	var hydrationDeadline time.Time
	for {
		if err := ctx.Err(); err != nil {
			return pageState{}, fmt.Errorf("timed out waiting for ChatGPT prompt input: %w", err)
		}

		state, err := readPageState(ctx)
		if err == nil {
			if err := validateInteractiveState(state); err != nil {
				return pageState{}, err
			}
			if state.HasDraft && strings.Contains(strings.ToLower(state.ErrorBanner), "clear the draft to continue opening this link") {
				return pageState{}, fmt.Errorf("ChatGPT could not open the conversation because an unsent draft is blocking navigation: %s", state.ErrorBanner)
			}
			if state.HasPromptInput && !state.IsGenerating {
				// On existing conversation URLs (/c/...), wait briefly for existing turns to hydrate
				// so initialState includes prior assistant turns.
				if isConversationURL(state.URL) && state.AssistantCount == 0 {
					if hydrationDeadline.IsZero() {
						hydrationDeadline = time.Now().Add(2500 * time.Millisecond)
					}
					if time.Now().Before(hydrationDeadline) {
						if err := sleepCtx(ctx, pollInterval); err != nil {
							return pageState{}, err
						}
						continue
					}
				}
				return state, nil
			}
		}

		if err := sleepCtx(ctx, pollInterval); err != nil {
			return pageState{}, err
		}
	}
}

func validateInteractiveState(state pageState) error {
	if state.HasChallenge {
		return fmt.Errorf("ChatGPT page is gated by a human verification challenge; complete it manually in Chrome and retry")
	}
	if state.NeedsLogin {
		return fmt.Errorf("ChatGPT session is not logged in; please sign in using the Chrome profile first")
	}
	return nil
}

func setPromptText(ctx context.Context, prompt string) error {
	js := `(() => {
		const el = (` + findPromptInputJS + `)();
		if (!el) return false;
		el.focus();
		if (el.tagName === 'TEXTAREA') {
			el.select();
		} else {
			const range = document.createRange();
			range.selectNodeContents(el);
			const selection = window.getSelection();
			selection.removeAllRanges();
			selection.addRange(range);
		}
		return true;
	})()`
	var focused bool
	if err := chromedp.Run(ctx, chromedp.Evaluate(js, &focused)); err != nil {
		return err
	}
	if !focused {
		return fmt.Errorf("prompt input element not found")
	}
	strokes := planPromptTyping(strings.ReplaceAll(prompt, "\r\n", "\n"))
	interval := min(55*time.Millisecond, 8*time.Second/time.Duration(max(1, len(strokes))))
	return chromedp.Run(ctx, chromedp.ActionFunc(func(c context.Context) error {
		for i, stroke := range strokes {
			if i > 0 {
				delay := interval
				if stroke.erase && !strokes[i-1].erase {
					delay += 160 * time.Millisecond
				}
				if err := sleepCtx(c, delay); err != nil {
					return err
				}
			}
			if err := stroke.typeIn(c); err != nil {
				return err
			}
		}
		return sleepCtx(c, 600*time.Millisecond)
	}))
}

type promptStroke struct {
	char  rune
	erase bool
}

func (s promptStroke) typeIn(ctx context.Context) error {
	if s.erase {
		return chromedp.KeyEvent(kb.Backspace).Do(ctx)
	}
	if s.char >= ' ' && s.char <= '~' {
		return chromedp.KeyEvent(string(s.char)).Do(ctx)
	}
	// Insert line breaks and Unicode text without triggering composer shortcuts.
	return input.InsertText(string(s.char)).Do(ctx)
}

func planPromptTyping(prompt string) []promptStroke {
	letters := []rune(prompt)
	strokes := make([]promptStroke, 0, len(letters))
	nextTypo := 8 + rand.IntN(8)
	corrections := 0
	for i, char := range letters {
		if corrections < 3 && i >= nextTypo && i+1 < len(letters) && isLatinKey(char) && isLatinKey(letters[i+1]) {
			length := 2
			if i+2 < len(letters) && isLatinKey(letters[i+2]) && rand.IntN(2) == 0 {
				length++
			}
			strokes = append(strokes, promptStroke{char: nearbyPromptKey(char)})
			for _, following := range letters[i+1 : i+length] {
				strokes = append(strokes, promptStroke{char: following})
			}
			for range length {
				strokes = append(strokes, promptStroke{erase: true})
			}
			corrections++
			nextTypo = i + 16 + rand.IntN(16)
		}
		strokes = append(strokes, promptStroke{char: char})
	}
	return strokes
}

func isLatinKey(char rune) bool {
	return char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z'
}

func nearbyPromptKey(char rune) rune {
	lower := unicode.ToLower(char)
	for _, row := range []string{"qwertyuiop", "asdfghjkl", "zxcvbnm"} {
		if i := strings.IndexRune(row, lower); i >= 0 {
			neighbor := min(i+1, len(row)-1)
			if i > 0 && (neighbor == i || rand.IntN(2) == 0) {
				neighbor = i - 1
			}
			key := rune(row[neighbor])
			if char != lower {
				return unicode.ToUpper(key)
			}
			return key
		}
	}
	return char
}

func normalizePromptDraft(text string) string {
	return strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\u00a0", " ").Replace(text))
}

func submitPrompt(ctx context.Context) error {
	js := `(() => {
		const el = (` + findPromptInputJS + `)();
		if (!el || !(el.value || el.innerText || '').trim()) return null;
		const form = el.closest('form');
		const scope = form || el.closest('main');
		if (!scope) return null;

		const selector = 'button[data-testid="send-button"], button[aria-label="Send prompt" i], button[aria-label="Send message" i], button[aria-label="Send" i]';
		const ready = b => !b.disabled && b.getAttribute('aria-disabled') !== 'true' &&
			b.getClientRects().length && getComputedStyle(b).visibility === 'visible';
		const named = [...scope.querySelectorAll(selector)];
		const candidates = named.length ? named : [...(form?.querySelectorAll('button[type="submit"]') || [])];
		const btn = candidates.find(ready);
		if (!btn) return null;

		btn.scrollIntoView({block: 'nearest', inline: 'nearest'});
		const rect = btn.getBoundingClientRect();
		const x = rect.left + rect.width / 2;
		const y = rect.top + rect.height / 2;
		return btn.contains(document.elementFromPoint(x, y)) ? {x, y} : null;
	})()`
	var point struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	}
	err := chromedp.Run(ctx, chromedp.Poll(js, &point,
		chromedp.WithPollingInterval(100*time.Millisecond),
		chromedp.WithPollingTimeout(3*time.Second),
	))
	if err == nil {
		return chromedp.Run(ctx, chromedp.MouseClickXY(point.X, point.Y))
	}
	if !errors.Is(err, chromedp.ErrPollingTimeout) {
		return err
	}

	focusJS := `(() => {
		const el = (` + findPromptInputJS + `)();
		if (!el || !(el.value || el.innerText || '').trim()) return false;
		el.focus();
		return document.activeElement === el;
	})()`
	var focused bool
	if err := chromedp.Run(ctx, chromedp.Evaluate(focusJS, &focused)); err != nil {
		return err
	}
	if !focused {
		return fmt.Errorf("send button unavailable and no populated composer could be focused")
	}
	return chromedp.Run(ctx, chromedp.KeyEvent("\r"))
}

func waitForPromptResult(ctx context.Context, initialState pageState, waitForResponse bool) (pageState, error) {
	submissionDeadline := time.Now().Add(submissionWait)
	var urlDeadline time.Time
	submitted := false
	var lastCandidate pageState
	lastState := initialState
	stableCount := 0

	for {
		if err := ctx.Err(); err != nil {
			return pageState{}, promptWaitError(err, lastState, submitted)
		}

		state, err := readPageState(ctx)
		if err == nil {
			lastState = state
			if err := validateInteractiveState(state); err != nil {
				return pageState{}, err
			}
			if state.ErrorBanner != "" && state.ErrorBanner != initialState.ErrorBanner && !state.IsGenerating {
				return pageState{}, fmt.Errorf("ChatGPT reported an error: %s", state.ErrorBanner)
			}

			newUser := hasNewTurn(state.UserCount, state.UserTurnID, initialState.UserCount, initialState.UserTurnID) &&
				!slices.Contains(initialState.UserTurnIDs, state.UserTurnID)
			newAssistant := hasNewTurn(state.AssistantCount, state.AssistantID, initialState.AssistantCount, initialState.AssistantID) &&
				!slices.Contains(initialState.AssistantIDs, state.AssistantID)
			urlChanged := isConversationURL(state.URL) && state.URL != initialState.URL
			draftCleared := state.HasPromptInput && !state.HasDraft
			if !submitted && (newUser || (draftCleared && (state.IsGenerating || urlChanged || newAssistant))) {
				submitted = true
				urlDeadline = time.Now().Add(conversationURLWait)
			}

			urlReady := (isConversationURL(state.URL) && reusableConversationURL(state.URL) != "") || !time.Now().Before(urlDeadline)
			if submitted && !waitForResponse && urlReady {
				return state, nil
			}
			if submitted && waitForResponse && isCompletedReply(state, newUser, newAssistant) {
				if state.UserTurnID == lastCandidate.UserTurnID && state.UserCount == lastCandidate.UserCount &&
					state.AssistantID == lastCandidate.AssistantID && state.AssistantCount == lastCandidate.AssistantCount &&
					state.LastResponse == lastCandidate.LastResponse {
					stableCount++
				} else {
					lastCandidate = state
					stableCount = 1
				}
				if stableCount >= stableResponseChecks && urlReady {
					return state, nil
				}
			} else {
				stableCount = 0
			}

			if !submitted && time.Now().After(submissionDeadline) {
				return pageState{}, fmt.Errorf("ChatGPT did not confirm prompt submission (url=%s, draft_present=%v, user_turns=%d→%d, assistant_turns=%d→%d)",
					state.URL, state.HasDraft, initialState.UserCount, state.UserCount, initialState.AssistantCount, state.AssistantCount)
			}
		}

		if err := sleepCtx(ctx, pollInterval); err != nil {
			return pageState{}, promptWaitError(err, lastState, submitted)
		}
	}
}

func isCompletedReply(state pageState, newUser, newAssistant bool) bool {
	if !newAssistant || state.LastResponse == "" {
		return false
	}
	// The virtualized layout can render prompt and reply in a different DOM order.
	if state.VirtualizedReplyComplete {
		return true
	}
	return (!newUser || state.RepliesToUser) && (!state.IsGenerating || state.HasCopy)
}

func promptWaitError(err error, state pageState, submitted bool) error {
	return fmt.Errorf("waiting for ChatGPT (submitted=%v, generating=%v, user_turns=%d, assistant_turns=%d, reply_text=%v, copy_button=%v): %w",
		submitted, state.IsGenerating, state.UserCount, state.AssistantCount, state.LastResponse != "", state.HasCopy, err)
}

func hasNewTurn(count int, id string, initialCount int, initialID string) bool {
	if count == 0 {
		return false
	}
	if id != "" && initialID != "" {
		return id != initialID
	}
	return count > initialCount
}

func stringField(action node.Action, key string) string {
	val, _ := node.FieldValue(action, key).(string)
	return val
}

func boolField(action node.Action, key string, fallback bool) bool {
	val, ok := node.FieldValue(action, key).(bool)
	if !ok {
		return fallback
	}
	return val
}
