package chatgpt

import (
	"context"
	"encoding/base64"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestReadPageStateWithAssistantActionGroups(t *testing.T) {
	tab, closeTab := chromedp.NewContext(context.Background())
	defer closeTab()
	ctx, cancel := context.WithTimeout(tab, 10*time.Second)
	defer cancel()
	if err := chromedp.Run(ctx); err != nil {
		t.Skipf("Chrome unavailable: %v", err)
	}

	html := `<main>
		<div class="group flex flex-col">
			<div><p>Balasan sebelumnya.</p></div>
			<div class="turn-action-controls"><button aria-label="Copy"></button></div>
		</div>
		<div><p>kalau matahari warna apa</p><button aria-label="Copy message"></button></div>
		<div class="group flex flex-col" id="latest">
			<div><p>Matahari tampak putih.</p></div>
		</div>
	</main>`
	if err := chromedp.Run(ctx, chromedp.Navigate("data:text/html;base64,"+base64.StdEncoding.EncodeToString([]byte(html)))); err != nil {
		t.Fatal(err)
	}
	before, err := readPageState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before.AssistantCount != 1 || before.LastResponse != "Balasan sebelumnya." {
		t.Fatalf("unexpected state before new actions appeared: %+v", before)
	}

	js := `document.querySelector('#latest').insertAdjacentHTML('beforeend',
		'<div class="turn-action-controls"><button aria-label="Copy"></button></div>')`
	if err := chromedp.Run(ctx, chromedp.Evaluate(js, nil)); err != nil {
		t.Fatal(err)
	}
	after, err := readPageState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.AssistantCount != 2 || after.LastResponse != "Matahari tampak putih." || !after.HasCopy {
		t.Fatalf("unexpected state after new actions appeared: %+v", after)
	}
}

func TestSubmitPromptWaitsForTrustedSend(t *testing.T) {
	tab, closeTab := chromedp.NewContext(context.Background())
	defer closeTab()
	ctx, cancel := context.WithTimeout(tab, 10*time.Second)
	defer cancel()
	if err := chromedp.Run(ctx); err != nil {
		t.Skipf("Chrome unavailable: %v", err)
	}

	html := `<main><form>
		<div role="textbox" contenteditable="true"></div>
	</form></main><script>
		const form = document.querySelector('form');
		const editor = form.querySelector('[contenteditable]');
		let inputEvents = 0;
		editor.addEventListener('input', event => {
			if (event.isTrusted) inputEvents++;
		});
		let backspaces = 0;
		editor.addEventListener('keydown', event => {
			if (event.isTrusted && event.key === 'Backspace') backspaces++;
		});
		editor.addEventListener('input', () => {
			setTimeout(() => {
				const button = document.createElement('button');
				button.type = 'button';
				button.setAttribute('aria-label', 'Send');
				button.textContent = 'Send';
				button.addEventListener('click', event => {
					form.dataset.clickTrusted = String(event.isTrusted);
					form.dataset.inputEvents = String(inputEvents);
					form.dataset.backspaces = String(backspaces);
					if (event.isTrusted && inputEvents > 1 && backspaces >= 2) {
						form.dataset.submitted = 'true';
						editor.textContent = '';
					}
				});
				form.append(button);
			}, 450);
		}, {once: true});
	</script>`
	if err := chromedp.Run(ctx, chromedp.Navigate("data:text/html;base64,"+base64.StdEncoding.EncodeToString([]byte(html)))); err != nil {
		t.Fatal(err)
	}
	const prompt = "Pneumonoultramicroscopicsilicovolcanoconiosis:\nTes é 🐱"
	if err := setPromptText(ctx, prompt); err != nil {
		t.Fatal(err)
	}
	var draft string
	if err := chromedp.Run(ctx, chromedp.Evaluate(`document.querySelector('[contenteditable]').innerText`, &draft)); err != nil {
		t.Fatal(err)
	}
	if draft != prompt {
		t.Fatalf("typed draft %q, want %q", draft, prompt)
	}
	if err := submitPrompt(ctx); err != nil {
		t.Fatal(err)
	}
	var submitted bool
	if err := chromedp.Run(ctx, chromedp.Poll(`document.querySelector('form').dataset.submitted === 'true'`,
		&submitted, chromedp.WithPollingInterval(50*time.Millisecond), chromedp.WithPollingTimeout(time.Second))); err != nil {
		var detail map[string]string
		_ = chromedp.Run(ctx, chromedp.Evaluate(`Object.assign({}, document.querySelector('form').dataset)`, &detail))
		t.Fatalf("expected the delayed Send button to receive a trusted click: %v, state=%v", err, detail)
	}
}

func TestWaitForPromptResultWithVirtualizedTurns(t *testing.T) {
	tab, closeTab := chromedp.NewContext(context.Background())
	defer closeTab()
	ctx, cancel := context.WithTimeout(tab, 8*time.Second)
	defer cancel()
	if err := chromedp.Run(ctx); err != nil {
		t.Skipf("Chrome unavailable: %v", err)
	}

	html := `<main>
		<div data-virtualized-turn><div data-turn-key="a3">
			<div data-talvt-turn-state="complete">
				<div data-transcript-key="old-user">
					<div data-accepted-prompt-id="u3" data-talvt-turn-state="complete">Pertanyaan lama</div>
				</div>
				<div data-turn-response>
					<div data-chatgpt-assistant-response>
						<h4 class="sr-only">ChatGPT said:</h4>
						<div data-dil-response><p>Balasan sebelumnya.</p></div>
					</div>
					<div class="turn-action-controls"><button aria-label="Copy"></button></div>
				</div>
			</div>
		</div></div>
		<form><div contenteditable="true" role="textbox">Pertanyaan baru</div></form>
	</main>`
	if err := chromedp.Run(ctx, chromedp.Navigate("data:text/html;base64,"+base64.StdEncoding.EncodeToString([]byte(html)))); err != nil {
		t.Fatal(err)
	}
	initial, err := readPageState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !initial.HasDraft || initial.UserTurnID != "u3" || initial.AssistantID != "a3" ||
		initial.LastResponse != "Balasan sebelumnya." || !initial.HasCopy {
		t.Fatalf("unexpected initial state: %+v", initial)
	}

	js := `(() => {
		document.querySelector('[contenteditable]').textContent = '';
		const user = document.querySelector('[data-accepted-prompt-id]');
		user.setAttribute('data-accepted-prompt-id', 'u4');
		user.textContent = 'Pertanyaan baru';
		document.querySelector('main').append(user.closest('[data-transcript-key]'));
		setTimeout(() => {
			document.querySelector('[data-turn-key]').setAttribute('data-turn-key', 'a4');
			document.querySelector('[data-turn-key] [data-talvt-turn-state] p').textContent = 'Balasan baru.';
		}, 500);
	})()`
	if err := chromedp.Run(ctx, chromedp.Evaluate(js, nil)); err != nil {
		t.Fatal(err)
	}
	final, err := waitForPromptResult(ctx, initial, true)
	if err != nil {
		t.Fatal(err)
	}
	if final.UserCount != initial.UserCount || final.AssistantCount != initial.AssistantCount ||
		final.AssistantID != "a4" || final.LastResponse != "Balasan baru." ||
		final.RepliesToUser || !final.VirtualizedReplyComplete {
		t.Fatalf("unexpected final state for unchanged turn counts: %+v", final)
	}
}
