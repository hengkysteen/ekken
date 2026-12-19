package gmail

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
	"ekken/internal/logger"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// login handles Gmail authentication using Semantic AXTree.
// Retains all the complex state machine routing from the original implementation
// while using Accessibility Tree (AXTree) heuristics for inputs and buttons.
func (n *GmailNode) login(navCtx context.Context, ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	emailRaw, _ := node.FieldValue(n.Action, "email").(string)
	passwordRaw, _ := node.FieldValue(n.Action, "password").(string)
	email := strings.TrimSpace(node.ParseTemplate(emailRaw, ctx.Variables))
	password := node.ParseTemplate(passwordRaw, ctx.Variables)

	if email == "" || password == "" {
		return node.NodeExecutionResult{}, fmt.Errorf("email and password are required")
	}

	logger.DevPrintf("[Gmail Semantic Login] Account: %s (Timeout: %v)\n", email, n.getTimeout())
	logger.DevPrintf("[Gmail Semantic Login] Navigating to https://gmail.com...\n")

	if err := chromedp.Run(navCtx,
		chromedp.ActionFunc(func(ctx context.Context) error {
			_ = page.BringToFront().Do(ctx)
			_ = emulation.SetFocusEmulationEnabled(true).Do(ctx)
			return nil
		}),
		chromedp.Navigate("https://gmail.com"),
	); err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("navigation failed: %w", err)
	}

	// Wait for initial redirect from gmail.com to settle
	logger.DevPrintf("[Gmail Semantic Login] Detecting page state via URL...\n")
	currentURL, err := waitInitialRedirect(navCtx)
	if err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("failed to read URL: %w", err)
	}
	logger.DevPrintf("[Gmail Semantic Login] URL Detected: %s\n", currentURL)

	// ================================================================
	// STATE 1: Already logged in
	// ================================================================
	if isGmailInboxURL(currentURL) {
		logger.DevPrintf("[Gmail Semantic Login] State 1: Already logged in (Inbox) detected.\n")
		return gmailSuccessResult("already_logged_in", email), nil
	}

	// ================================================================
	// STATE 2: Marketing / Workspace landing page → redirect to sign-in
	// ================================================================
	if !isGoogleAccountsURL(currentURL) {
		logger.DevPrintf("[Gmail Semantic Login] State 2: Landing page (%s) detected, navigating to Sign in...\n", currentURL)

		signInURL := "https://accounts.google.com/AccountChooser/signinchooser?service=mail&continue=https%3A%2F%2Fmail.google.com%2Fmail%2F&flowName=GlifWebSignIn&flowEntry=AccountChooser"
		logger.DevPrintf("[Gmail Semantic Login] Navigating to: %s\n", signInURL)

		if err := chromedp.Run(navCtx, chromedp.Navigate(signInURL)); err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("failed to navigate to Sign in: %w", err)
		}

		if err := sleepCtx(navCtx, 2*time.Second); err != nil {
			return node.NodeExecutionResult{}, err
		}
		var newURL string
		_ = chromedp.Run(navCtx, chromedp.Location(&newURL))
		logger.DevPrintf("[Gmail Semantic Login] URL after navigation: %s\n", newURL)
		currentURL = newURL

		if isGmailInboxURL(currentURL) {
			logger.DevPrintf("[Gmail Semantic Login] State 1: Already logged in (Inbox) detected.\n")
			return gmailSuccessResult("already_logged_in", email), nil
		}

		if !isGoogleAccountsURL(currentURL) {
			return node.NodeExecutionResult{}, fmt.Errorf("after navigating to Sign in, redirected to %s", currentURL)
		}
	}

	// ================================================================
	// STATE 3: Account Chooser
	// ================================================================
	accountSelected := false
	if strings.Contains(strings.ToLower(currentURL), "accountchooser") {
		logger.DevPrintf("[Gmail Semantic Login] State 3: Account Chooser detected. Searching for account: %s\n", email)

		_ = chromedp.Run(navCtx, chromedp.WaitReady("body"))

		selectors := []string{
			fmt.Sprintf(`[data-identifier="%s"]`, email),
			fmt.Sprintf(`[data-email="%s"]`, email),
		}

		clicked := false
		for _, sel := range selectors {
			clickCtx, clickCancel := context.WithTimeout(navCtx, 2*time.Second)
			err := chromedp.Run(clickCtx, chromedp.Click(sel, chromedp.ByQuery))
			clickCancel()
			if err == nil {
				clicked = true
				logger.DevPrintf("[Gmail Semantic Login] Successfully clicked account via selector.\n")
				break
			}
		}

		if !clicked {
			logger.DevPrintf("[Gmail Semantic Login] Selector failed, searching text via JS...\n")
			js := fmt.Sprintf(`
				(function() {
					var target = %s.toLowerCase();
					var els = document.querySelectorAll('li, div[role="link"], div[tabindex]');
					for (var i = 0; i < els.length; i++) {
						if (els[i].textContent && els[i].textContent.toLowerCase().indexOf(target) >= 0) {
							els[i].click();
							return true;
						}
					}
					return false;
				})()
			`, strconv.Quote(email))
			var ok bool
			_ = chromedp.Run(navCtx, chromedp.Evaluate(js, &ok))
			if ok {
				logger.DevPrintf("[Gmail Semantic Login] Successfully clicked account via JS text search.\n")
				clicked = true
			}
		}

		if clicked {
			logger.DevPrintf("[Gmail Semantic Login] Waiting for redirect after selecting account...\n")
			afterURL, err := waitLeftAccountChooser(navCtx, 20)
			if err != nil {
				return node.NodeExecutionResult{}, err
			}
			logger.DevPrintf("[Gmail Semantic Login] URL after account chooser: %s\n", afterURL)

			if isGmailInboxURL(afterURL) {
				logger.DevPrintf("[Gmail Semantic Login] Directly entered Inbox after selecting account.\n")
				return gmailSuccessResult("logged_in", email), nil
			}

			logger.DevPrintf("[Gmail Semantic Login] Password required after selecting account.\n")
			accountSelected = true
			currentURL = afterURL
		} else {
			// Target account is not in the list — click "Use another account" to proceed to State 4
			logger.DevPrintf("[Gmail Semantic Login] Account %s not listed, trying 'Use another account'...\n", email)
			jsUseAnother := `
				(function() {
					var keywords = ["use another account", "gunakan akun lain", "add account", "tambah akun", "autre compte", "otra cuenta", "anderes konto"];
					var els = document.querySelectorAll('li, div[role="link"], div[role="button"], button, div[tabindex]');
					for (var i = 0; i < els.length; i++) {
						var text = (els[i].innerText || els[i].textContent || '').toLowerCase().trim();
						for (var j = 0; j < keywords.length; j++) {
							if (text.indexOf(keywords[j]) >= 0) {
								els[i].click();
								return true;
							}
						}
					}
					return false;
				})()
			`
			var useAnotherClicked bool
			_ = chromedp.Run(navCtx, chromedp.Evaluate(jsUseAnother, &useAnotherClicked))
			if !useAnotherClicked {
				return node.NodeExecutionResult{}, fmt.Errorf("account %s not found on account chooser page", email)
			}

			afterURL, err := waitLeftAccountChooser(navCtx, 20)
			if err != nil {
				return node.NodeExecutionResult{}, err
			}
			logger.DevPrintf("[Gmail Semantic Login] URL after 'Use another account': %s\n", afterURL)
			currentURL = afterURL
		}
	}

	// ================================================================
	// STATE 4: Fresh Sign-in
	// ================================================================
	lowerURL := strings.ToLower(currentURL)
	if !accountSelected &&
		isGoogleAccountsURL(currentURL) &&
		!strings.Contains(lowerURL, "accountchooser") &&
		!strings.Contains(lowerURL, "/challenge/") {
		logger.DevPrintf("[Gmail Semantic Login] State 4: Fresh Signin. Using semantic input...\n")

		var emailNode *SemanticNode
		var err error

		if err := sleepCtx(navCtx, 1*time.Second); err != nil {
			return node.NodeExecutionResult{}, err
		}

		emailKeywords := []string{"email", "phone", "ponsel", "surel", "telefon", "телефон"}
		emailRoles := []string{"textbox", "combobox"}
		for i := 0; i < 5; i++ {
			emailNode, err = findNodeBySemantic(navCtx, emailRoles, emailKeywords)
			if err == nil {
				break
			}
			if sleepErr := sleepCtx(navCtx, 500*time.Millisecond); sleepErr != nil {
				return node.NodeExecutionResult{}, sleepErr
			}
		}

		if err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("failed to find semantic email field: %w", err)
		}

		if err := typeSemantic(navCtx, emailNode, email); err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("failed to type semantic email: %w", err)
		}

		logger.DevPrintf("[Gmail Semantic Login] Clicking Next...\n")
		nextKeywords := []string{"next", "berikutnya", "lanjut", "weiter", "siguiente", "suivant", "далее", "次に"}
		nextBtn, err := findNodeBySemantic(navCtx, []string{"button"}, nextKeywords)
		if err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("failed to find semantic next button: %w", err)
		}
		if err := clickSemantic(navCtx, nextBtn); err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("failed to click semantic next: %w", err)
		}
	}

	// ================================================================
	// STATE 5: Password entry
	// ================================================================
	logger.DevPrintf("[Gmail Semantic Login] State 5: Waiting for password field...\n")
	var passNode *SemanticNode
	passKeywords := []string{"password", "sandi", "mot de passe", "contraseña", "passwort", "пароль", "パスワード", "enter your password"}
	passRoles := []string{"textbox", "textfield", "combobox"}

	for i := 0; i < 20; i++ {
		passNode, _ = findNodeBySemantic(navCtx, passRoles, passKeywords)
		if passNode != nil {
			break
		}
		if err := sleepCtx(navCtx, 500*time.Millisecond); err != nil {
			return node.NodeExecutionResult{}, err
		}
	}

	if passNode == nil {
		var stalledURL string
		_ = chromedp.Run(navCtx, chromedp.Location(&stalledURL))
		return node.NodeExecutionResult{}, fmt.Errorf("semantic password field did not appear (possibly 2FA/Passkey/CAPTCHA/Wrong Email, URL: %s)", stalledURL)
	}

	if err := sleepCtx(navCtx, 500*time.Millisecond); err != nil {
		return node.NodeExecutionResult{}, err
	}

	logger.DevPrintf("[Gmail Semantic Login] Inputting password...\n")
	if err := typeSemantic(navCtx, passNode, password); err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("failed to type semantic password: %w", err)
	}

	logger.DevPrintf("[Gmail Semantic Login] Clicking Final Next...\n")
	nextKeywords := []string{"next", "berikutnya", "lanjut", "weiter", "siguiente", "suivant", "далее", "次に"}
	nextBtn, err := findNodeBySemantic(navCtx, []string{"button"}, nextKeywords)
	if err != nil {
		nextBtn, err = findNodeBySemantic(navCtx, []string{"button"}, []string{"login", "masuk", "anmelden", "iniciar", "connexion"})
	}
	clickedNext := false
	if err == nil {
		if clickErr := clickSemantic(navCtx, nextBtn); clickErr == nil {
			clickedNext = true
		}
	}
	if !clickedNext {
		logger.DevPrintf("[Gmail Semantic Login] Semantic next failed, trying form submit fallback...\n")
		_ = chromedp.Run(navCtx, chromedp.Evaluate(`(function(){var f=document.querySelector('form'); if (f) f.submit();})()`, nil))
	}

	// ================================================================
	// STATE 6: Verification
	// ================================================================
	logger.DevPrintf("[Gmail Semantic Login] State 6: Waiting for redirect to Gmail Inbox...\n")
	var finalURL string
	for i := 0; i < 20; i++ {
		if ctxErr := navCtx.Err(); ctxErr != nil {
			return node.NodeExecutionResult{}, ctxErr
		}

		_ = chromedp.Run(navCtx, chromedp.Location(&finalURL))
		if isGmailInboxURL(finalURL) {
			break
		}
		if isBenignInterstitialURL(finalURL) || isChallengeURL(finalURL) {
			break
		}
		if err := sleepCtx(navCtx, 500*time.Millisecond); err != nil {
			return node.NodeExecutionResult{}, err
		}
	}

	logger.DevPrintf("[Gmail Semantic Login] URL after initial wait: %s\n", finalURL)

	// Interstitial & Speedbump Handler (only for benign prompts; leave /challenge/ pages untouched for HITL/manual)
	if !isGmailInboxURL(finalURL) && isBenignInterstitialURL(finalURL) {
		logger.DevPrintf("[Gmail Semantic Login] Benign interstitial detected. Attempting safe skip...\n")
		if err := sleepCtx(navCtx, 2*time.Second); err != nil {
			return node.NodeExecutionResult{}, err
		}
		_ = chromedp.Run(navCtx, chromedp.Location(&finalURL))

		if !isGmailInboxURL(finalURL) && isBenignInterstitialURL(finalURL) {
			jsBypass := `
				(function() {
					let bypassText = ["not now", "skip", "no thanks", "lain kali", "lewati", "nanti", "tidak, terima kasih", "tidak perlu"];
					let els = document.querySelectorAll('div[role="button"], button, a');
					for (let i = 0; i < els.length; i++) {
						let text = (els[i].innerText || els[i].textContent || '').toLowerCase().trim();
						for (let j = 0; j < bypassText.length; j++) {
							if (text === bypassText[j] || text.indexOf(bypassText[j]) !== -1) {
								els[i].click();
								return true;
							}
						}
					}
					return false;
				})();
			`
			var clicked bool
			_ = chromedp.Run(navCtx, chromedp.Evaluate(jsBypass, &clicked))

			if clicked {
				logger.DevPrintf("[Gmail Semantic Login] Clicked an interstitial skip button. Waiting for redirect...\n")
				if err := sleepCtx(navCtx, 3*time.Second); err != nil {
					return node.NodeExecutionResult{}, err
				}
			} else {
				logger.DevPrintf("[Gmail Semantic Login] No skip button found. Attempting direct navigation to Inbox...\n")
				_ = chromedp.Run(navCtx, chromedp.Navigate("https://mail.google.com"))
				if err := sleepCtx(navCtx, 3*time.Second); err != nil {
					return node.NodeExecutionResult{}, err
				}
			}

			for range 10 {
				_ = chromedp.Run(navCtx, chromedp.Location(&finalURL))
				if isGmailInboxURL(finalURL) {
					break
				}
				if err := sleepCtx(navCtx, 500*time.Millisecond); err != nil {
					return node.NodeExecutionResult{}, err
				}
			}
		}
	}

	if isGmailInboxURL(finalURL) {
		logger.DevPrintf("[Gmail Semantic Login] Login SUCCESS (URL detected).\n")
		return gmailSuccessResult("logged_in", email), nil
	}

	lowerFinal := strings.ToLower(finalURL)
	if strings.Contains(lowerFinal, "captcha") {
		return node.NodeExecutionResult{}, fmt.Errorf("login failed: CAPTCHA required, please complete manually in browser (URL: %s)", finalURL)
	}
	if strings.Contains(lowerFinal, "two_step_verification") || strings.Contains(lowerFinal, "2fa") {
		return node.NodeExecutionResult{}, fmt.Errorf("login failed: account requires 2-step verification (URL: %s)", finalURL)
	}
	if strings.Contains(lowerFinal, "speedbump") || strings.Contains(lowerFinal, "challenge") {
		return node.NodeExecutionResult{}, fmt.Errorf("login failed: wrong password or requires additional verification (URL: %s)", finalURL)
	}
	return node.NodeExecutionResult{}, fmt.Errorf("login failed: no redirect to mail.google.com (URL: %s)", finalURL)
}

