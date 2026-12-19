package email

import (
	"fmt"
	"strings"

	"ekken/internal/features/workflow/node"
)

const (
	providerGmail  = "gmail"
	providerYahoo  = "yahoo"
	providerICloud = "icloud"
	providerZoho   = "zoho"
	providerCustom = "custom"
)

type providerPreset struct {
	IMAPHost string
	IMAPPort int
	SMTPHost string
	SMTPPort int
}

var providerPresets = map[string]providerPreset{
	providerGmail: {
		IMAPHost: "imap.gmail.com",
		IMAPPort: 993,
		SMTPHost: "smtp.gmail.com",
		SMTPPort: 587,
	},
	providerYahoo: {
		IMAPHost: "imap.mail.yahoo.com",
		IMAPPort: 993,
		SMTPHost: "smtp.mail.yahoo.com",
		SMTPPort: 587,
	},
	providerICloud: {
		IMAPHost: "imap.mail.me.com",
		IMAPPort: 993,
		SMTPHost: "smtp.mail.me.com",
		SMTPPort: 587,
	},
	providerZoho: {
		IMAPHost: "imap.zoho.com",
		IMAPPort: 993,
		SMTPHost: "smtp.zoho.com",
		SMTPPort: 587,
	},
}

var providerOptions = []map[string]any{
	{"label": "Gmail", "value": providerGmail},
	{"label": "Yahoo Mail", "value": providerYahoo},
	{"label": "iCloud Mail", "value": providerICloud},
	{"label": "Zoho Mail", "value": providerZoho},
	{"label": "Custom IMAP / SMTP", "value": providerCustom},
}

func resolveIMAPServer(action node.Action, vars map[string]any) (host string, port int, err error) {
	provider := strings.ToLower(strings.TrimSpace(stringField(action, "provider")))
	if provider == "" {
		provider = providerGmail
	}
	if preset, ok := providerPresets[provider]; ok {
		return preset.IMAPHost, preset.IMAPPort, nil
	}
	host = strings.TrimSpace(node.ParseTemplate(stringField(action, "imap_host"), vars))
	port = intField(action, "imap_port", 993)
	if host == "" {
		return "", 0, fmt.Errorf("imap_host is required for custom provider")
	}
	if port <= 0 {
		port = 993
	}
	return host, port, nil
}

func resolveSMTPServer(action node.Action, vars map[string]any) (host string, port int, err error) {
	provider := strings.ToLower(strings.TrimSpace(stringField(action, "provider")))
	if provider == "" {
		provider = providerGmail
	}
	if preset, ok := providerPresets[provider]; ok {
		return preset.SMTPHost, preset.SMTPPort, nil
	}
	host = strings.TrimSpace(node.ParseTemplate(stringField(action, "smtp_host"), vars))
	port = intField(action, "smtp_port", 587)
	if host == "" {
		return "", 0, fmt.Errorf("smtp_host is required for custom provider")
	}
	if port <= 0 {
		port = 587
	}
	return host, port, nil
}

func normalizeAppPassword(provider, password string) string {
	if strings.ToLower(strings.TrimSpace(provider)) == providerGmail {
		// Google displays App Passwords grouped in 4-letter blocks separated by spaces.
		return strings.ReplaceAll(strings.TrimSpace(password), " ", "")
	}
	return password
}

func stringField(action node.Action, key string) string {
	val, _ := node.FieldValue(action, key).(string)
	return val
}

func boolField(action node.Action, key string) bool {
	val, _ := node.FieldValue(action, key).(bool)
	return val
}

func intField(action node.Action, key string, fallback int) int {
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
