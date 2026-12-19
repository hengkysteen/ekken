package email

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
	"ekken/internal/logger"
)

const (
	defaultIdleRefresh = 10 * time.Minute
	minReconnectDelay  = 3 * time.Second
	maxReconnectDelay  = 30 * time.Second
)

type EmailIncomingNode struct {
	action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "email_incoming",
				Tags:        []string{"Trigger", "Apps"},
				Label:       "Email Incoming",
				Icon:        "https://api.iconify.design/mdi/email-receive-outline.svg",
				Description: "Trigger workflow in real time when a new email arrives via IMAP IDLE.",
			},
			DefaultAction: "imap",
			Actions: []node.Action{
				{
					Type:         "imap",
					Label:        "IMAP",
					Description:  "Listen for incoming emails in real time using IMAP IDLE",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "provider", Type: "string", Required: true, Label: "Provider", Default: providerGmail},
						{Key: "imap_host", Type: "string", Required: false, Label: "IMAP Host", Default: ""},
						{Key: "imap_port", Type: "number", Required: false, Label: "IMAP Port", Default: 993},
						{Key: "email", Type: "string", Required: true, Label: "Email", Default: ""},
						{Key: "password", Type: "string", Required: true, Label: "App Password", Default: ""},
						{Key: "mailbox", Type: "string", Required: false, Label: "Mailbox", Default: "INBOX"},
						{Key: "from_filter", Type: "string", Required: false, Label: "From Filter", Default: ""},
						{Key: "subject_pattern", Type: "string", Required: false, Label: "Subject Pattern (Regex)", Default: ""},
						{Key: "mark_as_read", Type: "boolean", Required: false, Label: "Mark as Read", Default: false},
					},
					AutoLayout: [][]node.AutoLayout{
						{
							{
								Key:       "provider",
								Component: "select",
								Flex:      24,
								Options: map[string]any{
									"options": providerOptions,
								},
							},
						},
						{
							{
								Key:       "imap_host",
								Component: "input",
								Flex:      16,
								Options: map[string]any{
									"placeholder": "imap.example.com",
									"visible_if":  map[string]any{"field": "provider", "values": []any{providerCustom}},
								},
							},
							{
								Key:       "imap_port",
								Component: "number",
								Flex:      8,
								Options: map[string]any{
									"min":        1,
									"max":        65535,
									"visible_if": map[string]any{"field": "provider", "values": []any{providerCustom}},
								},
							},
						},
						{
							{
								Key:       "email",
								Component: "input",
								Flex:      12,
								Options: map[string]any{
									"placeholder": "you@gmail.com",
								},
							},
							{
								Key:       "password",
								Component: "input",
								Flex:      12,
								Options: map[string]any{
									"credential_picker": true,
									"show_password":     true,
									"placeholder":       "{{ cred.GMAIL_APP_PASSWORD }}",
									"helper":            "Use a Google App Password for Gmail",
								},
							},
						},
						{
							{
								Key:       "mailbox",
								Component: "input",
								Flex:      12,
								Options: map[string]any{
									"placeholder": "INBOX",
								},
							},
							{
								Key:       "from_filter",
								Component: "input",
								Flex:      12,
								Options: map[string]any{
									"placeholder": "alerts@bank.com, @stripe.com",
									"helper":      "Optional comma-separated sender/domain filter",
								},
							},
						},
						{
							{
								Key:       "subject_pattern",
								Component: "input",
								Flex:      24,
								Options: map[string]any{
									"placeholder": "e.g. (?i)invoice|otp",
								},
							},
						},
						{
							{
								Key:       "mark_as_read",
								Component: "switch",
								Flex:      24,
								Options: map[string]any{
									"helper": "Mark matched incoming emails as read in mailbox",
								},
							},
						},
					},
				},
			},
			OutputHandles: []string{"success"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &EmailIncomingNode{action: action}
		},
	})
}

