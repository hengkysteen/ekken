package gmail

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
	"ekken/internal/logger"

	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
)

// GmailLink represents a hyperlink extracted from an email body.
type GmailLink struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

// GmailImage represents an image extracted from an email body.
type GmailImage struct {
	Alt string `json:"alt,omitempty"`
	Src string `json:"src"`
}

// GmailAttachment represents an attachment card detected in a Gmail message.
type GmailAttachment struct {
	Filename string `json:"filename"`
	MimeType string `json:"mime_type,omitempty"`
	URL      string `json:"url,omitempty"`
}

// GmailItem represents a single email pulled from the Gmail web interface.
type GmailItem struct {
	ThreadID    string            `json:"thread_id"`
	FromName    string            `json:"from_name"`
	FromAddress string            `json:"from_address"`
	Subject     string            `json:"subject"`
	Snippet     string            `json:"snippet"`
	Body        string            `json:"body,omitempty"`
	HTML        string            `json:"html,omitempty"`
	Links       []GmailLink       `json:"links,omitempty"`
	Images      []GmailImage      `json:"images,omitempty"`
	Attachments []GmailAttachment `json:"attachments,omitempty"`
	Date        string            `json:"date"`
	IsUnread    bool              `json:"is_unread"`
	URL         string            `json:"url"`
}

func (n *GmailNode) readInbox(runCtx context.Context, ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	queryRaw, _ := node.FieldValue(n.Action, "query").(string)
	fromFilterRaw, _ := node.FieldValue(n.Action, "from_filter").(string)
	subjectPatternRaw, _ := node.FieldValue(n.Action, "subject_pattern").(string)
	onlyUnread, _ := node.FieldValue(n.Action, "only_unread").(bool)
	includeBody, _ := node.FieldValue(n.Action, "include_body").(bool)
	waitForNew, _ := node.FieldValue(n.Action, "wait_for_new").(bool)

	query := strings.TrimSpace(node.ParseTemplate(queryRaw, ctx.Variables))
	fromFilters := parseCSVLower(node.ParseTemplate(fromFilterRaw, ctx.Variables))
	subjectPattern := strings.TrimSpace(node.ParseTemplate(subjectPatternRaw, ctx.Variables))

	var subjectRegex *regexp.Regexp
	if subjectPattern != "" {
		var err error
		subjectRegex, err = regexp.Compile(subjectPattern)
		if err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("invalid subject_pattern regex: %w", err)
		}
	}

	limit := intFieldValue(n.Action, "limit", 10)
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}

	pollIntervalSec := intFieldValue(n.Action, "poll_interval", 15)
	if pollIntervalSec < 3 {
		pollIntervalSec = 3
	}

	seen := getOrInitSeenThreads(ctx)
	targetURL := buildGmailInboxURL(query, onlyUnread)

	for cycle := 0; ; cycle++ {
		if runCtx.Err() != nil {
			return node.NodeExecutionResult{}, runCtx.Err()
		}

		cycleCtx, cancelCycle := context.WithTimeout(runCtx, n.getTimeout())
		items, err := n.pullOnce(cycleCtx, targetURL, query == "", cycle == 0, onlyUnread, fromFilters, subjectRegex, limit, includeBody, seen, waitForNew)
		cancelCycle()

		if err != nil {
			if runCtx.Err() != nil {
				return node.NodeExecutionResult{}, runCtx.Err()
			}
			return node.NodeExecutionResult{}, err
		}

		if len(items) > 0 || !waitForNew {
			for _, it := range items {
				if it.ThreadID != "" {
					seen[it.ThreadID] = true
				}
			}
			return node.NodeExecutionResult{
				Handle: "success",
				Response: map[string]any{
					"count":  len(items),
					"emails": items,
				},
				Type: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
			}, nil
		}

		// When watching #inbox (no search query), Gmail pushes new rows live to the DOM.
		// Check the live DOM every 2s so new emails are caught immediately, and only
		// trigger a Gmail Refresh click once per poll_interval.
		if query == "" {
			logger.DevPrintf("[Gmail ReadInbox] Watching live #inbox (refresh every %ds)...\n", pollIntervalSec)
			waited := 0
			for waited < pollIntervalSec {
				step := 2
				if pollIntervalSec-waited < step {
					step = pollIntervalSec - waited
				}
				if err := sleepCtx(runCtx, time.Duration(step)*time.Second); err != nil {
					return node.NodeExecutionResult{}, err
				}
				waited += step
				if waited >= pollIntervalSec {
					break
				}

				checkCtx, cancelCheck := context.WithTimeout(runCtx, 10*time.Second)
				liveItems, liveErr := n.extractAndFilter(checkCtx, onlyUnread, fromFilters, subjectRegex, limit, includeBody, seen, true)
				cancelCheck()
				if liveErr == nil && len(liveItems) > 0 {
					for _, it := range liveItems {
						if it.ThreadID != "" {
							seen[it.ThreadID] = true
						}
					}
					return node.NodeExecutionResult{
						Handle: "success",
						Response: map[string]any{
							"count":  len(liveItems),
							"emails": liveItems,
						},
						Type: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					}, nil
				}
			}
		} else {
			logger.DevPrintf("[Gmail ReadInbox] No new matching emails yet, polling again in %ds...\n", pollIntervalSec)
			if err := sleepCtx(runCtx, time.Duration(pollIntervalSec)*time.Second); err != nil {
				return node.NodeExecutionResult{}, err
			}
		}
	}
}

