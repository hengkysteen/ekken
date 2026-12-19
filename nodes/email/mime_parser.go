package email

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"strings"
)

// EmailAttachment represents metadata for an email attachment.
type EmailAttachment struct {
	Filename string `json:"filename"`
	MimeType string `json:"mime_type"`
	Size     int    `json:"size"`
}

// ParsedEmail is the structured JSON payload emitted for an incoming email.
type ParsedEmail struct {
	UID         uint32            `json:"uid"`
	MessageID   string            `json:"message_id"`
	From        string            `json:"from"`
	FromName    string            `json:"from_name"`
	FromAddress string            `json:"from_address"`
	To          []string          `json:"to"`
	Subject     string            `json:"subject"`
	Date        string            `json:"date"`
	Text        string            `json:"text"`
	HTML        string            `json:"html"`
	Attachments []EmailAttachment `json:"attachments"`
}

func parseRawEmail(uid uint32, raw []byte) (*ParsedEmail, error) {
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}

	decoder := new(mime.WordDecoder)
	decodeHeader := func(s string) string {
		if s == "" {
			return ""
		}
		if decoded, decErr := decoder.DecodeHeader(s); decErr == nil {
			return decoded
		}
		return s
	}

	parsed := &ParsedEmail{
		UID:         uid,
		MessageID:   strings.TrimSpace(msg.Header.Get("Message-ID")),
		From:        decodeHeader(strings.TrimSpace(msg.Header.Get("From"))),
		Subject:     decodeHeader(strings.TrimSpace(msg.Header.Get("Subject"))),
		Date:        strings.TrimSpace(msg.Header.Get("Date")),
		To:          []string{},
		Attachments: []EmailAttachment{},
	}

	if fromAddr, parseErr := mail.ParseAddress(msg.Header.Get("From")); parseErr == nil {
		parsed.FromName = decodeHeader(fromAddr.Name)
		parsed.FromAddress = fromAddr.Address
	} else {
		parsed.FromAddress = parsed.From
	}

	if toList, parseErr := mail.ParseAddressList(msg.Header.Get("To")); parseErr == nil {
		for _, addr := range toList {
			parsed.To = append(parsed.To, addr.Address)
		}
	} else if rawTo := strings.TrimSpace(msg.Header.Get("To")); rawTo != "" {
		parsed.To = append(parsed.To, rawTo)
	}

	contentType := msg.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "text/plain; charset=utf-8"
	}
	transferEnc := msg.Header.Get("Content-Transfer-Encoding")
	extractBodyParts(contentType, transferEnc, msg.Body, parsed, decoder)

	parsed.Text = strings.TrimSpace(parsed.Text)
	parsed.HTML = strings.TrimSpace(parsed.HTML)
	return parsed, nil
}

func extractBodyParts(contentType, transferEncoding string, body io.Reader, out *ParsedEmail, decoder *mime.WordDecoder) {
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		data, _ := readDecoded(body, transferEncoding)
		if out.Text == "" {
			out.Text = string(data)
		}
		return
	}

	mediaType = strings.ToLower(mediaType)
	if strings.HasPrefix(mediaType, "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			return
		}
		mr := multipart.NewReader(body, boundary)
		for {
			part, partErr := mr.NextPart()
			if partErr != nil {
				break
			}
			partCT := part.Header.Get("Content-Type")
			if partCT == "" {
				partCT = "text/plain; charset=utf-8"
			}
			partEnc := part.Header.Get("Content-Transfer-Encoding")
			disp := part.Header.Get("Content-Disposition")
			filename := part.FileName()
			if filename != "" && decoder != nil {
				if dec, decErr := decoder.DecodeHeader(filename); decErr == nil {
					filename = dec
				}
			}

			isAttachment := filename != "" || strings.HasPrefix(strings.ToLower(strings.TrimSpace(disp)), "attachment")
			if isAttachment {
				data, _ := readDecoded(part, partEnc)
				partMedia, _, _ := mime.ParseMediaType(partCT)
				if partMedia == "" {
					partMedia = "application/octet-stream"
				}
				out.Attachments = append(out.Attachments, EmailAttachment{
					Filename: filename,
					MimeType: strings.ToLower(partMedia),
					Size:     len(data),
				})
				_ = part.Close()
				continue
			}

			extractBodyParts(partCT, partEnc, part, out, decoder)
			_ = part.Close()
		}
		return
	}

	data, _ := readDecoded(body, transferEncoding)
	switch mediaType {
	case "text/plain":
		if out.Text == "" {
			out.Text = string(data)
		}
	case "text/html":
		if out.HTML == "" {
			out.HTML = string(data)
		}
	}
}

func readDecoded(r io.Reader, transferEncoding string) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(transferEncoding)) {
	case "base64":
		return io.ReadAll(base64.NewDecoder(base64.StdEncoding, r))
	case "quoted-printable":
		return io.ReadAll(quotedprintable.NewReader(r))
	default:
		return io.ReadAll(r)
	}
}
