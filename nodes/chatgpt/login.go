package chatgpt

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
	"ekken/internal/logger"

	"github.com/chromedp/chromedp"
)

const chatGPTLoginURL = "https://chatgpt.com/login"

func (n *ChatGPTNode) login(actionCtx context.Context, _ *node.NodeContext) (node.NodeExecutionResult, error) {
	method := strings.ToLower(strings.TrimSpace(stringField(n.Action, "method")))
	if method == "" {
		method = "google"
	}
	if method != "google" {
		return node.NodeExecutionResult{}, fmt.Errorf("unsupported login method: %q", method)
	}

	logger.DevPrintf("[ChatGPT Login] Navigating to %s (method=%s)...\n", chatGPTLoginURL, method)
	if err := navigateAndFocus(actionCtx, chatGPTLoginURL); err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("navigation failed: %w", err)
	}

	state, err := waitForLoginOrPrompt(actionCtx)
	if err != nil {
		return node.NodeExecutionResult{}, err
	}
	if state.HasPromptInput {
		return jsonSuccessResult(map[string]any{
			"status": "already_logged_in",
			"method": method,
			"url":    state.URL,
		}), nil
	}

	return loginWithGoogle(actionCtx)
}

func loginWithGoogle(ctx context.Context) (node.NodeExecutionResult, error) {
	if err := waitAndClickContinueWithGoogle(ctx); err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("failed to click Continue with Google: %w", err)
	}

	accountChosen := false
	for {
		if err := ctx.Err(); err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("timed out waiting for Google login to complete: %w", err)
		}

		state, err := readPageState(ctx)
		if err == nil {
			if state.HasChallenge {
				return node.NodeExecutionResult{}, fmt.Errorf("ChatGPT login requires human verification challenge; complete it manually in Chrome and retry")
			}
			if state.HasPromptInput {
				return jsonSuccessResult(map[string]any{
					"status": "logged_in",
					"method": "google",
					"url":    state.URL,
				}), nil
			}
			if state.ErrorBanner != "" && isChatGPTURL(state.URL) {
				return node.NodeExecutionResult{}, fmt.Errorf("ChatGPT login error: %s", state.ErrorBanner)
			}

			if isGoogleAuthURL(state.URL) {
				if !accountChosen {
					if clicked, _ := trySelectFirstGoogleAccount(ctx); clicked {
						accountChosen = true
						_ = sleepCtx(ctx, 800*time.Millisecond)
						continue
					}
				}
				if hasEmailOrPass, _ := hasVisibleGoogleCredentialPrompt(ctx); hasEmailOrPass {
					return node.NodeExecutionResult{}, fmt.Errorf("Chrome profile is not signed in to Google; sign in to Google in the profile first")
				}
				_ = tryClickGoogleConsentContinue(ctx)
			}
		}

		if err := sleepCtx(ctx, pollInterval); err != nil {
			return node.NodeExecutionResult{}, err
		}
	}
}

func waitForLoginOrPrompt(ctx context.Context) (pageState, error) {
	for {
		if err := ctx.Err(); err != nil {
			return pageState{}, fmt.Errorf("timed out waiting for ChatGPT login page: %w", err)
		}
		state, err := readPageState(ctx)
		if err == nil {
			if state.HasChallenge {
				return pageState{}, fmt.Errorf("ChatGPT login page is gated by a human verification challenge; complete it manually in Chrome and retry")
			}
			if state.HasPromptInput {
				return state, nil
			}
			if hasGoogleBtn, _ := hasContinueWithGoogleButton(ctx); hasGoogleBtn || state.NeedsLogin {
				return state, nil
			}
		}
		if err := sleepCtx(ctx, pollInterval); err != nil {
			return pageState{}, err
		}
	}
}

func hasContinueWithGoogleButton(ctx context.Context) (bool, error) {
	var ok bool
	js := `(() => {
		const btns = Array.from(document.querySelectorAll('button, a'));
		return btns.some(b => {
			const text = (b.innerText || b.textContent || '').toLowerCase();
			return (text.includes('continue with google') || b.getAttribute('data-provider') === 'google') && b.offsetParent !== null;
		});
	})()`
	err := chromedp.Run(ctx, chromedp.Evaluate(js, &ok))
	return ok, err
}

func waitAndClickContinueWithGoogle(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		state, err := readPageState(ctx)
		if err == nil && state.HasChallenge {
			return fmt.Errorf("ChatGPT login page is gated by a human verification challenge; complete it manually in Chrome and retry")
		}

		if semNode, err := findNodeBySemantic(ctx, []string{"button"}, []string{"continue with google"}); err == nil {
			if err := clickSemantic(ctx, semNode); err == nil {
				return sleepCtx(ctx, 500*time.Millisecond)
			}
		}

		var clicked bool
		js := `(() => {
			const btns = Array.from(document.querySelectorAll('button, a'));
			const target = btns.find(b => {
				const text = (b.innerText || b.textContent || '').toLowerCase();
				return (text.includes('continue with google') || b.getAttribute('data-provider') === 'google') && b.offsetParent !== null;
			});
			if (!target) return false;
			target.click();
			return true;
		})()`
		if err := chromedp.Run(ctx, chromedp.Evaluate(js, &clicked)); err == nil && clicked {
			return sleepCtx(ctx, 500*time.Millisecond)
		}

		if err := sleepCtx(ctx, pollInterval); err != nil {
			return err
		}
	}
}

func isGoogleAuthURL(rawURL string) bool {
	lower := strings.ToLower(strings.TrimSpace(rawURL))
	return strings.Contains(lower, "accounts.google.com")
}

func trySelectFirstGoogleAccount(ctx context.Context) (bool, error) {
	js := `(() => {
		const items = Array.from(document.querySelectorAll('[data-identifier], [data-email]'));
		const visible = items.filter(el => el.offsetParent !== null);
		if (visible.length === 0) return false;
		visible[0].click();
		return true;
	})()`

	var clicked bool
	err := chromedp.Run(ctx, chromedp.Evaluate(js, &clicked))
	return clicked, err
}

func hasVisibleGoogleCredentialPrompt(ctx context.Context) (bool, error) {
	var ok bool
	js := `(() => {
		const el = document.querySelector('input[type="email"], input[type="password"]');
		return !!(el && el.offsetParent !== null);
	})()`
	err := chromedp.Run(ctx, chromedp.Evaluate(js, &ok))
	return ok, err
}

func tryClickGoogleConsentContinue(ctx context.Context) bool {
	if semNode, err := findNodeBySemantic(ctx, []string{"button"}, []string{"continue", "lanjutkan", "allow"}); err == nil {
		if err := clickSemantic(ctx, semNode); err == nil {
			return true
		}
	}
	return false
}