func (n *EmailIncomingNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}

	host, port, err := resolveIMAPServer(n.action, ctx.Variables)
	if err != nil {
		return node.NodeExecutionResult{}, err
	}

	provider := stringField(n.action, "provider")
	if provider == "" {
		provider = providerGmail
	}

	emailAddr := strings.TrimSpace(node.ParseTemplate(stringField(n.action, "email"), ctx.Variables))
	rawPassword := node.ParseTemplate(stringField(n.action, "password"), ctx.Variables)
	password := normalizeAppPassword(provider, rawPassword)
	if emailAddr == "" || password == "" {
		return node.NodeExecutionResult{}, fmt.Errorf("email and app password are required")
	}

	mailbox := strings.TrimSpace(node.ParseTemplate(stringField(n.action, "mailbox"), ctx.Variables))
	if mailbox == "" {
		mailbox = "INBOX"
	}

	fromFilterRaw := node.ParseTemplate(stringField(n.action, "from_filter"), ctx.Variables)
	fromFilters := parseCSVLower(fromFilterRaw)

	subjectPatternRaw := strings.TrimSpace(node.ParseTemplate(stringField(n.action, "subject_pattern"), ctx.Variables))
	var subjectRegex *regexp.Regexp
	if subjectPatternRaw != "" {
		subjectRegex, err = regexp.Compile(subjectPatternRaw)
		if err != nil {
			return node.NodeExecutionResult{}, fmt.Errorf("invalid subject_pattern regex: %w", err)
		}
	}

	markAsRead := boolField(n.action, "mark_as_read")

	runCtx, cancelRun := linkStopContext(ctx)
	defer cancelRun()

	var lastUID uint32
	baselineReady := false
	metaKey := fmt.Sprintf("email_last_uid:%s:%d:%s:%s", host, port, emailAddr, mailbox)
	if ctx.Metadata != nil {
		if prevUID, ok := ctx.Metadata[metaKey].(uint32); ok && prevUID > 0 {
			lastUID = prevUID
			baselineReady = true
		}
	}
	backoff := minReconnectDelay

	saveLastUID := func(uid uint32) {
		lastUID = uid
		if ctx.Metadata != nil {
			ctx.Metadata[metaKey] = uid
		}
	}

	for {
		if runCtx.Err() != nil {
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		}

		client, dialErr := dialIMAP(runCtx, host, port)
		if dialErr != nil {
			if runCtx.Err() != nil {
				return node.NodeExecutionResult{}, node.ErrNodeStopped
			}
			// Fail fast on the very first connection attempt if auth/host is wrong,
			// otherwise retry with backoff when reconnecting a previously working session.
			if !baselineReady {
				return node.NodeExecutionResult{}, dialErr
			}
			logger.DevPrintf("[Email Incoming] Reconnect dial failed (%v), retrying in %v...\n", dialErr, backoff)
			if !sleepOrStop(runCtx, backoff) {
				return node.NodeExecutionResult{}, node.ErrNodeStopped
			}
			backoff = nextBackoff(backoff)
			continue
		}

		if loginErr := client.Login(runCtx, emailAddr, password); loginErr != nil {
			_ = client.Close()
			if runCtx.Err() != nil {
				return node.NodeExecutionResult{}, node.ErrNodeStopped
			}
			if !baselineReady {
				return node.NodeExecutionResult{}, fmt.Errorf("imap login failed: %w", loginErr)
			}
			logger.DevPrintf("[Email Incoming] Reconnect login failed (%v), retrying in %v...\n", loginErr, backoff)
			if !sleepOrStop(runCtx, backoff) {
				return node.NodeExecutionResult{}, node.ErrNodeStopped
			}
			backoff = nextBackoff(backoff)
			continue
		}

		info, selErr := client.Select(runCtx, mailbox)
		if selErr != nil {
			client.Logout()
			if runCtx.Err() != nil {
				return node.NodeExecutionResult{}, node.ErrNodeStopped
			}
			if !baselineReady {
				return node.NodeExecutionResult{}, fmt.Errorf("imap select %s failed: %w", mailbox, selErr)
			}
			if !sleepOrStop(runCtx, backoff) {
				return node.NodeExecutionResult{}, node.ErrNodeStopped
			}
			backoff = nextBackoff(backoff)
			continue
		}

		backoff = minReconnectDelay
		if !baselineReady {
			if info.UIDNext > 0 {
				saveLastUID(info.UIDNext - 1)
			}
			baselineReady = true
			logger.DevPrintf("[Email Incoming] Listening on %s (%s:%d, mailbox=%s, baseline_uid=%d)\n",
				emailAddr, host, port, mailbox, lastUID)
		} else {
			// Check for any emails that arrived while disconnected or during previous iteration
			matched, newUID, fetchErr := n.findNextMatchingEmail(runCtx, client, lastUID, fromFilters, subjectRegex, markAsRead)
			if fetchErr == nil {
				saveLastUID(newUID)
				if matched != nil {
					client.Logout()
					return node.NodeExecutionResult{
						Handle:   "success",
						Response: matched,
						Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					}, nil
				}
			}
		}

		// Real-time IMAP IDLE loop
		for {
			if runCtx.Err() != nil {
				client.Logout()
				return node.NodeExecutionResult{}, node.ErrNodeStopped
			}

			hasNew, idleErr := client.Idle(runCtx, defaultIdleRefresh)
			if idleErr != nil {
				client.Logout()
				if runCtx.Err() != nil {
					return node.NodeExecutionResult{}, node.ErrNodeStopped
				}
				logger.DevPrintf("[Email Incoming] IDLE interrupted (%v), reconnecting...\n", idleErr)
				if !sleepOrStop(runCtx, backoff) {
					return node.NodeExecutionResult{}, node.ErrNodeStopped
				}
				backoff = nextBackoff(backoff)
				break
			}

			if hasNew {
				matched, newUID, fetchErr := n.findNextMatchingEmail(runCtx, client, lastUID, fromFilters, subjectRegex, markAsRead)
				if fetchErr != nil {
					client.Logout()
					if runCtx.Err() != nil {
						return node.NodeExecutionResult{}, node.ErrNodeStopped
					}
					logger.DevPrintf("[Email Incoming] Fetch failed (%v), reconnecting...\n", fetchErr)
					if !sleepOrStop(runCtx, backoff) {
						return node.NodeExecutionResult{}, node.ErrNodeStopped
					}
					backoff = nextBackoff(backoff)
					break
				}
				saveLastUID(newUID)
				if matched != nil {
					client.Logout()
					return node.NodeExecutionResult{
						Handle:   "success",
						Response: matched,
						Type:     &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					}, nil
				}
			}
		}
	}
}

