package email

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// imapDialer allows tests to inject an in-memory connection (e.g. net.Pipe).
var imapDialer = func(ctx context.Context, host string, port int) (net.Conn, error) {
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 15 * time.Second},
		Config:    &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12},
	}
	return dialer.DialContext(ctx, "tcp", addr)
}

var (
	reUIDNext  = regexp.MustCompile(`(?i)\[UIDNEXT\s+(\d+)\]`)
	reExists   = regexp.MustCompile(`(?i)^\*\s+(\d+)\s+EXISTS`)
	reLiteral  = regexp.MustCompile(`\{(\d+)\}$`)
	reFetchUID = regexp.MustCompile(`(?i)\bUID\s+(\d+)`)
)

type imapClient struct {
	conn   net.Conn
	reader *bufio.Reader
	writer *bufio.Writer
	tagSeq atomic.Uint64
}

type mailboxInfo struct {
	Exists  uint32
	UIDNext uint32
}

func dialIMAP(ctx context.Context, host string, port int) (*imapClient, error) {
	conn, err := imapDialer(ctx, host, port)
	if err != nil {
		return nil, fmt.Errorf("imap dial %s:%d failed: %w", host, port, err)
	}

	c := &imapClient{
		conn:   conn,
		reader: bufio.NewReaderSize(conn, 64*1024),
		writer: bufio.NewWriter(conn),
	}

	// Read server greeting
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	greeting, err := c.readLine()
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("imap greeting failed: %w", err)
	}
	if !strings.HasPrefix(strings.ToUpper(greeting), "* OK") {
		_ = conn.Close()
		return nil, fmt.Errorf("unexpected imap greeting: %s", greeting)
	}

	return c, nil
}

func (c *imapClient) Close() error {
	if c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *imapClient) nextTag() string {
	return fmt.Sprintf("E%04d", c.tagSeq.Add(1))
}

