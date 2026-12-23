package chatgpt

import (
	"context"
	"encoding/base64"
	"sync/atomic"
	"testing"
	"time"

	"ekken/internal/features/workflow/node"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/chromedp"
)

func TestLogoutConfirmsSignOutWithGuestComposer(t *testing.T) {
	tab, closeTab := chromedp.NewContext(context.Background())
	defer closeTab()
	ctx, cancel := context.WithTimeout(tab, 12*time.Second)
	defer cancel()
	if err := chromedp.Run(ctx); err != nil {
		t.Skipf("Chrome unavailable: %v", err)
	}

	page := base64.StdEncoding.EncodeToString([]byte(`<main>
		<button data-testid="login-button">Log in</button>
		<form><textarea id="prompt-textarea"></textarea></form>
	</main>`))
	var logoutRequests atomic.Int32
	chromedp.ListenTarget(ctx, func(event any) {
		if request, ok := event.(*fetch.EventRequestPaused); ok {
			go func() {
				execCtx := cdp.WithExecutor(ctx, chromedp.FromContext(ctx).Target)
				switch request.Request.URL {
				case chatGPTLogoutURL:
					logoutRequests.Add(1)
					_ = fetch.FulfillRequest(request.RequestID, 302).
						WithResponseHeaders([]*fetch.HeaderEntry{{Name: "Location", Value: chatGPTBaseURL}}).Do(execCtx)
				case chatGPTBaseURL:
					_ = fetch.FulfillRequest(request.RequestID, 200).
						WithResponseHeaders([]*fetch.HeaderEntry{{Name: "Content-Type", Value: "text/html; charset=utf-8"}}).
						WithBody(page).Do(execCtx)
				default:
					_ = fetch.FulfillRequest(request.RequestID, 404).Do(execCtx)
				}
			}()
		}
	})
	if err := chromedp.Run(ctx, fetch.Enable()); err != nil {
		t.Fatal(err)
	}

	action := ChatGPTNode{Action: node.Action{Type: "logout"}}
	workflow := &node.NodeContext{Context: ctx, Metadata: map[string]any{"browser_ctx": tab}}
	for _, want := range []string{"logged_out", "already_logged_out"} {
		result, err := action.Execute(workflow)
		if err != nil {
			t.Fatal(err)
		}
		payload := result.Response.(map[string]any)
		if result.Handle != "success" || payload["status"] != want || payload["url"] != chatGPTBaseURL {
			t.Fatalf("logout response = %+v, want %q at %s", result, want, chatGPTBaseURL)
		}
	}
	if got := logoutRequests.Load(); got != 1 {
		t.Fatalf("expected one direct logout request, got %d", got)
	}

}
