package email

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"ekken/internal/features/workflow/node"
	"ekken/internal/logger"
)

// smtpSendFunc allows unit tests to intercept SMTP delivery without network I/O.
var smtpSendFunc = sendSMTPMessage

type EmailNode struct {
	action node.Action
}

func init() {
	node.GlobalRegistry.Register(node.NodeRegistration{
		Spec: node.Spec{
			Meta: node.Meta{
				Type:        "email",
				Tags:        []string{"Apps"},
				Label:       "Email",
				Icon:        "https://api.iconify.design/mdi/email-outline.svg",
				Description: "Send or reply to emails via SMTP (Gmail, Yahoo, iCloud, Zoho, or custom).",
			},
			DefaultAction: "send",
			Actions: []node.Action{
				{
					Type:         "send",
					Label:        "Send (SMTP)",
					Description:  "Send an email via SMTP",
					HasResponse:  true,
					ResponseType: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
					Fields: []node.NodeField{
						{Key: "provider", Type: "string", Required: true, Label: "Provider", Default: providerGmail},
						{Key: "smtp_host", Type: "string", Required: false, Label: "SMTP Host", Default: ""},
						{Key: "smtp_port", Type: "number", Required: false, Label: "SMTP Port", Default: 587},
						{Key: "email", Type: "string", Required: true, Label: "From Email", Default: ""},
						{Key: "password", Type: "string", Required: true, Label: "App Password", Default: ""},
						{Key: "to", Type: "string", Required: true, Label: "To", Default: ""},
						{Key: "cc", Type: "string", Required: false, Label: "CC", Default: ""},
						{Key: "subject", Type: "string", Required: true, Label: "Subject", Default: ""},
						{Key: "body", Type: "string", Required: true, Label: "Body", Default: ""},
						{Key: "is_html", Type: "boolean", Required: false, Label: "HTML Body", Default: false},
						{Key: "reply_to_message_id", Type: "string", Required: false, Label: "Reply-To Message-ID", Default: ""},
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
								Key:       "smtp_host",
								Component: "input",
								Flex:      16,
								Options: map[string]any{
									"placeholder": "smtp.example.com",
									"visible_if":  map[string]any{"field": "provider", "values": []any{providerCustom}},
								},
							},
							{
								Key:       "smtp_port",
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
								Key:       "to",
								Component: "input",
								Flex:      16,
								Options: map[string]any{
									"placeholder": "recipient@example.com or {{ email_incoming.imap_xxx.from_address }}",
								},
							},
							{
								Key:       "cc",
								Component: "input",
								Flex:      8,
								Options: map[string]any{
									"placeholder": "Optional CC",
								},
							},
						},
						{
							{
								Key:       "subject",
								Component: "input",
								Flex:      24,
								Options: map[string]any{
									"placeholder": "Email subject...",
								},
							},
						},
						{
							{
								Key:       "body",
								Component: "textarea",
								Flex:      24,
								Options: map[string]any{
									"placeholder": "Write your email body or {{ variable }}...",
								},
							},
						},
						{
							{
								Key:       "is_html",
								Component: "switch",
								Flex:      8,
								Options: map[string]any{
									"helper": "Send body as text/html",
								},
							},
							{
								Key:       "reply_to_message_id",
								Component: "input",
								Flex:      16,
								Options: map[string]any{
									"placeholder": "Optional {{ email_incoming.imap_xxx.message_id }}",
									"helper":      "Set In-Reply-To header to keep replies in the same thread",
								},
							},
						},
					},
				},
			},
			OutputHandles: []string{"success", "error"},
		},
		ExecutorFactory: func(action node.Action) node.NodeExecutor {
			return &EmailNode{action: action}
		},
	})
}

func (n *EmailNode) Execute(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	if isStopped(ctx) {
		return node.NodeExecutionResult{}, node.ErrNodeStopped
	}
	if ctx.Context != nil {
		if err := ctx.Context.Err(); err != nil {
			return node.NodeExecutionResult{}, err
		}
	}

	actionType := n.action.Type
	if actionType == "" {
		actionType = "send"
	}

	switch actionType {
	case "send":
		return n.send(ctx)
	default:
		return node.NodeExecutionResult{}, fmt.Errorf("unknown email action: %s", actionType)
	}
}

type smtpPayload struct {
	Host             string
	Port             int
	Username         string
	Password         string
	From             string
	To               []string
	CC               []string
	Subject          string
	Body             string
	IsHTML           bool
	ReplyToMessageID string
	MessageID        string
	RawMessage       []byte
}

