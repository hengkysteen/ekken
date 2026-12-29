package botfather

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

type update struct {
	ID      int64    `json:"update_id"`
	Message *message `json:"message"`
}

type pollCursor struct {
	active bool
	offset int64
	seenAt time.Time
}

var botCursors = struct {
	sync.Mutex
	byID map[string]*pollCursor
}{byID: make(map[string]*pollCursor)}

// Telegram may assign a random update ID after a week without updates. Forget
// the old offset once Telegram's 24-hour retention window has passed.
const cursorLifetime = 48 * time.Hour

func acquireCursor(botID string) (*pollCursor, func(), error) {
	botCursors.Lock()
	defer botCursors.Unlock()
	now := time.Now()
	for id, cursor := range botCursors.byID {
		if !cursor.active && now.Sub(cursor.seenAt) >= cursorLifetime {
			delete(botCursors.byID, id)
		}
	}
	cursor := botCursors.byID[botID]
	if cursor == nil {
		cursor = &pollCursor{}
		botCursors.byID[botID] = cursor
	}
	if cursor.active {
		return nil, nil, fmt.Errorf("a BotFather Incoming node is already listening for this bot")
	}
	cursor.active = true
	return cursor, func() {
		botCursors.Lock()
		defer botCursors.Unlock()
		cursor.active = false
	}, nil
}

func (api botAPI) waitForMessage(ctx context.Context, token string) (map[string]any, error) {
	botID, _, _ := strings.Cut(token, ":")
	cursor, release, err := acquireCursor(botID)
	if err != nil {
		return nil, err
	}
	defer release()
	for {
		if time.Since(cursor.seenAt) >= cursorLifetime {
			cursor.offset = 0
		}
		var updates []update
		err := api.call(ctx, token, "getUpdates", map[string]any{
			"offset": cursor.offset, "limit": 1, "timeout": 30,
			"allowed_updates": []string{"message"},
		}, &updates)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, event := range updates {
			if event.ID < cursor.offset {
				continue
			}
			cursor.offset = event.ID + 1
			cursor.seenAt = time.Now()
			if event.Message != nil {
				output := event.Message.output()
				output["update_id"] = event.ID
				return output, nil
			}
		}
	}
}
