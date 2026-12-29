package telegram

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

const pairingTimeout = 5 * time.Minute

type pairingStatus struct {
	State     string `json:"status"`
	Error     string `json:"error,omitempty"`
	QRVersion int    `json:"qr_version,omitempty"`
}

type pairing struct {
	cancel    context.CancelFunc
	done      chan struct{}
	passwords chan string
	mu        sync.Mutex
	status    pairingStatus
	qr        string
	expires   time.Time
}

func (p *pairing) snapshot() (pairingStatus, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	status, qr := p.status, p.qr
	if !time.Now().Before(p.expires) {
		status.QRVersion, qr = 0, ""
	}
	return status, qr
}

func (p *pairing) showQR(_ context.Context, token qrlogin.Token) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status.State = "Pairing"
	p.status.QRVersion++
	p.qr, p.expires = token.URL(), token.Expires()
	return nil
}

func (p *pairing) waitPassword(ctx context.Context, warning string) (string, error) {
	p.mu.Lock()
	p.status = pairingStatus{State: "PasswordRequired", Error: warning}
	p.qr = ""
	p.mu.Unlock()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case password := <-p.passwords:
		return password, nil
	}
}

func (p *pairing) submitPassword(password string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.status.State != "PasswordRequired" {
		return false
	}
	select {
	case p.passwords <- password:
		p.status = pairingStatus{State: "Verifying"}
		return true
	default:
		return false
	}
}

func (p *pairing) finish(status pairingStatus) {
	p.mu.Lock()
	p.status = status
	p.qr = ""
	// Drop an unconsumed password on cancellation.
	select {
	case <-p.passwords:
	default:
	}
	p.mu.Unlock()
}

func (m *manager) runPairing(ctx context.Context, id, reconnect string, p *pairing) {
	defer close(p.done)
	defer p.cancel()

	dispatcher := tg.NewUpdateDispatcher()
	loggedIn := qrlogin.OnLoginToken(dispatcher)
	memory := &session.StorageMemory{}
	client := telegram.NewClient(m.appID, m.appHash, telegram.Options{
		SessionStorage: memory,
		UpdateHandler:  dispatcher,
		Device:         telegram.DeviceConfig{DeviceModel: "Ekken"},
	})
	err := client.Run(ctx, func(ctx context.Context) error {
		login := qrlogin.NewQR(client.API(), m.appID, m.appHash, qrlogin.Options{
			Migrate: client.MigrateTo,
			Password: func(ctx context.Context) (string, error) {
				return p.waitPassword(ctx, "")
			},
		})
		authorization, err := login.Auth(ctx, loggedIn, p.showQR)
		for errors.Is(err, auth.ErrPasswordInvalid) {
			password, waitErr := p.waitPassword(ctx, "Incorrect Telegram password. Try again.")
			if waitErr != nil {
				return waitErr
			}
			authorization, err = client.Auth().Password(ctx, password)
		}
		if err != nil {
			return err
		}
		user, ok := authorization.User.(*tg.User)
		if !ok || user.Bot {
			return errors.New("Telegram user account required")
		}
		data, err := memory.LoadSession(ctx)
		if err != nil {
			return err
		}
		defer clear(data)
		if err := m.saveSession(ctx, id, reconnect, user.ID, data); err != nil {
			if ctx.Err() == nil {
				logoutCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				_, _ = client.API().AuthLogOut(logoutCtx)
				cancel()
			}
			return err
		}
		return nil
	})
	if err == nil {
		p.finish(pairingStatus{State: "Connected"})
		return
	}
	message := "Telegram pairing failed. Start a new session and try again."
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		message = "Telegram pairing expired. Start a new session."
	case errors.Is(err, errAccountConnected), errors.Is(err, errDifferentAccount), errors.Is(err, errReconnect):
		message = err.Error()
	case tgerr.Is(err, "API_ID_INVALID", "API_ID_PUBLISHED_FLOOD"):
		message = "Telegram rejected the configured app credentials."
	}
	p.finish(pairingStatus{State: "Failed", Error: message})
}
