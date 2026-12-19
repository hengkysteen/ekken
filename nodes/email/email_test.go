package email

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"ekken/internal/features/workflow/node"
)

func TestNodeRegistrations(t *testing.T) {
	if _, ok := node.GlobalRegistry.GetSpec("email_incoming"); !ok {
		t.Fatal("expected email_incoming node to be registered")
	}
	if _, ok := node.GlobalRegistry.GetSpec("email"); !ok {
		t.Fatal("expected email node to be registered")
	}
}

func TestParseRawEmail_MultipartAndAttachments(t *testing.T) {
	raw := strings.Join([]string{
		"From: =?UTF-8?B?Qm9zcyBLYW50b3I=?= <boss@example.com>",
		"To: user@gmail.com, team@example.com",
		"Subject: =?UTF-8?Q?Invoice_=23123_Bulan_Ini?=",
		"Message-ID: <msg-123@example.com>",
		"Date: Tue, 16 Dec 2026 08:00:00 +0700",
		"MIME-Version: 1.0",
		`Content-Type: multipart/mixed; boundary="outer"`,
		"",
		"--outer",
		`Content-Type: multipart/alternative; boundary="inner"`,
		"",
		"--inner",
		"Content-Type: text/plain; charset=utf-8",
		"Content-Transfer-Encoding: quoted-printable",
		"",
		"Halo=20dunia!",
		"--inner",
		"Content-Type: text/html; charset=utf-8",
		"",
		"<p>Halo dunia!</p>",
		"--inner--",
		"--outer",
		`Content-Type: application/pdf; name="invoice.pdf"`,
		`Content-Disposition: attachment; filename="invoice.pdf"`,
		"Content-Transfer-Encoding: base64",
		"",
		"JVBERi0xLjQK",
		"--outer--",
	}, "\r\n")

	parsed, err := parseRawEmail(42, []byte(raw))
	if err != nil {
		t.Fatalf("parseRawEmail failed: %v", err)
	}
	if parsed.UID != 42 {
		t.Fatalf("expected UID 42, got %d", parsed.UID)
	}
	if parsed.FromName != "Boss Kantor" || parsed.FromAddress != "boss@example.com" {
		t.Fatalf("unexpected from: name=%q addr=%q", parsed.FromName, parsed.FromAddress)
	}
	if parsed.Subject != "Invoice #123 Bulan Ini" {
		t.Fatalf("unexpected subject: %q", parsed.Subject)
	}
	if parsed.MessageID != "<msg-123@example.com>" {
		t.Fatalf("unexpected message_id: %q", parsed.MessageID)
	}
	if parsed.Text != "Halo dunia!" {
		t.Fatalf("unexpected text body: %q", parsed.Text)
	}
	if parsed.HTML != "<p>Halo dunia!</p>" {
		t.Fatalf("unexpected html body: %q", parsed.HTML)
	}
	if len(parsed.To) != 2 || parsed.To[0] != "user@gmail.com" {
		t.Fatalf("unexpected to list: %v", parsed.To)
	}
	if len(parsed.Attachments) != 1 || parsed.Attachments[0].Filename != "invoice.pdf" || parsed.Attachments[0].Size != 9 {
		t.Fatalf("unexpected attachments: %+v", parsed.Attachments)
	}
}

func TestEmailIncoming_RealtimeIdleAndStop(t *testing.T) {
	origDialer := imapDialer
	defer func() { imapDialer = origDialer }()

	sampleRaw := "From: alerts@bank.com\r\nTo: me@gmail.com\r\nSubject: OTP Code 998877\r\nMessage-ID: <otp-1@bank.com>\r\n\r\nYour code is 998877"

	var markedSeen bool
	var mu sync.Mutex

	imapDialer = func(ctx context.Context, host string, port int) (net.Conn, error) {
		clientConn, serverConn := net.Pipe()
		go func() {
			defer serverConn.Close()
			r := bufio.NewReader(serverConn)
			write := func(s string) {
				_, _ = serverConn.Write([]byte(s + "\r\n"))
			}

			write("* OK Mock IMAP ready")
			pushed := false
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				line = strings.TrimRight(line, "\r\n")
				parts := strings.SplitN(line, " ", 2)
				if len(parts) < 2 {
					continue
				}
				tag, cmd := parts[0], parts[1]
				upper := strings.ToUpper(cmd)

				switch {
				case strings.HasPrefix(upper, "LOGIN "):
					write(tag + " OK LOGIN completed")
				case strings.HasPrefix(upper, "SELECT "):
					write("* 10 EXISTS")
					write("* OK [UIDNEXT 101] Predicted next UID")
					write(tag + " OK [READ-WRITE] SELECT completed")
				case upper == "IDLE":
					write("+ idling")
					if !pushed {
						pushed = true
						go func() {
							time.Sleep(30 * time.Millisecond)
							write("* 11 EXISTS")
						}()
					}
					// Wait for DONE from client
					for {
						doneLine, err := r.ReadString('\n')
						if err != nil {
							return
						}
						if strings.EqualFold(strings.TrimSpace(doneLine), "DONE") {
							write(tag + " OK IDLE terminated")
							break
						}
					}
				case strings.HasPrefix(upper, "UID SEARCH "):
					write("* SEARCH 101")
					write(tag + " OK SEARCH completed")
				case strings.HasPrefix(upper, "UID FETCH 101"):
					write(fmt.Sprintf("* 11 FETCH (UID 101 BODY[] {%d}", len(sampleRaw)))
					_, _ = serverConn.Write([]byte(sampleRaw))
					write(")")
					write(tag + " OK FETCH completed")
				case strings.HasPrefix(upper, "UID STORE 101"):
					mu.Lock()
					markedSeen = true
					mu.Unlock()
					write(tag + " OK STORE completed")
				case upper == "LOGOUT":
					write("* BYE logging out")
					write(tag + " OK LOGOUT completed")
					return
				}
			}
		}()
		return clientConn, nil
	}

	stopCh := make(chan struct{})
	exec := &EmailIncomingNode{
		action: node.Action{
			Type: "imap",
			Fields: []node.NodeField{
				{Key: "provider", Value: providerGmail},
				{Key: "email", Value: "me@gmail.com"},
				{Key: "password", Value: "abcd efgh ijkl mnop"},
				{Key: "mailbox", Value: "INBOX"},
				{Key: "from_filter", Value: "@bank.com"},
				{Key: "subject_pattern", Value: `OTP\s+Code`},
				{Key: "mark_as_read", Value: true},
			},
		},
	}

	meta := map[string]any{}
	ctx := &node.NodeContext{
		Context:  context.Background(),
		Stop:     stopCh,
		Metadata: meta,
	}

	res, err := exec.Execute(ctx)
	if err != nil {
		t.Fatalf("Execute failed: %v", err)
	}
	if res.Handle != "success" {
		t.Fatalf("expected handle success, got %q", res.Handle)
	}
	parsed, ok := res.Response.(*ParsedEmail)
	if !ok {
		t.Fatalf("expected *ParsedEmail response, got %T", res.Response)
	}
	if parsed.UID != 101 || parsed.Subject != "OTP Code 998877" || parsed.Text != "Your code is 998877" {
		t.Fatalf("unexpected emitted email: %+v", parsed)
	}

	mu.Lock()
	seen := markedSeen
	mu.Unlock()
	if !seen {
		t.Fatal("expected mark_as_read=true to invoke UID STORE \\Seen")
	}
}

