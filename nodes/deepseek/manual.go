package deepseek

import (
	"context"
	"fmt"
	"strconv"

	"github.com/chromedp/chromedp"
)

const passwordInputSelector = `input[type="password"], input[autocomplete="current-password"], input[name="password"]`

type manualLogin struct {
	identifier string
	password   string
	submitted  bool
}

func (m *manualLogin) advance(ctx context.Context) error {
	if m.identifier == "" || m.password == "" {
		return fmt.Errorf("DeepSeek Manual login requires a phone number or email address and a password")
	}
	var state string
	script := advanceManualLoginScript + "(" + strconv.Quote(m.identifier) + ", " + strconv.Quote(m.password) + ", " + strconv.FormatBool(m.submitted) + ")"
	if err := chromedp.Run(ctx, chromedp.Evaluate(script, &state)); err != nil {
		return ctx.Err()
	}
	switch state {
	case "submitted":
		m.submitted = true
	case "rejected":
		return fmt.Errorf("DeepSeek rejected the login form. Check the phone number or email address and password")
	}
	return nil
}

const advanceManualLoginScript = `((identifier, password, submitted) => {
	if (location.origin !== 'https://chat.deepseek.com' || !/^\/(?:sign_in|sign-in|login)\/?$/i.test(location.pathname)) return '';
	const visible = el => el.getClientRects().length > 0 && getComputedStyle(el).visibility === 'visible';
	const enabled = el => visible(el) && !el.matches(':disabled') && !el.readOnly && el.getAttribute('aria-disabled') !== 'true';
	const secret = [...document.querySelectorAll('` + passwordInputSelector + `')].find(visible);
	if (!secret) return '';
	const form = secret.form;
	const scope = form || document;
	const inputs = [...scope.querySelectorAll('input')].filter(el => el !== secret && /^(text|email|tel)$/.test(el.type) && enabled(el));
	const account = inputs.find(el => el.matches('[type="email"], [type="tel"], [autocomplete="username"], [name="email"], [name="phone"], [placeholder*="email" i], [placeholder*="phone" i]')) ||
		(inputs.length === 1 ? inputs[0] : undefined);
	if (!account || !enabled(secret)) return '';

	if (submitted) {
		const rejected = [account, secret].some(el => el.getAttribute('aria-invalid') === 'true') ||
			[...document.querySelectorAll('.ds-toast--error, [role="alert"]')].some(el => visible(el) && el.innerText.trim() &&
				(el.matches('.ds-toast--error') || form?.contains(el)));
		return rejected ? 'rejected' : '';
	}

	if (account.value !== identifier || secret.value !== password) {
		const setValue = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set;
		for (const [field, value] of [[account, identifier], [secret, password]]) {
			if (field.value === value) continue;
			setValue.call(field, value);
			field.dispatchEvent(new Event('input', { bubbles: true }));
		}
		return '';
	}

	const buttons = [...scope.querySelectorAll('button, input[type="submit"], [role="button"], .ds-button')].filter(visible);
	const defaultSubmits = form ? buttons.filter(el => el.type === 'submit') : [];
	const submit = buttons.find(el => el.matches('[type="submit"]')) ||
		buttons.find(el => /^(log\s*in|sign\s*in|masuk|登录)$/i.test((el.getAttribute('aria-label') || el.innerText || '').trim())) ||
		buttons.find(el => el.matches('.ds-button--primary')) ||
		(defaultSubmits.length === 1 ? defaultSubmits[0] : undefined);
	if (!submit || !enabled(submit)) return '';
	submit.click();
	return 'submitted';
})`
