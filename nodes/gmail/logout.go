package gmail

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
	"ekken/internal/logger"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

const (
	gmailLogoutURL  = "https://mail.google.com/mail/logout?hl=en"
	googleLogoutURL = "https://accounts.google.com/Logout"
)

func (n *GmailNode) logout(navCtx context.Context) (node.NodeExecutionResult, error) {
	clearCookies, _ := node.FieldValue(n.Action, "clear_cookies").(bool)

	logger.DevPrintf("[Gmail Logout] Navigating to %s (clear_cookies=%v)...\n", gmailLogoutURL, clearCookies)
	if err := chromedp.Run(navCtx,
		chromedp.ActionFunc(func(c context.Context) error {
			_ = page.BringToFront().Do(c)
			return nil
		}),
		chromedp.Navigate(gmailLogoutURL),
	); err != nil {
		return node.NodeExecutionResult{}, fmt.Errorf("logout navigation failed: %w", err)
	}

	finalURL, err := waitLeftGmailInbox(navCtx, 15)
	if err != nil {
		return node.NodeExecutionResult{}, err
	}

	// Fallback: if still on mail.google.com (e.g. multi-account session), hit accounts.google.com/Logout
	if strings.HasPrefix(finalURL, "https://mail.google.com") {
		logger.DevPrintf("[Gmail Logout] Still on mail.google.com (%s), trying %s...\n", finalURL, googleLogoutURL)
		if err := chromedp.Run(navCtx, chromedp.Navigate(googleLogoutURL)); err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("fallback logout navigation failed: %w", err)
		}
		finalURL, err = waitLeftGmailInbox(navCtx, 15)
		if err != nil {
			return node.NodeExecutionResult{}, err
		}
	}

	if clearCookies {
		logger.DevPrintf("[Gmail Logout] Clearing browser cookies...\n")
		if err := chromedp.Run(navCtx, chromedp.ActionFunc(func(c context.Context) error {
			return network.ClearBrowserCookies().Do(c)
		})); err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("failed to clear browser cookies: %w", err)
		}
	}

	if strings.HasPrefix(finalURL, "https://mail.google.com") && !clearCookies {
		return node.NodeExecutionResult{}, fmt.Errorf("logout failed: still on %s", finalURL)
	}

	logger.DevPrintf("[Gmail Logout] Logout SUCCESS (URL: %s)\n", finalURL)
	return node.NodeExecutionResult{
		Handle: "success",
		Response: map[string]any{
			"status":          "logged_out",
			"url":             finalURL,
			"cookies_cleared": clearCookies,
		},
		Type: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	}, nil
}

func waitLeftGmailInbox(ctx context.Context, maxChecks int) (string, error) {
	var currentURL string
	for range maxChecks {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		_ = chromedp.Run(ctx, chromedp.Location(&currentURL))
		if currentURL != "" && !strings.HasPrefix(currentURL, "https://mail.google.com") {
			return currentURL, nil
		}
		if err := sleepCtx(ctx, 500*time.Millisecond); err != nil {
			return "", err
		}
	}
	return currentURL, nil
}
