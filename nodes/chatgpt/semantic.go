package chatgpt

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"ekken/internal/logger"

	"github.com/chromedp/cdproto/accessibility"
	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/dom"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

// SemanticNode represents a simplified accessibility tree node.
type SemanticNode struct {
	BackendNodeID cdp.BackendNodeID
	Role          string
	Name          string
}

// pageState captures the current ChatGPT DOM and generation state.
type pageState struct {
	URL                      string   `json:"url"`
	HasPromptInput           bool     `json:"has_prompt_input"`
	HasDraft                 bool     `json:"has_draft"`
	DraftText                string   `json:"draft_text"`
	NeedsLogin               bool     `json:"needs_login"`
	HasChallenge             bool     `json:"has_challenge"`
	IsGenerating             bool     `json:"is_generating"`
	AssistantCount           int      `json:"assistant_count"`
	UserCount                int      `json:"user_count"`
	UserTurnID               string   `json:"user_turn_id"`
	UserTurnIDs              []string `json:"user_turn_ids"`
	UserText                 string   `json:"user_text"`
	AssistantID              string   `json:"assistant_id"`
	AssistantIDs             []string `json:"assistant_ids"`
	LastResponse             string   `json:"last_response"`
	RepliesToUser            bool     `json:"replies_to_user"`
	VirtualizedReplyComplete bool     `json:"virtualized_reply_complete"`
	HasCopy                  bool     `json:"has_copy"`
	CopyClicked              bool     `json:"copy_clicked"`
	ErrorBanner              string   `json:"error_banner"`
}

