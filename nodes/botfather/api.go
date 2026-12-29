package botfather

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type botAPI struct {
	baseURL string
	client  *http.Client
}

var telegramAPI = botAPI{
	baseURL: "https://api.telegram.org",
	client: &http.Client{
		Timeout: 60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	},
}

type message struct {
	ID      int64          `json:"message_id"`
	Chat    chat           `json:"chat"`
	From    map[string]any `json:"from"`
	Text    string         `json:"text"`
	Caption string         `json:"caption"`
}

type chat struct {
	ID int64 `json:"id"`
}

func (m message) output() map[string]any {
	return map[string]any{
		"message_id": m.ID,
		"chat_id":    m.Chat.ID,
		"text":       m.Text,
		"caption":    m.Caption,
		"from":       m.From,
	}
}

func (api botAPI) call(ctx context.Context, token, method string, params any, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("encode Telegram %s request: %w", method, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, api.baseURL+"/bot"+token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("could not build Telegram %s request", method)
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := api.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// HTTP client errors include the request URL, which contains the bot token.
		return fmt.Errorf("could not reach Telegram for %s", method)
	}
	defer res.Body.Close()
	if method == "getUpdates" && res.StatusCode == http.StatusConflict {
		return fmt.Errorf("Telegram polling conflict: disable the bot's webhook or stop the other listener")
	}
	var envelope struct {
		OK          bool            `json:"ok"`
		Result      json.RawMessage `json:"result"`
		Description string          `json:"description"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&envelope); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("invalid Telegram %s response (HTTP %d)", method, res.StatusCode)
	}
	if !envelope.OK || res.StatusCode != http.StatusOK {
		detail := strings.ReplaceAll(envelope.Description, token, "[redacted]")
		if detail == "" {
			detail = http.StatusText(res.StatusCode)
		}
		return fmt.Errorf("Telegram %s failed (HTTP %d): %s", method, res.StatusCode, detail)
	}
	decoder := json.NewDecoder(bytes.NewReader(envelope.Result))
	decoder.UseNumber()
	if err := decoder.Decode(result); err != nil {
		return fmt.Errorf("invalid Telegram %s result", method)
	}
	return nil
}