func gmailSuccessResult(status, email string) node.NodeExecutionResult {
	return node.NodeExecutionResult{
		Handle:   "success",
		Response: map[string]any{"status": status, "email": email},
		Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	}
}

func isGmailInboxURL(raw string) bool {
	return strings.HasPrefix(strings.ToLower(raw), "https://mail.google.com")
}

func isGoogleAccountsURL(raw string) bool {
	return strings.HasPrefix(strings.ToLower(raw), "https://accounts.google.com")
}

func isBenignInterstitialURL(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.Contains(lower, "gds.google.com") ||
		strings.Contains(lower, "myaccount.google.com") ||
		strings.Contains(lower, "speedbump")
}

func isChallengeURL(raw string) bool {
	lower := strings.ToLower(raw)
	return strings.Contains(lower, "challenge") && !strings.Contains(lower, "challenge/pwd")
}

func waitInitialRedirect(ctx context.Context) (string, error) {
	var currentURL string
	for range 12 {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if err := chromedp.Run(ctx, chromedp.Location(&currentURL)); err == nil && currentURL != "" {
			lower := strings.ToLower(currentURL)
			if !strings.HasPrefix(lower, "https://gmail.com") &&
				!strings.HasPrefix(lower, "http://gmail.com") &&
				!strings.HasPrefix(lower, "https://www.gmail.com") &&
				lower != "about:blank" {
				return currentURL, nil
			}
		}
		if err := sleepCtx(ctx, 500*time.Millisecond); err != nil {
			return "", err
		}
	}
	if currentURL == "" {
		if err := chromedp.Run(ctx, chromedp.Location(&currentURL)); err != nil {
			return "", err
		}
	}
	return currentURL, nil
}

func waitLeftAccountChooser(ctx context.Context, maxChecks int) (string, error) {
	var afterURL string
	for range maxChecks {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		_ = chromedp.Run(ctx, chromedp.Location(&afterURL))
		if afterURL != "" && !strings.Contains(strings.ToLower(afterURL), "accountchooser") {
			return afterURL, nil
		}
		if err := sleepCtx(ctx, 500*time.Millisecond); err != nil {
			return "", err
		}
	}
	return afterURL, nil
}
