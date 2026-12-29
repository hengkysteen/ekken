package deepseek

import (
	"context"
	"net/url"
	"strconv"

	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

type googleLogin struct {
	email                string
	sawChooser, selected bool
	continued            bool
	popup                context.Context
	popupID              target.ID
	closePopup           context.CancelFunc
}

func (g *googleLogin) close() {
	if g.closePopup != nil {
		g.closePopup()
	}
}

func (g *googleLogin) check(ctx context.Context, currentURL string) {
	googleCtx := ctx
	if !isGoogleAccountsURL(currentURL) {
		targets, err := chromedp.Targets(ctx)
		if err != nil {
			return
		}
		opener := chromedp.FromContext(ctx).Target.TargetID
		var popupID target.ID
		for _, tab := range targets {
			if tab.Type == "page" && tab.OpenerID == opener && isGoogleAccountsURL(tab.URL) {
				popupID = tab.TargetID
				break
			}
		}
		if popupID == "" {
			return
		}
		if g.popupID != popupID {
			g.close()
			g.popup, g.closePopup = chromedp.NewContext(ctx, chromedp.WithTargetID(popupID))
			g.popupID = popupID
		}
		googleCtx = g.popup
	}

	var state struct{ Chooser, Selected, Continued bool }
	script := advanceGoogleLoginScript + "(" + strconv.Quote(g.email) + ", " + strconv.FormatBool(g.selected) + ")"
	if err := chromedp.Run(googleCtx, chromedp.Evaluate(script, &state)); err == nil {
		g.sawChooser = g.sawChooser || state.Chooser
		g.selected = g.selected || state.Selected
		g.continued = state.Continued
	}
}

func isGoogleAccountsURL(raw string) bool {
	parsed, err := url.Parse(raw)
	return err == nil && parsed.Scheme == "https" && parsed.Host == "accounts.google.com" && parsed.User == nil
}

const advanceGoogleLoginScript = `((email, selected) => {
	const state = {};
	if (location.origin !== 'https://accounts.google.com') return state;
	const visible = el => el.getClientRects().length > 0 && getComputedStyle(el).visibility === 'visible';
	const enabled = el => visible(el) && !el.disabled && el.getAttribute('aria-disabled') !== 'true';
	const matches = value => value?.trim().toLowerCase() === email.toLowerCase();
	const confirmationPath = /^(?:\/v\d+)?\/(?:signin\/oauth\/(?:id|consent)|o\/oauth2\/(?:v2\/)?auth)\/?$/i.test(location.pathname);
	if (confirmationPath) {
		const panel = document.querySelector('main, [role="main"]') || document.body;
		if ([...panel.querySelectorAll('input:not([type="submit"]):not([type="button"])')].some(visible)) return state;
		const buttons = [...panel.querySelectorAll('button, [role="button"], input[type="submit"]')].filter(visible);
		const accountEmails = el => [el.innerText, el.getAttribute('aria-label')].join(' ')
			.match(/[\w.+-]+@[\w.-]+\.[a-z]{2,}/gi) || [];
		if (email) {
			const accounts = buttons.flatMap(accountEmails);
			if (accounts.length ? !accounts.every(matches) : !selected) return state;
		}
		const actions = buttons.filter(el => !el.closest('[aria-haspopup]') && !accountEmails(el).length);
		const submits = actions.filter(el => el.matches('[type="submit"], #submit_approve_access'));
		let next;
		if (submits.length === 1) {
			next = submits[0];
		} else if (submits.length === 0 && actions.length === 2) {
			// Google groups the cancellation and primary action in that DOM order, including in RTL layouts.
			next = actions[1];
		}
		if (next && enabled(next)) {
			next.click();
			state.Continued = true;
		}
		return state;
	}

	state.Chooser = /\/(accountchooser|signinchooser|oauthchooseaccount)/i.test(location.pathname);
	if (!state.Chooser || !email || selected) return state;
	for (const account of document.querySelectorAll('[data-identifier], [data-email]')) {
		if (!matches(account.getAttribute('data-identifier')) && !matches(account.getAttribute('data-email'))) continue;
		const control = account.closest('button, a, [role="button"], [role="link"], [tabindex]') || account;
		if (!enabled(control)) continue;
		control.click();
		state.Selected = true;
		break;
	}
	return state;
})`
