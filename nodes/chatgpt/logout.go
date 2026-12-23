package chatgpt

import (
	"context"
	"fmt"

	"ekken/internal/features/workflow/node"

	"github.com/chromedp/chromedp"
)

const chatGPTLogoutURL = "https://chatgpt.com/auth/logout"

type logoutPage struct {
	URL       string
	Trusted   bool
	Challenge bool
	SignedOut bool
}

func (n *ChatGPTNode) logout(ctx context.Context) (node.NodeExecutionResult, error) {
	if state, err := readLogoutPage(ctx); err == nil && state.SignedOut && !state.Challenge {
		return jsonSuccessResult(map[string]any{"status": "already_logged_out", "url": state.URL}), nil
	}
	if err := navigateAndFocus(ctx, chatGPTLogoutURL); err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("failed to open ChatGPT logout URL: %w", err)
	}

	for {
		state, err := readLogoutPage(ctx)
		if err == nil {
			if state.Challenge {
				return node.NodeExecutionResult{}, fmt.Errorf("ChatGPT logout requires human verification")
			}
			if !state.Trusted {
				return node.NodeExecutionResult{}, fmt.Errorf("ChatGPT logout opened an unexpected page")
			}
			if state.SignedOut {
				return jsonSuccessResult(map[string]any{"status": "logged_out", "url": state.URL}), nil
			}
		}
		if err := sleepCtx(ctx, pollInterval); err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("could not confirm ChatGPT logout: %w", err)
		}
	}
}

func readLogoutPage(ctx context.Context) (logoutPage, error) {
	js := `(() => {
		const visible = el => el.getClientRects().length && getComputedStyle(el).visibility === 'visible';
		const host = location.hostname;
		const site = host === 'chatgpt.com' || host === 'chat.openai.com';
		const auth = host === 'auth.openai.com' || host === 'auth0.openai.com';
		const trusted = location.protocol === 'https:' && (site || auth);
		const loginPath = /^\/(?:auth\/)?(?:log-?in|sign-?in)(?:\/|$)/i.test(location.pathname);
		const challenge = /just a moment/i.test(document.title) ||
			!!document.querySelector('iframe[src*="challenges.cloudflare.com"]');
		const loginControl = '[data-testid="login-button"], [data-testid="welcome-login-button"], a[href="/auth/login"]';
		const signIn = [...document.querySelectorAll(loginControl + ', button, a')].some(el =>
			visible(el) && (el.matches(loginControl) || /^(?:log in|sign in|masuk)$/i.test((el.getAttribute('aria-label') || el.innerText || '').trim())));
		const profile = [...document.querySelectorAll('[data-testid="accounts-profile-button"], [data-testid="profile-button"]')].some(visible);
		const logoutPage = site && location.pathname === '/auth/logout';
		const logoutMessage = logoutPage && /you (?:have been|are now) (?:logged|signed) out/i.test(document.body?.innerText || '');

		return {
			URL: location.href,
			Trusted: trusted,
			Challenge: challenge,
			SignedOut: trusted && !profile && (loginPath || (site && signIn) || logoutMessage)
		};
	})()`
	var state logoutPage
	err := chromedp.Run(ctx, chromedp.Evaluate(js, &state))
	return state, err
}