func findNodeBySemantic(ctx context.Context, roles []string, names []string) (*SemanticNode, error) {
	var axNodes []*accessibility.Node
	err := chromedp.Run(ctx,
		accessibility.Enable(),
		chromedp.ActionFunc(func(ctx context.Context) error {
			var err error
			axNodes, err = accessibility.GetFullAXTree().Do(ctx)
			return err
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get AXTree: %w", err)
	}

	for _, n := range axNodes {
		if n.Role == nil {
			continue
		}
		nRole := strings.Trim(strings.ToLower(string(n.Role.Value)), "\"")
		if !containsString(roles, nRole) {
			continue
		}
		nName := ""
		if n.Name != nil {
			nName = strings.Trim(strings.ToLower(string(n.Name.Value)), "\"")
		}
		for _, targetName := range names {
			if strings.Contains(nName, strings.ToLower(targetName)) {
				logger.DevPrintf("[ChatGPT Semantic] Match Role=%q Name=%q BackendNodeID=%d\n", nRole, nName, n.BackendDOMNodeID)
				return &SemanticNode{
					BackendNodeID: n.BackendDOMNodeID,
					Role:          nRole,
					Name:          nName,
				}, nil
			}
		}
	}

	return nil, fmt.Errorf("element with roles %v and names %v not found", roles, names)
}

func clickSemantic(ctx context.Context, target *SemanticNode) error {
	var nodeIDs []cdp.NodeID
	err := chromedp.Run(ctx, chromedp.ActionFunc(func(ctx context.Context) error {
		var err error
		nodeIDs, err = dom.PushNodesByBackendIDsToFrontend([]cdp.BackendNodeID{target.BackendNodeID}).Do(ctx)
		return err
	}))
	if err != nil {
		return fmt.Errorf("failed to resolve node to frontend: %w", err)
	}
	if len(nodeIDs) == 0 {
		return fmt.Errorf("could not resolve backend node ID to frontend node ID")
	}

	return chromedp.Run(ctx, chromedp.Click([]cdp.NodeID{nodeIDs[0]}, chromedp.ByNodeID))
}

const findPromptInputJS = `() => {
	const selector = '#prompt-textarea, main form textarea, main form [role="textbox"][contenteditable="true"], main form div[contenteditable="true"]';
	return Array.from(document.querySelectorAll(selector))
		.find(el => !el.disabled && !el.readOnly && el.getClientRects().length && getComputedStyle(el).visibility === 'visible');
}`

func readPageState(ctx context.Context) (pageState, error) {
	return evaluatePageState(ctx, nil)
}

func evaluatePageState(ctx context.Context, copyTarget *pageState) (pageState, error) {
	var state pageState
	target, err := json.Marshal(copyTarget)
	if err != nil {
		return state, err
	}
	js := `((copyTarget) => {
		const url = window.location.href || '';
		const bodyText = (document.body && document.body.innerText ? document.body.innerText : '').toLowerCase();
		const title = (document.title || '').toLowerCase();

		const promptEl = (` + findPromptInputJS + `)();
		const hasPromptInput = !!promptEl;
		const draftText = promptEl?.value ?? promptEl?.innerText ?? '';
		const hasDraft = !!draftText.trim();

		const hasChallenge =
			title.includes('just a moment') ||
			bodyText.includes('verify you are human') ||
			!!document.querySelector('iframe[src*="challenges.cloudflare.com"]');

		const loginBtn = document.querySelector('[data-testid="login-button"], a[href*="/auth/login"], button[data-testid="welcome-login-button"]');
		const needsLogin = !hasPromptInput && (
			url.includes('/auth/') ||
			url.includes('auth0.openai.com') ||
			!!loginBtn
		);

		const isGenerating = Array.from(document.querySelectorAll('button[data-testid="stop-button"], main form button[aria-label="Stop streaming"], main form button[aria-label="Stop generating"], main form button[aria-label="Stop response"]'))
			.some(btn => !btn.disabled && btn.getClientRects().length && getComputedStyle(btn).visibility === 'visible');

		const extractCleanText = (root) => {
			if (!root) return '';
			if (!root.querySelector('button, .sr-only')) return (root.innerText || root.textContent || '').trim();
			const clone = root.cloneNode(true);
			clone.querySelectorAll('button, .sr-only, .turn-action-controls').forEach(el => el.remove());
			return (clone.innerText || clone.textContent || '').trim();
		};

		const turnSelector = '[data-turn-response], [data-turn], [data-turn-id], [data-testid^="conversation-turn-"]';
		const turnCopySelector = 'button[data-testid="copy-turn-action-button"]';
		const copySelector = turnCopySelector + ', button[aria-label="Copy"]';
		const markdownSelector = '.markdown, .prose';
		const userSelector = '[data-accepted-prompt-id], [data-message-author-role="user"], [data-turn="user"]';
		const isUserContent = el => !!(el.closest(userSelector) || el.querySelector(userSelector));
		const roleMessages = (role, additional = '') => {
			const message = '[data-message-author-role="' + role + '"]';
			const selector = message + ', [data-turn="' + role + '"]' + additional;
			return [...document.querySelectorAll(selector)].filter(el => !el.querySelector(selector));
		};
		const turnID = (el) => {
			if (!el) return '';
			const turn = el.closest(turnSelector);
			const acceptedPrompt = el.closest('[data-accepted-prompt-id]');
			const virtualizedTurn = el.closest('[data-turn-key]');
			return acceptedPrompt?.getAttribute('data-accepted-prompt-id') || virtualizedTurn?.getAttribute('data-turn-key') ||
				el.getAttribute('data-message-id') || turn?.getAttribute('data-turn-id') || turn?.getAttribute('data-testid') || '';
		};

		const users = roleMessages('user', ', [data-accepted-prompt-id]');
		const assistantCandidates = new Set(roleMessages('assistant', ', [data-chatgpt-assistant-response], [data-talvt-turn-state]')
			.filter(el => !isUserContent(el)));
		for (const turn of document.querySelectorAll(turnSelector)) {
			if (isUserContent(turn) ||
				turn.querySelector('[data-message-author-role], [data-turn="user"], [data-turn="assistant"], [data-accepted-prompt-id], [data-chatgpt-assistant-response], [data-talvt-turn-state]')) continue;
			if ((turn.matches(markdownSelector) || turn.querySelector(markdownSelector + ', ' + turnCopySelector)) &&
				!turn.parentElement.closest('[data-message-author-role], [data-turn="user"], [data-turn="assistant"]')) {
				assistantCandidates.add(turn);
			}
		}
		// Some conversation layouts expose the assistant actions without any
		// message roles, turn attributes, or Markdown classes.
		const actionsByAssistant = new Map();
		for (const actions of document.querySelectorAll('main .turn-action-controls')) {
			if (actions.closest(userSelector) || !actions.querySelector(copySelector)) continue;
			const turn = actions.closest(turnSelector) || actions.parentElement;
			const keyedTurn = actions.closest('[data-turn-key]');
			const assistant = [...assistantCandidates].find(el => turn.contains(el) || el.contains(turn) ||
				(keyedTurn && el.closest('[data-turn-key]') === keyedTurn));
			if (assistant) {
				actionsByAssistant.set(assistant, actions);
			} else if (!isUserContent(turn)) {
				assistantCandidates.add(turn);
				actionsByAssistant.set(turn, actions);
			}
		}
		if (!assistantCandidates.size) {
			for (const block of document.querySelectorAll('main .markdown, main .prose')) {
				if (!isUserContent(block) && !block.parentElement.closest(markdownSelector)) {
					assistantCandidates.add(block);
				}
			}
		}
		const assistants = [...assistantCandidates].sort((a, b) =>
			(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) ? -1 : 1);
		const lastUser = users[users.length - 1];
		const lastAssistant = assistants[assistants.length - 1];
		const userContent = lastUser && (lastUser.querySelector('.whitespace-pre-wrap') || lastUser);
		const userText = extractCleanText(userContent);
		const assistantTurn = lastAssistant && lastAssistant.closest(turnSelector);
		const responseSelector = markdownSelector + ', [data-dil-response]';
		const markdown = Array.from(lastAssistant?.querySelectorAll(responseSelector) || [])
			.filter(el => !el.parentElement.closest(responseSelector));
		const lastResponse = markdown.length
			? markdown.map(extractCleanText).filter(Boolean).join('\n\n')
			: extractCleanText(lastAssistant);
		const repliesToUser = !!(lastUser && lastAssistant &&
			(lastUser.compareDocumentPosition(lastAssistant) & Node.DOCUMENT_POSITION_FOLLOWING));
		const assistantActions = actionsByAssistant.get(lastAssistant);
		const copyButton = Array.from((assistantActions || assistantTurn || lastAssistant)?.querySelectorAll(copySelector) || [])
			.find(btn => !btn.disabled && !btn.closest('pre, .markdown, .prose') &&
				(assistantActions || btn.closest(turnSelector) === assistantTurn));

		let copyClicked = false;
		if (copyTarget && copyButton &&
			url === copyTarget.url &&
			users.length === copyTarget.user_count && turnID(lastUser) === copyTarget.user_turn_id &&
			userText === copyTarget.user_text &&
			assistants.length === copyTarget.assistant_count && turnID(lastAssistant) === copyTarget.assistant_id &&
			lastResponse === copyTarget.last_response) {
			copyButton.click();
			copyClicked = true;
		}

		let errorBanner = '';
		const errSelectors = [
			'[data-testid="error-message"]',
			'.text-token-text-error',
			'[role="alert"]'
		];
		for (const sel of errSelectors) {
			const el = document.querySelector(sel);
			if (el && el.innerText && el.innerText.trim()) {
				errorBanner = el.innerText.trim();
				break;
			}
		}

		return {
			url,
			has_prompt_input: hasPromptInput,
			has_draft: hasDraft,
			draft_text: draftText,
			needs_login: needsLogin,
			has_challenge: hasChallenge,
			is_generating: isGenerating,
			assistant_count: assistants.length,
			user_count: users.length,
			user_turn_id: turnID(lastUser),
			user_turn_ids: users.map(turnID).filter(Boolean),
			user_text: userText,
			assistant_id: turnID(lastAssistant),
			assistant_ids: assistants.map(turnID).filter(Boolean),
			last_response: lastResponse,
			replies_to_user: repliesToUser,
			virtualized_reply_complete: !!lastAssistant?.closest('[data-turn-key]') &&
				lastAssistant.closest('[data-talvt-turn-state]')?.getAttribute('data-talvt-turn-state') === 'complete',
			has_copy: !!copyButton,
			copy_clicked: copyClicked,
			error_banner: errorBanner
		};
	})(` + string(target) + `)`

	if err := chromedp.Run(ctx, chromedp.Evaluate(js, &state)); err != nil {
		return state, err
	}
	return state, nil
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

// copyAssistantMarkdown reads Markdown from the Copy button for the observed assistant turn.
func copyAssistantMarkdown(ctx context.Context, target pageState) (string, error) {
	if !target.HasCopy {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()

	_ = chromedp.Run(ctx, chromedp.ActionFunc(func(c context.Context) error {
		_ = browser.SetPermission(
			&browser.PermissionDescriptor{Name: "clipboard-read"},
			browser.PermissionSettingGranted,
		).WithOrigin("https://chatgpt.com").Do(c)
		return browser.SetPermission(
			&browser.PermissionDescriptor{Name: "clipboard-write"},
			browser.PermissionSettingGranted,
		).WithOrigin("https://chatgpt.com").Do(c)
	}))

	if err := chromedp.Run(ctx, chromedp.Evaluate(`navigator.clipboard.writeText('')`, nil, func(p *runtime.EvaluateParams) *runtime.EvaluateParams {
		return p.WithAwaitPromise(true)
	})); err != nil {
		return "", err
	}

	state, err := evaluatePageState(ctx, &target)
	if err != nil {
		return "", err
	}
	if !state.CopyClicked {
		return "", fmt.Errorf("assistant turn copy button is no longer available")
	}

	if err := sleepCtx(ctx, 250*time.Millisecond); err != nil {
		return "", err
	}

	var copied string
	readJS := `navigator.clipboard.readText()`
	if err := chromedp.Run(ctx, chromedp.Evaluate(readJS, &copied, func(p *runtime.EvaluateParams) *runtime.EvaluateParams {
		return p.WithAwaitPromise(true)
	})); err != nil {
		return "", err
	}
	trimmed := strings.TrimSpace(copied)
	if trimmed == "" {
		return "", fmt.Errorf("clipboard did not update after clicking Copy")
	}
	return trimmed, nil
}