func TestEmailIncoming_RespectsStopDuringIdle(t *testing.T) {
	origDialer := imapDialer
	defer func() { imapDialer = origDialer }()

	imapDialer = func(ctx context.Context, host string, port int) (net.Conn, error) {
		clientConn, serverConn := net.Pipe()
		go func() {
			defer serverConn.Close()
			r := bufio.NewReader(serverConn)
			write := func(s string) {
				_, _ = serverConn.Write([]byte(s + "\r\n"))
			}
			write("* OK Mock IMAP ready")
			for {
				line, err := r.ReadString('\n')
				if err != nil {
					return
				}
				line = strings.TrimRight(line, "\r\n")
				parts := strings.SplitN(line, " ", 2)
				if len(parts) < 2 {
					continue
				}
				tag, cmd := parts[0], parts[1]
				upper := strings.ToUpper(cmd)
				switch {
				case strings.HasPrefix(upper, "LOGIN "):
					write(tag + " OK LOGIN completed")
				case strings.HasPrefix(upper, "SELECT "):
					write("* OK [UIDNEXT 50]")
					write(tag + " OK SELECT completed")
				case upper == "IDLE":
					write("+ idling")
					// Block until client disconnects on stop
					_, _ = r.ReadString('\n')
					return
				}
			}
		}()
		return clientConn, nil
	}

	stopCh := make(chan struct{})
	exec := &EmailIncomingNode{
		action: node.Action{
			Type: "imap",
			Fields: []node.NodeField{
				{Key: "provider", Value: providerGmail},
				{Key: "email", Value: "me@gmail.com"},
				{Key: "password", Value: "abcd efgh ijkl mnop"},
			},
		},
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := exec.Execute(&node.NodeContext{
			Context: context.Background(),
			Stop:    stopCh,
		})
		errCh <- err
	}()

	time.Sleep(50 * time.Millisecond)
	close(stopCh)

	select {
	case err := <-errCh:
		if err != node.ErrNodeStopped {
			t.Fatalf("expected ErrNodeStopped, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for EmailIncoming to stop during IDLE")
	}
}

func TestEmailSend_BuildsPayloadAndStripsGmailSpaces(t *testing.T) {
	origSend := smtpSendFunc
	defer func() { smtpSendFunc = origSend }()

	var captured smtpPayload
	smtpSendFunc = func(ctx context.Context, p smtpPayload) error {
		captured = p
		return nil
	}

	exec := &EmailNode{
		action: node.Action{
			Type: "send",
			Fields: []node.NodeField{
				{Key: "provider", Value: providerGmail},
				{Key: "email", Value: "me@gmail.com"},
				{Key: "password", Value: "abcd efgh ijkl mnop"},
				{Key: "to", Value: "alice@example.com, bob@example.com"},
				{Key: "subject", Value: "Re: Hello"},
				{Key: "body", Value: "Hi from Ekken!"},
				{Key: "reply_to_message_id", Value: "<orig-1@example.com>"},
			},
		},
	}

	res, err := exec.Execute(&node.NodeContext{
		Context: context.Background(),
		Stop:    make(chan struct{}),
	})
	if err != nil {
		t.Fatalf("Execute send failed: %v", err)
	}
	if res.Handle != "success" {
		t.Fatalf("expected handle success, got %q", res.Handle)
	}
	if captured.Host != "smtp.gmail.com" || captured.Port != 587 {
		t.Fatalf("unexpected SMTP server: %s:%d", captured.Host, captured.Port)
	}
	if captured.Password != "abcdefghijklmnop" {
		t.Fatalf("expected Gmail App Password spaces stripped, got %q", captured.Password)
	}
	if len(captured.To) != 2 {
		t.Fatalf("expected 2 recipients, got %v", captured.To)
	}
	raw := string(captured.RawMessage)
	if !strings.Contains(raw, "In-Reply-To: <orig-1@example.com>") || !strings.Contains(raw, "Hi from Ekken!") {
		t.Fatalf("unexpected raw RFC5322 message:\n%s", raw)
	}
}