func (n *GmailNode) pullOnce(
	cycleCtx context.Context,
	targetURL string,
	isInboxView bool,
	isFirstCycle bool,
	onlyUnread bool,
	fromFilters []string,
	subjectRegex *regexp.Regexp,
	limit int,
	includeBody bool,
	seen map[string]bool,
	skipSeen bool,
) ([]GmailItem, error) {
	var currentURL string
	_ = chromedp.Run(cycleCtx, chromedp.Location(&currentURL))

	needsNavigate := isFirstCycle || !strings.EqualFold(currentURL, targetURL)
	if needsNavigate {
		logger.DevPrintf("[Gmail ReadInbox] Navigating to %s...\n", targetURL)
		if err := chromedp.Run(cycleCtx,
			chromedp.ActionFunc(func(c context.Context) error {
				_ = page.BringToFront().Do(c)
				return nil
			}),
			chromedp.Navigate(targetURL),
		); err != nil {
			return nil, fmt.Errorf("failed to navigate to Gmail inbox: %w", err)
		}
		if err := sleepCtx(cycleCtx, 2*time.Second); err != nil {
			return nil, err
		}
	} else {
		// Already on target URL: click Gmail's built-in Refresh button so SPA actually reloads rows
		logger.DevPrintf("[Gmail ReadInbox] Refreshing Gmail view (%s)...\n", targetURL)
		_ = clickGmailRefresh(cycleCtx)
		if err := sleepCtx(cycleCtx, 1500*time.Millisecond); err != nil {
			return nil, err
		}
	}

	if err := chromedp.Run(cycleCtx, chromedp.Location(&currentURL)); err != nil {
		return nil, fmt.Errorf("failed to read Gmail URL: %w", err)
	}
	if !isGmailInboxURL(currentURL) {
		return nil, fmt.Errorf("not logged in to Gmail (current URL: %s)", currentURL)
	}

	// Wait briefly until rows or main table appear (Gmail SPA hydration)
	if isFirstCycle || !isInboxView {
		for range 10 {
			var ready bool
			_ = chromedp.Run(cycleCtx, chromedp.Evaluate(
				`document.querySelectorAll('tr[role="row"], div[role="main"]').length > 0`,
				&ready,
			))
			if ready {
				break
			}
			if err := sleepCtx(cycleCtx, 500*time.Millisecond); err != nil {
				return nil, err
			}
		}
	}

	return n.extractAndFilter(cycleCtx, onlyUnread, fromFilters, subjectRegex, limit, includeBody, seen, skipSeen)
}

