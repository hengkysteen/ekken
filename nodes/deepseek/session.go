package deepseek

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

const deepSeekURL = "https://chat.deepseek.com/"

type sessionPage struct {
	URL         string
	Challenge   bool
	SignedIn    bool
	SignedOut   bool
	HasComposer bool
	Point       *struct{ X, Y float64 }
}

func openDeepSeek(ctx context.Context, target string) error {
	var current string
	if err := chromedp.Run(ctx, chromedp.Location(&current)); err != nil {
		return err
	}
	if err := chromedp.Run(ctx, page.BringToFront()); err != nil {
		return err
	}
	if (current == target && target != deepSeekURL) || (target == "" && isDeepSeekURL(current)) {
		return nil
	}
	if target == "" {
		target = deepSeekURL
	}
	return chromedp.Run(ctx, chromedp.Navigate(target))
}

func isDeepSeekURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Scheme == "https" && parsed.Host == "chat.deepseek.com" && parsed.User == nil
}

func (n *DeepSeekNode) runLogin(ctx context.Context, variables map[string]any, method string) (map[string]any, error) {
	if err := openDeepSeek(ctx, ""); err != nil {
		return nil, fmt.Errorf("open DeepSeek Web: %w", err)
	}
	status, currentURL, err := n.login(ctx, variables, method)
	if err != nil {
		return nil, err
	}
	return map[string]any{"status": status, "url": currentURL}, nil
}

func (n *DeepSeekNode) login(ctx context.Context, variables map[string]any, method string) (string, string, error) {
	sawSignIn, startedGoogle := false, false
	googleEmail, _ := node.FieldValue(n.Action, "google_email").(string)
	google := googleLogin{email: strings.TrimSpace(node.ParseTemplate(googleEmail, variables))}
	defer google.close()
	identifier, _ := node.FieldValue(n.Action, "email").(string)
	password, _ := node.FieldValue(n.Action, "password").(string)
	manual := manualLogin{
		identifier: strings.TrimSpace(node.ParseTemplate(identifier, variables)),
		password:   node.ParseTemplate(password, variables),
	}
	status, currentURL, err := waitForLogin(ctx, func(state sessionPage) (string, error) {
		if state.SignedIn || state.HasComposer {
			if sawSignIn {
				return "logged_in", nil
			}
			return "already_logged_in", nil
		}
		if startedGoogle && !google.continued {
			google.check(ctx, state.URL)
		}
		if !state.SignedOut {
			return "", nil
		}
		sawSignIn = true
		if method == "manual" {
			return "", manual.advance(ctx)
		}
		if !startedGoogle {
			clicked, err := clickGoogleLogin(ctx)
			startedGoogle = clicked
			return "", err
		}
		return "", nil
	})
	if errors.Is(err, context.DeadlineExceeded) && google.sawChooser && !google.selected && !google.continued {
		return "", "", fmt.Errorf("Google account selection did not complete: choose an account in Chrome or check the Google Account Email field: %w", err)
	}
	return status, currentURL, err
}

func waitForLogin(ctx context.Context, check func(sessionPage) (string, error)) (string, string, error) {
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		state, err := readSessionPage(ctx, false)
		if err == nil && !state.Challenge {
			status, err := check(state)
			if err != nil || status != "" {
				return status, state.URL, err
			}
		}
		select {
		case <-ctx.Done():
			return "", "", fmt.Errorf("could not confirm DeepSeek login in Chrome: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func clickGoogleLogin(ctx context.Context) (bool, error) {
	state, err := readSessionPage(ctx, true)
	if err != nil || state.Point == nil {
		// Navigation can replace the document between the state check and click.
		return false, ctx.Err()
	}
	err = chromedp.Run(ctx, chromedp.MouseClickXY(state.Point.X, state.Point.Y))
	return err == nil, err
}

func readSessionPage(ctx context.Context, locateGoogleButton bool) (sessionPage, error) {
	const script = `(locateGoogleButton) => {
		const trusted = location.origin === 'https://chat.deepseek.com';
		const challenge = /just a moment|verify you are human/i.test(document.title) ||
			!!document.querySelector('iframe[src*="challenges.cloudflare.com"]');
		const visible = el => el.getClientRects().length > 0 && getComputedStyle(el).visibility === 'visible';
		const label = el => (el.getAttribute('aria-label') || el.getAttribute('title') || el.innerText || '').trim();
		const controls = [...document.querySelectorAll('button, a, [role="button"], [role="menuitem"], [aria-haspopup], .ds-dropdown-trigger')];
		const find = pattern => controls.find(el =>
			visible(el) && !el.disabled && el.getAttribute('aria-disabled') !== 'true' && pattern.test(label(el)));
		const result = { URL: location.href, Challenge: challenge };
		if (!trusted || challenge) return result;

		const loginPath = /^\/(?:sign_in|sign-in|login)\/?$/i.test(location.pathname);
		const googleLabel = /^(?:log ?in|sign in|continue) with google$/i;
		const logoutLabel = /^(?:log ?out|sign out|keluar|退出登录)$/i;
		const google = loginPath && (find(googleLabel) || [...document.querySelectorAll('span, div')].find(el =>
			visible(el) && googleLabel.test(label(el)) && getComputedStyle(el).cursor === 'pointer'));
		const profile = find(/^(?:my profile|profile|profil saya|我的|个人资料)$/i);
		const dialog = [...document.querySelectorAll('dialog, [role="dialog"], [role="alertdialog"], .ds-modal')].find(visible);
		const logout = dialog ? null : find(logoutLabel);
		const loginForm = [...document.querySelectorAll('` + passwordInputSelector + `')].some(visible) || !!google;
		result.SignedIn = !loginPath && !!(profile || logout);
		result.SignedOut = loginPath && loginForm;
		result.HasComposer = !loginPath && !loginForm && !!(` + findComposerScript + `);

		if (locateGoogleButton && result.SignedOut && google) {
			const consent = [...document.querySelectorAll('input[type="checkbox"], [role="checkbox"]')].some(el =>
				visible(el) && !el.checked && el.getAttribute('aria-checked') !== 'true' &&
				/terms|privacy policy/i.test(el.closest('label')?.innerText || el.parentElement?.innerText || ''));
			if (consent) return result;
			google.scrollIntoView({block: 'nearest', inline: 'nearest'});
			const box = google.getBoundingClientRect();
			const x = box.left + box.width / 2;
			const y = box.top + box.height / 2;
			if (google.contains(document.elementFromPoint(x, y))) result.Point = {X: x, Y: y};
		}
		return result;
	}`
	var state sessionPage
	err := chromedp.Run(ctx, chromedp.Evaluate("("+script+")("+strconv.FormatBool(locateGoogleButton)+")", &state))
	return state, err
}
