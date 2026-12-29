package deepseek

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ekken/internal/features/workflow/node"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/chromedp"
)

func TestDeepSeekActions(t *testing.T) {
	spec, ok := node.GlobalRegistry.GetSpec("chromedp_deepseek")
	if !ok || spec.DefaultAction != "send_prompt" || len(spec.DependsOn) != 1 ||
		spec.DependsOn[0] != (node.DependsOn{Node: "google_chrome", Action: "launch"}) {
		t.Fatalf("unexpected DeepSeek catalog entry: %+v", spec)
	}
	if len(spec.Actions) != 2 || spec.Actions[0].Type != "login" || spec.Actions[1].Type != "send_prompt" {
		t.Fatalf("unexpected DeepSeek actions: %+v", spec.Actions)
	}
	removed := &DeepSeekNode{Action: node.Action{Type: "logout"}}
	if _, err := removed.Execute(nil); err == nil || !strings.Contains(err.Error(), `unknown DeepSeek action "logout"`) {
		t.Fatalf("expected the removed action to be rejected before opening Chrome, got %v", err)
	}
}

func TestDeepSeekSession(t *testing.T) {
	const signInURL = deepSeekURL + "sign_in"
	const signInPage = `<input placeholder="Phone number / email address"><input type="password">
		<div style="cursor:pointer; display:inline-block" onclick="location.href='/'">Log in with Google</div>`
	const chatPage = `<aside><button>My Profile</button></aside>`
	nodeContext := fixtureBrowser(t, signInURL, map[string]string{signInURL: signInPage, deepSeekURL: chatPage})
	action := &DeepSeekNode{Action: node.Action{Type: "login"}}
	for _, status := range []string{"logged_in", "already_logged_in"} {
		result, err := action.Execute(nodeContext)
		if err != nil {
			t.Fatal(err)
		}
		payload, ok := result.Response.(map[string]any)
		if !ok || result.Handle != "success" || result.Type == nil || result.Type.Mime != "application/json" ||
			payload["status"] != status || payload["url"] != deepSeekURL {
			t.Fatalf("got %+v, want %s at %s", result, status, deepSeekURL)
		}
	}
}

func TestDeepSeekManualLogin(t *testing.T) {
	const signInURL = deepSeekURL + "sign_in"
	const signInPage = `<main>
		<input id="account" placeholder="Phone number / email address" value="old account">
		<input id="password" type="password" value="old password">
		<button class="ds-button--primary" disabled>ログイン</button>
	</main><script>
		const account = document.querySelector('#account');
		const password = document.querySelector('#password');
		const button = document.querySelector('button');
		let updates = 0;
		document.querySelector('main').addEventListener('input', () => button.disabled = ++updates < 2);
		button.onclick = () => {
			if (account.value === 'pending@example.com') return;
			if ((account.value === 'person@example.com' || account.value === '+628123456789') && password.value === ' pass word ') {
				location.href = '/';
			} else {
				password.setAttribute('aria-invalid', 'true');
			}
		};
	</script>`
	const chatPage = `<textarea id="chat-input"></textarea>`
	nodeContext := fixtureBrowser(t, signInURL, map[string]string{signInURL: signInPage, deepSeekURL: chatPage})
	nodeContext.Variables = map[string]any{"identifier": "person@example.com", "password": " pass word "}

	for _, tc := range []struct{ name, identifier, password, errorText string }{
		{"email", "{{ identifier }}", "{{ password }}", ""},
		{"phone", " +628123456789 ", " pass word ", ""},
		{"missing password", "person@example.com", "", "requires a phone number or email address and a password"},
		{"wrong password", "person@example.com", "wrong", "rejected the login form"},
		{"stop while waiting", "pending@example.com", " pass word ", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := chromedp.Run(nodeContext.Context, chromedp.Navigate(signInURL)); err != nil {
				t.Fatal(err)
			}
			action := &DeepSeekNode{Action: node.Action{Type: "login", Fields: []node.NodeField{
				{Key: "method", Value: "manual"}, {Key: "email", Value: tc.identifier},
				{Key: "password", Value: tc.password}, {Key: "timeout", Value: 3},
			}}}
			if tc.name == "stop while waiting" {
				stop := make(chan struct{})
				nodeContext.Stop = stop
				timer := time.AfterFunc(time.Second, func() { close(stop) })
				defer timer.Stop()
				defer func() { nodeContext.Stop = nil }()
				if _, err := action.Execute(nodeContext); !errors.Is(err, node.ErrNodeStopped) {
					t.Fatalf("manual login did not stop while waiting: %v", err)
				}
				return
			}
			result, err := action.Execute(nodeContext)
			if tc.errorText != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errorText) {
					t.Fatalf("expected %q, got %v", tc.errorText, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			payload, ok := result.Response.(map[string]any)
			if !ok || result.Handle != "success" || payload["status"] != "logged_in" || payload["url"] != deepSeekURL {
				t.Fatalf("got %+v, want logged_in at %s", result, deepSeekURL)
			}
		})
	}
}