func (n *GmailNode) extractAndFilter(
	cycleCtx context.Context,
	onlyUnread bool,
	fromFilters []string,
	subjectRegex *regexp.Regexp,
	limit int,
	includeBody bool,
	seen map[string]bool,
	skipSeen bool,
) ([]GmailItem, error) {

	// Extract rows using resilient ARIA + stable Gmail attributes
	extractJS := `
		(function() {
			var rows = document.querySelectorAll('div[role="main"] tr[role="row"], table.F tr');
			var out = [];
			for (var i = 0; i < rows.length; i++) {
				var row = rows[i];
				// Skip hidden/header rows without sender info
				var senderEl = row.querySelector('span[email]') || row.querySelector('[data-hovercard-id]');
				if (!senderEl) continue;

				var fromAddress = senderEl.getAttribute('email') || senderEl.getAttribute('data-hovercard-id') || '';
				var fromName = senderEl.getAttribute('name') || (senderEl.innerText || senderEl.textContent || '').trim();

				// Thread ID from Gmail's legacy/modern attributes
				var threadEl = row.querySelector('[data-legacy-thread-id]') || row.querySelector('[data-thread-id]');
				var threadId = '';
				if (threadEl) {
					threadId = threadEl.getAttribute('data-legacy-thread-id') || threadEl.getAttribute('data-thread-id') || '';
					threadId = threadId.replace(/^#thread-[a-z]:/i, '');
				}

				// Subject & snippet
				var subjectEl = row.querySelector('span.bog, span[data-thread-id], .y6 span');
				var subject = subjectEl ? (subjectEl.innerText || subjectEl.textContent || '').trim() : '';

				var snippetEl = row.querySelector('span.y2');
				var snippet = snippetEl ? (snippetEl.innerText || snippetEl.textContent || '').replace(/^\s*-\s*/, '').trim() : '';

				// Date / time column
				var dateEl = row.querySelector('td.xW span[title], td.xW span');
				var dateStr = '';
				if (dateEl) {
					dateStr = dateEl.getAttribute('title') || (dateEl.innerText || dateEl.textContent || '').trim();
				}

				// Unread detection: Gmail uses class zE for unread rows (yO for read)
				var isUnread = row.classList.contains('zE');
				if (!isUnread && senderEl) {
					var fw = window.getComputedStyle(senderEl).fontWeight;
					if (fw === 'bold' || parseInt(fw, 10) >= 600) {
						isUnread = true;
					}
				}

				if (!threadId) {
					threadId = (fromAddress + '|' + subject + '|' + dateStr).slice(0, 120);
				}

				out.push({
					thread_id: threadId,
					from_name: fromName,
					from_address: fromAddress,
					subject: subject,
					snippet: snippet,
					date: dateStr,
					is_unread: isUnread,
					url: threadEl && threadEl.getAttribute('data-legacy-thread-id')
						? 'https://mail.google.com/mail/u/0/#inbox/' + threadEl.getAttribute('data-legacy-thread-id')
						: ''
				});
			}
			return JSON.stringify(out);
		})()
	`

	var rawJSON string
	if err := chromedp.Run(cycleCtx, chromedp.Evaluate(extractJS, &rawJSON)); err != nil {
		return nil, fmt.Errorf("failed to extract Gmail inbox rows: %w", err)
	}

	var allItems []GmailItem
	if rawJSON != "" {
		if err := json.Unmarshal([]byte(rawJSON), &allItems); err != nil {
			return nil, fmt.Errorf("failed to decode extracted Gmail rows: %w", err)
		}
	}

	var matched []GmailItem
	for _, item := range allItems {
		if onlyUnread && !item.IsUnread {
			continue
		}
		if skipSeen && item.ThreadID != "" && seen[item.ThreadID] {
			continue
		}
		if !matchesGmailFromFilter(item, fromFilters) {
			continue
		}
		if subjectRegex != nil && !subjectRegex.MatchString(item.Subject) {
			continue
		}
		matched = append(matched, item)
		if len(matched) >= limit {
			break
		}
	}

	if includeBody && len(matched) > 0 {
		for i := range matched {
			if cycleCtx.Err() != nil {
				return nil, cycleCtx.Err()
			}
			if matched[i].URL == "" {
				continue
			}
			detail, err := readThreadContent(cycleCtx, matched[i].URL)
			if err != nil {
				logger.DevPrintf("[Gmail ReadInbox] Failed to read body for thread %s: %v\n", matched[i].ThreadID, err)
				continue
			}
			matched[i].Body = detail.Body
			matched[i].HTML = detail.HTML
			matched[i].Links = detail.Links
			matched[i].Images = detail.Images
			matched[i].Attachments = detail.Attachments
		}
	}

	return matched, nil
}

type threadContent struct {
	Body        string            `json:"body"`
	HTML        string            `json:"html"`
	Links       []GmailLink       `json:"links"`
	Images      []GmailImage      `json:"images"`
	Attachments []GmailAttachment `json:"attachments"`
}