func (n *EmailNode) send(ctx *node.NodeContext) (node.NodeExecutionResult, error) {
	host, port, err := resolveSMTPServer(n.action, ctx.Variables)
	if err != nil {
		return node.NodeExecutionResult{}, err
	}

	provider := stringField(n.action, "provider")
	if provider == "" {
		provider = providerGmail
	}

	from := strings.TrimSpace(node.ParseTemplate(stringField(n.action, "email"), ctx.Variables))
	rawPassword := node.ParseTemplate(stringField(n.action, "password"), ctx.Variables)
	password := normalizeAppPassword(provider, rawPassword)
	if from == "" || password == "" {
		return node.NodeExecutionResult{}, fmt.Errorf("email and app password are required")
	}

	toList := parseAddressCSV(node.ParseTemplate(stringField(n.action, "to"), ctx.Variables))
	if len(toList) == 0 {
		return node.NodeExecutionResult{}, fmt.Errorf("at least one recipient in 'to' is required")
	}
	ccList := parseAddressCSV(node.ParseTemplate(stringField(n.action, "cc"), ctx.Variables))

	subject := strings.TrimSpace(node.ParseTemplate(stringField(n.action, "subject"), ctx.Variables))
	body := node.ParseTemplate(stringField(n.action, "body"), ctx.Variables)
	isHTML := boolField(n.action, "is_html")
	replyToMsgID := strings.TrimSpace(node.ParseTemplate(stringField(n.action, "reply_to_message_id"), ctx.Variables))

	msgID := generateMessageID(from)
	payload := smtpPayload{
		Host:             host,
		Port:             port,
		Username:         from,
		Password:         password,
		From:             from,
		To:               toList,
		CC:               ccList,
		Subject:          subject,
		Body:             body,
		IsHTML:           isHTML,
		ReplyToMessageID: replyToMsgID,
		MessageID:        msgID,
	}
	payload.RawMessage = buildRFC5322Message(payload)

	runCtx, cancelRun := linkStopContext(ctx)
	defer cancelRun()

	sendCtx, cancelTimeout := context.WithTimeout(runCtx, 30*time.Second)
	defer cancelTimeout()

	logger.DevPrintf("[Email] Sending email to %v via %s:%d...\n", toList, host, port)
	if err := smtpSendFunc(sendCtx, payload); err != nil {
		if isStopped(ctx) {
			return node.NodeExecutionResult{}, node.ErrNodeStopped
		}
		return node.NodeExecutionResult{}, err
	}

	return node.NodeExecutionResult{
		Handle: "success",
		Response: map[string]any{
			"status":     "sent",
			"from":       from,
			"to":         toList,
			"cc":         ccList,
			"subject":    subject,
			"message_id": msgID,
		},
		Type: &node.NodeResponseType{Mime: "application/json", Charset: "utf-8"},
	}, nil
}

func buildRFC5322Message(p smtpPayload) []byte {
	var b strings.Builder
	b.WriteString("From: " + sanitizeHeader(p.From) + "\r\n")
	b.WriteString("To: " + sanitizeHeader(strings.Join(p.To, ", ")) + "\r\n")
	if len(p.CC) > 0 {
		b.WriteString("Cc: " + sanitizeHeader(strings.Join(p.CC, ", ")) + "\r\n")
	}
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", sanitizeHeader(p.Subject)) + "\r\n")
	b.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Message-ID: " + p.MessageID + "\r\n")
	if p.ReplyToMessageID != "" {
		replyID := sanitizeHeader(p.ReplyToMessageID)
		b.WriteString("In-Reply-To: " + replyID + "\r\n")
		b.WriteString("References: " + replyID + "\r\n")
	}
	b.WriteString("MIME-Version: 1.0\r\n")
	if p.IsHTML {
		b.WriteString("Content-Type: text/html; charset=\"utf-8\"\r\n")
	} else {
		b.WriteString("Content-Type: text/plain; charset=\"utf-8\"\r\n")
	}
	b.WriteString("\r\n")
	b.WriteString(p.Body)
	return []byte(b.String())
}

func sendSMTPMessage(ctx context.Context, p smtpPayload) error {
	addr := net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
	tlsCfg := &tls.Config{ServerName: p.Host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	var err error
	if p.Port == 465 {
		dialer := &tls.Dialer{
			NetDialer: &net.Dialer{Timeout: 15 * time.Second},
			Config:    tlsCfg,
		}
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	} else {
		dialer := &net.Dialer{Timeout: 15 * time.Second}
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("smtp dial %s failed: %w", addr, err)
	}

	stopWatch := watchContextDeadline(ctx, conn)
	defer stopWatch()

	client, err := smtp.NewClient(conn, p.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp handshake failed: %w", err)
	}
	defer func() { _ = client.Close() }()

	if p.Port != 465 {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("smtp STARTTLS failed: %w", err)
			}
		}
	}

	auth := smtp.PlainAuth("", p.Username, p.Password, p.Host)
	if err := client.Auth(auth); err != nil {
		return fmt.Errorf("smtp auth failed: %w", err)
	}

	if err := client.Mail(p.From); err != nil {
		return fmt.Errorf("smtp MAIL FROM failed: %w", err)
	}

	recipients := append([]string{}, p.To...)
	recipients = append(recipients, p.CC...)
	for _, rcpt := range recipients {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("smtp RCPT TO %s failed: %w", rcpt, err)
		}
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA failed: %w", err)
	}
	if _, err := w.Write(p.RawMessage); err != nil {
		_ = w.Close()
		return fmt.Errorf("smtp write body failed: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp close data failed: %w", err)
	}

	_ = client.Quit()
	return nil
}

func parseAddressCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func sanitizeHeader(s string) string {
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\n", "")
	return strings.TrimSpace(s)
}

func generateMessageID(from string) string {
	domain := "ekken.local"
	if idx := strings.LastIndex(from, "@"); idx != -1 && idx+1 < len(from) {
		domain = strings.TrimSpace(from[idx+1:])
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("<%d.%s@%s>", time.Now().UnixNano(), hex.EncodeToString(b[:]), domain)
}