func TestDeepSeekLoginWithActiveSession(t *testing.T) {
	const chatURL = deepSeekURL + "a/chat/s/existing-session"
	const chatPage = `<main><textarea id="chat-input"></textarea></main>`
	nodeContext := fixtureBrowser(t, "about:blank", map[string]string{deepSeekURL: chatPage, chatURL: chatPage})

	for _, tc := range []struct{ method, initialURL, expectedURL string }{
		{"google", "about:blank", deepSeekURL},
		{"manual", chatURL, chatURL},
	} {
		t.Run(tc.method, func(t *testing.T) {
			if err := chromedp.Run(nodeContext.Context, chromedp.Navigate(tc.initialURL)); err != nil {
				t.Fatal(err)
			}
			action := &DeepSeekNode{Action: node.Action{Type: "login", Fields: []node.NodeField{
				{Key: "method", Value: tc.method},
				{Key: "timeout", Value: 2},
			}}}
			result, err := action.Execute(nodeContext)
			if err != nil {
				t.Fatal(err)
			}
			payload, ok := result.Response.(map[string]any)
			if !ok || result.Handle != "success" || payload["status"] != "already_logged_in" || payload["url"] != tc.expectedURL {
				t.Fatalf("got %+v, want already_logged_in at %s", result, tc.expectedURL)
			}
		})
	}
}