func readThreadContent(ctx context.Context, threadURL string) (*threadContent, error) {
	if err := chromedp.Run(ctx, chromedp.Navigate(threadURL)); err != nil {
		return nil, err
	}
	if err := sleepCtx(ctx, 1500*time.Millisecond); err != nil {
		return nil, err
	}

	contentJS := `
		(function() {
			var bodies = document.querySelectorAll('div.a3s.aiL, div[data-message-id] div.a3s');
			var bodyEl = bodies.length > 0 ? bodies[bodies.length - 1] : null;
			var listItems = document.querySelectorAll('div[role="listitem"]');
			var containerEl = listItems.length > 0 ? listItems[listItems.length - 1] : bodyEl;

			if (!bodyEl && containerEl) {
				bodyEl = containerEl;
			}
			if (!bodyEl) {
				return JSON.stringify({ body: '', html: '', links: [], images: [], attachments: [] });
			}

			var bodyText = (bodyEl.innerText || bodyEl.textContent || '').trim();
			var bodyHTML = bodyEl.innerHTML || '';

			// Extract all links inside body
			var links = [];
			var seenLinks = {};
			var anchors = bodyEl.querySelectorAll('a[href]');
			for (var i = 0; i < anchors.length; i++) {
				var href = anchors[i].href || anchors[i].getAttribute('href') || '';
				if (!href || href.indexOf('javascript:') === 0) continue;
				var text = (anchors[i].innerText || anchors[i].textContent || '').trim();
				var key = text + '|' + href;
				if (!seenLinks[key]) {
					seenLinks[key] = true;
					links.push({ text: text, url: href });
				}
			}

			// Extract all images inside body
			var images = [];
			var seenImgs = {};
			var imgs = bodyEl.querySelectorAll('img[src]');
			for (var j = 0; j < imgs.length; j++) {
				var src = imgs[j].src || imgs[j].getAttribute('src') || '';
				if (!src || seenImgs[src]) continue;
				seenImgs[src] = true;
				images.push({ alt: (imgs[j].alt || '').trim(), src: src });
			}

			// Extract attachment cards from message container
			var attachments = [];
			var seenAtts = {};
			var attRoot = containerEl || document;
			var attCards = attRoot.querySelectorAll('[download_url], a[href*="view=att"]');
			for (var k = 0; k < attCards.length; k++) {
				var card = attCards[k];
				var dl = card.getAttribute('download_url') || '';
				var filename = '';
				var mimeType = '';
				var attUrl = '';
				if (dl) {
					// Format: "mime/type:filename:https://..."
					var firstColon = dl.indexOf(':');
					var secondColon = firstColon >= 0 ? dl.indexOf(':', firstColon + 1) : -1;
					if (firstColon > 0 && secondColon > firstColon) {
						mimeType = dl.slice(0, firstColon);
						filename = decodeURIComponent(dl.slice(firstColon + 1, secondColon));
						attUrl = dl.slice(secondColon + 1);
					}
				} else {
					attUrl = card.href || '';
					filename = (card.getAttribute('aria-label') || card.innerText || card.textContent || '').trim();
				}
				if (!filename && !attUrl) continue;
				var attKey = filename + '|' + attUrl;
				if (!seenAtts[attKey]) {
					seenAtts[attKey] = true;
					attachments.push({ filename: filename, mime_type: mimeType, url: attUrl });
				}
			}

			return JSON.stringify({
				body: bodyText,
				html: bodyHTML,
				links: links,
				images: images,
				attachments: attachments
			});
		})()
	`
	var rawJSON string
	if err := chromedp.Run(ctx, chromedp.Evaluate(contentJS, &rawJSON)); err != nil {
		return nil, err
	}
	var out threadContent
	if rawJSON != "" {
		if err := json.Unmarshal([]byte(rawJSON), &out); err != nil {
			return nil, err
		}
	}
	return &out, nil
}

func clickGmailRefresh(ctx context.Context) error {
	js := `
		(function() {
			var selectors = [
				'div[aria-label="Refresh"]',
				'div[data-tooltip="Refresh"]',
				'div[aria-label="Muat ulang"]',
				'div[data-tooltip="Muat ulang"]',
				'div[act="20"]'
			];
			for (var i = 0; i < selectors.length; i++) {
				var el = document.querySelector(selectors[i]);
				if (el && el.offsetParent !== null) {
					el.click();
					return true;
				}
			}
			return false;
		})()
	`
	var clicked bool
	return chromedp.Run(ctx, chromedp.Evaluate(js, &clicked))
}

func buildGmailInboxURL(query string, onlyUnread bool) string {
	// When no search query is provided, stay on #inbox so Gmail pushes new rows live into the DOM.
	// onlyUnread is already enforced in Go via item.IsUnread.
	if strings.TrimSpace(query) == "" {
		return "https://mail.google.com/mail/u/0/#inbox"
	}
	parts := []string{}
	if onlyUnread && !strings.Contains(strings.ToLower(query), "is:unread") {
		parts = append(parts, "is:unread")
	}
	parts = append(parts, query)
	return "https://mail.google.com/mail/u/0/#search/" + url.PathEscape(strings.Join(parts, " "))
}

func parseCSVLower(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func matchesGmailFromFilter(item GmailItem, filters []string) bool {
	if len(filters) == 0 {
		return true
	}
	addr := strings.ToLower(item.FromAddress)
	name := strings.ToLower(item.FromName)
	for _, f := range filters {
		if strings.Contains(addr, f) || strings.Contains(name, f) {
			return true
		}
	}
	return false
}

func getOrInitSeenThreads(ctx *node.NodeContext) map[string]bool {
	if ctx == nil || ctx.Metadata == nil {
		return map[string]bool{}
	}
	if existing, ok := ctx.Metadata["gmail_seen_threads"].(map[string]bool); ok {
		return existing
	}
	m := make(map[string]bool)
	ctx.Metadata["gmail_seen_threads"] = m
	return m
}

func intFieldValue(action node.Action, key string, fallback int) int {
	switch v := node.FieldValue(action, key).(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case float32:
		return int(v)
	default:
		return fallback
	}
}