func (n *EmailIncomingNode) findNextMatchingEmail(
	runCtx context.Context,
	client *imapClient,
	lastUID uint32,
	fromFilters []string,
	subjectRegex *regexp.Regexp,
	markAsRead bool,
) (*ParsedEmail, uint32, error) {
	uids, err := client.SearchUIDsFrom(runCtx, lastUID+1)
	if err != nil {
		return nil, lastUID, err
	}
	for _, uid := range uids {
		if runCtx.Err() != nil {
			return nil, lastUID, runCtx.Err()
		}
		if uid <= lastUID {
			continue
		}

		raw, fetchErr := client.FetchRawMessage(runCtx, uid)
		if fetchErr != nil {
			return nil, lastUID, fetchErr
		}
		lastUID = uid

		parsed, parseErr := parseRawEmail(uid, raw)
		if parseErr != nil {
			logger.DevPrintf("[Email Incoming] Failed to parse UID %d: %v\n", uid, parseErr)
			continue
		}

		if !matchesFromFilter(parsed, fromFilters) {
			continue
		}
		if subjectRegex != nil && !subjectRegex.MatchString(parsed.Subject) {
			continue
		}

		if markAsRead {
			if err := client.MarkSeen(runCtx, uid); err != nil {
				logger.DevPrintf("[Email Incoming] Failed to mark UID %d as read: %v\n", uid, err)
			}
		}

		return parsed, lastUID, nil
	}
	return nil, lastUID, nil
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

func matchesFromFilter(email *ParsedEmail, filters []string) bool {
	if len(filters) == 0 {
		return true
	}
	fromLower := strings.ToLower(email.From)
	addrLower := strings.ToLower(email.FromAddress)
	for _, f := range filters {
		if strings.Contains(addrLower, f) || strings.Contains(fromLower, f) {
			return true
		}
	}
	return false
}

func isStopped(ctx *node.NodeContext) bool {
	if ctx == nil || ctx.Stop == nil {
		return false
	}
	select {
	case <-ctx.Stop:
		return true
	default:
		return false
	}
}

func linkStopContext(ctx *node.NodeContext) (context.Context, context.CancelFunc) {
	parent := context.Background()
	if ctx != nil && ctx.Context != nil {
		parent = ctx.Context
	}
	runCtx, cancel := context.WithCancel(parent)
	if ctx != nil && ctx.Stop != nil {
		go func() {
			select {
			case <-ctx.Stop:
				cancel()
			case <-runCtx.Done():
			}
		}()
	}
	return runCtx, cancel
}

func sleepOrStop(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func nextBackoff(current time.Duration) time.Duration {
	next := current * 2
	if next > maxReconnectDelay {
		return maxReconnectDelay
	}
	return next
}