func TestDeepSeekLoginWithGoogleAccountChooser(t *testing.T) {
	const signInURL = deepSeekURL + "sign_in"
	const directSignInURL = signInURL + "?direct=1"
	const chooserURL = "https://accounts.google.com/v3/signin/accountchooser"
	const confirmationURL = "https://accounts.google.com/signin/oauth/id"
	const signInPage = `<a href="` + chooserURL + `">Continue with Google</a>`
	const chooserPage = `<button data-identifier="first@example.com" onclick="location.href='` + deepSeekURL + `wrong'">First</button>
		<button data-email="second@example.com" onclick="location.href='` + confirmationURL + `'">Second</button>`
	const confirmationPage = `<main lang="de"><h1>Mit Google anmelden</h1>
		<button aria-haspopup="true">second@example.com</button>
		<footer><button onclick="location.href='` + deepSeekURL + `wrong'">Abbrechen</button>
		<button onclick="location.href='` + deepSeekURL + `'">Weiter</button></footer></main>`
	const chatPage = `<main><textarea id="chat-input"></textarea></main>`
	nodeContext := fixtureBrowser(t, signInURL, map[string]string{
		signInURL: signInPage, directSignInURL: `<a href="` + confirmationURL + `">Continue with Google</a>`,
		chooserURL: chooserPage, confirmationURL: confirmationPage, deepSeekURL: chatPage, deepSeekURL + "wrong": chatPage,
	})

	for _, tc := range []struct{ name, email, start, stopAt string }{
		{"configured account", " SECOND@example.com ", signInURL, ""},
		{"direct confirmation", "", directSignInURL, ""},
		{"different preselected account", "first@example.com", directSignInURL, confirmationURL},
		{"missing account", "missing@example.com", signInURL, chooserURL},
		{"manual selection", "", signInURL, chooserURL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := chromedp.Run(nodeContext.Context, chromedp.Navigate(tc.start)); err != nil {
				t.Fatal(err)
			}
			action := &DeepSeekNode{Action: node.Action{Type: "login", Fields: []node.NodeField{
				{Key: "google_email", Value: tc.email}, {Key: "timeout", Value: 2},
			}}}
			result, err := action.Execute(nodeContext)
			if tc.stopAt != "" {
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("expected a timeout, got %v", err)
				}
				if tc.stopAt == chooserURL && !strings.Contains(err.Error(), "Google Account Email") {
					t.Fatalf("expected a chooser-specific timeout, got %v", err)
				}
				var currentURL string
				if err := chromedp.Run(nodeContext.Context, chromedp.Location(&currentURL)); err != nil || currentURL != tc.stopAt {
					t.Fatalf("expected %s to stay open, got %q (%v)", tc.stopAt, currentURL, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			payload, ok := result.Response.(map[string]any)
			if !ok || result.Handle != "success" || payload["status"] != "logged_in" || payload["url"] != deepSeekURL {
				t.Fatalf("got %+v, want logged_in at %s", result, deepSeekURL)
			}
		})
	}
}

func TestDeepSeekLoginWithGoogleAccountChooserPopup(t *testing.T) {
	const chooserURL = "https://accounts.google.com/o/oauth2/v2/auth/oauthchooseaccount"
	const signInPage = `<button onclick="window.open('` + chooserURL + `')">Continue with Google</button>
		<script>window.addEventListener('message', event => {
			if (event.origin === 'https://accounts.google.com' && event.data === 'success') location.href = '/';
		});</script>`
	const chooserPage = `<button data-identifier="first@example.com">First</button>
		<button data-identifier="second@example.com" onclick="location.href='/signin/oauth/id'">Second</button>`
	const confirmationPage = `<main lang="ar" dir="rtl"><h1>تسجيل الدخول باستخدام Google</h1>
		<button aria-haspopup="true">second@example.com</button>
		<footer><button onclick="close()">إلغاء</button>
		<button onclick="opener.postMessage('success', 'https://chat.deepseek.com'); close()">متابعة</button></footer></main>`
	mux := http.NewServeMux()
	mux.HandleFunc("chat.deepseek.com/sign_in", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(signInPage)) })
	mux.HandleFunc("chat.deepseek.com/{$}", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<textarea id="chat-input"></textarea>`))
	})
	mux.HandleFunc("accounts.google.com/o/oauth2/v2/auth/oauthchooseaccount", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(chooserPage)) })
	mux.HandleFunc("accounts.google.com/signin/oauth/id", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(confirmationPage)) })
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Skipf("Local listener unavailable: %v", err)
	}
	server := &httptest.Server{Listener: listener, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		mux.ServeHTTP(w, r)
	})}}
	server.StartTLS()
	t.Cleanup(server.Close)

	address := server.Listener.Addr().String()
	alloc, closeAlloc := chromedp.NewExecAllocator(context.Background(), append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.Flag("host-resolver-rules", "MAP chat.deepseek.com "+address+", MAP accounts.google.com "+address),
		chromedp.Flag("ignore-certificate-errors", true), chromedp.Flag("no-proxy-server", true))...)
	t.Cleanup(closeAlloc)
	tab, closeTab := chromedp.NewContext(alloc)
	t.Cleanup(closeTab)
	ctx, cancel := context.WithTimeout(tab, 15*time.Second)
	t.Cleanup(cancel)
	if err := chromedp.Run(ctx); err != nil {
		t.Skipf("Chrome unavailable: %v", err)
	}
	if err := chromedp.Run(ctx, chromedp.Navigate(deepSeekURL+"sign_in")); err != nil {
		t.Fatal(err)
	}
	nodeContext := &node.NodeContext{Context: ctx, Metadata: map[string]any{"browser_ctx": tab}}
	action := &DeepSeekNode{Action: node.Action{Type: "login", Fields: []node.NodeField{
		{Key: "google_email", Value: "second@example.com"}, {Key: "timeout", Value: 5},
	}}}
	result, err := action.Execute(nodeContext)
	if err != nil {
		t.Fatal(err)
	}
	payload, ok := result.Response.(map[string]any)
	if !ok || result.Handle != "success" || payload["status"] != "logged_in" || payload["url"] != deepSeekURL {
		t.Fatalf("got %+v, want logged_in at %s", result, deepSeekURL)
	}
}

func fixtureBrowser(t *testing.T, initialURL string, pages map[string]string) *node.NodeContext {
	t.Helper()
	tab, closeTab := chromedp.NewContext(context.Background())
	t.Cleanup(closeTab)
	ctx, cancel := context.WithTimeout(tab, 15*time.Second)
	t.Cleanup(cancel)
	if err := chromedp.Run(ctx); err != nil {
		t.Skipf("Chrome unavailable: %v", err)
	}
	chromedp.ListenTarget(ctx, func(event any) {
		if request, ok := event.(*fetch.EventRequestPaused); ok {
			go func() {
				execCtx := cdp.WithExecutor(ctx, chromedp.FromContext(ctx).Target)
				body, exists := pages[request.Request.URL]
				if !exists {
					_ = fetch.FulfillRequest(request.RequestID, 404).Do(execCtx)
					return
				}
				_ = fetch.FulfillRequest(request.RequestID, 200).
					WithResponseHeaders([]*fetch.HeaderEntry{{Name: "Content-Type", Value: "text/html; charset=utf-8"}}).
					WithBody(base64.StdEncoding.EncodeToString([]byte(body))).Do(execCtx)
			}()
		}
	})
	if err := chromedp.Run(ctx, fetch.Enable(), chromedp.Navigate(initialURL)); err != nil {
		t.Fatal(err)
	}
	return &node.NodeContext{Context: ctx, Metadata: map[string]any{"browser_ctx": tab}}
}