func (c *imapClient) readLine() (string, error) {
	line, err := c.reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func (c *imapClient) writeLine(s string) error {
	if _, err := c.writer.WriteString(s + "\r\n"); err != nil {
		return err
	}
	return c.writer.Flush()
}

func quoteIMAPString(s string) string {
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

func (c *imapClient) runCommand(ctx context.Context, cmd string) ([]string, error) {
	tag := c.nextTag()
	stopWatch := watchContextDeadline(ctx, c.conn)
	defer stopWatch()

	if err := c.writeLine(tag + " " + cmd); err != nil {
		return nil, err
	}

	var untagged []string
	for {
		line, err := c.readLine()
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(line, tag+" ") {
			rest := strings.TrimPrefix(line, tag+" ")
			upper := strings.ToUpper(rest)
			if strings.HasPrefix(upper, "OK") {
				return untagged, nil
			}
			return nil, fmt.Errorf("imap command failed: %s", rest)
		}
		untagged = append(untagged, line)
	}
}

func (c *imapClient) Login(ctx context.Context, user, pass string) error {
	_, err := c.runCommand(ctx, fmt.Sprintf("LOGIN %s %s", quoteIMAPString(user), quoteIMAPString(pass)))
	return err
}

func (c *imapClient) Select(ctx context.Context, mailbox string) (mailboxInfo, error) {
	lines, err := c.runCommand(ctx, fmt.Sprintf("SELECT %s", quoteIMAPString(mailbox)))
	if err != nil {
		return mailboxInfo{}, err
	}
	var info mailboxInfo
	for _, line := range lines {
		if m := reUIDNext.FindStringSubmatch(line); len(m) == 2 {
			if v, parseErr := strconv.ParseUint(m[1], 10, 32); parseErr == nil {
				info.UIDNext = uint32(v)
			}
		}
		if m := reExists.FindStringSubmatch(line); len(m) == 2 {
			if v, parseErr := strconv.ParseUint(m[1], 10, 32); parseErr == nil {
				info.Exists = uint32(v)
			}
		}
	}
	return info, nil
}

func (c *imapClient) SearchUIDsFrom(ctx context.Context, minUID uint32) ([]uint32, error) {
	if minUID == 0 {
		minUID = 1
	}
	lines, err := c.runCommand(ctx, fmt.Sprintf("UID SEARCH UID %d:*", minUID))
	if err != nil {
		return nil, err
	}
	var uids []uint32
	for _, line := range lines {
		upper := strings.ToUpper(line)
		if !strings.HasPrefix(upper, "* SEARCH") {
			continue
		}
		fields := strings.Fields(line[len("* SEARCH"):])
		for _, f := range fields {
			if v, parseErr := strconv.ParseUint(f, 10, 32); parseErr == nil {
				uid := uint32(v)
				// Per RFC 3501, UID <n>:* always returns at least the highest UID even if < n.
				if uid >= minUID {
					uids = append(uids, uid)
				}
			}
		}
	}
	return uids, nil
}

func (c *imapClient) FetchRawMessage(ctx context.Context, uid uint32) ([]byte, error) {
	tag := c.nextTag()
	stopWatch := watchContextDeadline(ctx, c.conn)
	defer stopWatch()

	if err := c.writeLine(fmt.Sprintf("%s UID FETCH %d (UID BODY.PEEK[])", tag, uid)); err != nil {
		return nil, err
	}

	var body []byte
	for {
		line, err := c.readLine()
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(line, tag+" ") {
			rest := strings.TrimPrefix(line, tag+" ")
			if strings.HasPrefix(strings.ToUpper(rest), "OK") {
				if len(body) == 0 {
					return nil, fmt.Errorf("imap fetch uid %d returned empty body", uid)
				}
				return body, nil
			}
			return nil, fmt.Errorf("imap fetch uid %d failed: %s", uid, rest)
		}

		// Handle literal {N} at end of untagged FETCH line
		if m := reLiteral.FindStringSubmatch(line); len(m) == 2 {
			size, parseErr := strconv.Atoi(m[1])
			if parseErr == nil && size > 0 {
				buf := make([]byte, size)
				if _, readErr := io.ReadFull(c.reader, buf); readErr != nil {
					return nil, fmt.Errorf("imap read literal (%d bytes) failed: %w", size, readErr)
				}
				// Verify this FETCH response matches requested UID (or accept if UID not on header line)
				if uidMatch := reFetchUID.FindStringSubmatch(line); len(uidMatch) == 2 {
					if gotUID, _ := strconv.ParseUint(uidMatch[1], 10, 32); uint32(gotUID) == uid {
						body = buf
					}
				} else {
					body = buf
				}
				// Read trailing closing parenthesis line of FETCH response
				_, _ = c.readLine()
			}
		}
	}
}

func (c *imapClient) MarkSeen(ctx context.Context, uid uint32) error {
	_, err := c.runCommand(ctx, fmt.Sprintf(`UID STORE %d +FLAGS.SILENT (\Seen)`, uid))
	return err
}

// Idle enters IMAP IDLE (RFC 2177) and waits until either:
// - the server pushes a new message (* N EXISTS), returning (true, nil),
// - maxDuration elapses (cleanly exits IDLE via DONE), returning (false, nil), or
// - ctx is cancelled, returning (false, ctx.Err()).
func (c *imapClient) Idle(ctx context.Context, maxDuration time.Duration) (bool, error) {
	tag := c.nextTag()
	if err := c.writeLine(tag + " IDLE"); err != nil {
		return false, err
	}

	// Wait for continuation "+ idling"
	_ = c.conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	contLine, err := c.readLine()
	_ = c.conn.SetReadDeadline(time.Time{})
	if err != nil {
		return false, fmt.Errorf("imap idle continuation failed: %w", err)
	}
	if !strings.HasPrefix(contLine, "+") {
		return false, fmt.Errorf("imap idle rejected: %s", contLine)
	}

	idleCtx, cancelIdle := context.WithTimeout(ctx, maxDuration)
	defer cancelIdle()

	// Unblock reader when idleCtx expires or parent ctx is cancelled
	doneCh := make(chan struct{})
	go func() {
		select {
		case <-idleCtx.Done():
			_ = c.conn.SetReadDeadline(time.Now())
		case <-doneCh:
		}
	}()

	hasNew := false
	for {
		line, readErr := c.readLine()
		if readErr != nil {
			close(doneCh)
			_ = c.conn.SetReadDeadline(time.Time{})

			// If parent ctx was cancelled (workflow stopped), abort immediately
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			// If our refresh timeout elapsed, exit IDLE cleanly with DONE
			if idleCtx.Err() != nil {
				if err := c.finishIdle(tag); err != nil {
					return false, err
				}
				return false, nil
			}
			return false, readErr
		}

		if reExists.MatchString(line) {
			hasNew = true
			break
		}
		if strings.HasPrefix(line, tag+" ") {
			close(doneCh)
			_ = c.conn.SetReadDeadline(time.Time{})
			return hasNew, nil
		}
	}

	close(doneCh)
	_ = c.conn.SetReadDeadline(time.Time{})
	if err := c.finishIdle(tag); err != nil {
		return hasNew, err
	}
	return hasNew, nil
}

func (c *imapClient) finishIdle(tag string) error {
	_ = c.conn.SetDeadline(time.Now().Add(10 * time.Second))
	defer c.conn.SetDeadline(time.Time{})

	if err := c.writeLine("DONE"); err != nil {
		return err
	}
	for {
		line, err := c.readLine()
		if err != nil {
			return err
		}
		if strings.HasPrefix(line, tag+" ") {
			return nil
		}
	}
}

func (c *imapClient) Logout() {
	if c.conn == nil {
		return
	}
	_ = c.conn.SetDeadline(time.Now().Add(2 * time.Second))
	_ = c.writeLine(c.nextTag() + " LOGOUT")
	_ = c.conn.Close()
}

func watchContextDeadline(ctx context.Context, conn net.Conn) func() {
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.SetDeadline(time.Now())
		case <-done:
		}
	}()
	return func() {
		close(done)
		_ = conn.SetDeadline(time.Time{})
	}
}
