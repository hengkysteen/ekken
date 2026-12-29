package telegram

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram/auth"
)

var (
	errConfig           = errors.New("Telegram pairing is unavailable in this Ekken build")
	errReconnect        = errors.New("Telegram session unavailable. Reconnect your account from Credentials")
	errAccountConnected = errors.New("This Telegram account is already connected. Use Reconnect on its existing credential")
	errDifferentAccount = errors.New("Scan the QR code with the Telegram account linked to this credential")
)

type manager struct {
	appID   int
	appHash string
	store   *sessionStore

	mu       sync.Mutex
	pairings map[string]*pairing
	clients  map[string]*account
}

func newManager(appID int, appHash string, store *sessionStore) *manager {
	return &manager{
		appID: appID, appHash: appHash, store: store,
		pairings: make(map[string]*pairing), clients: make(map[string]*account),
	}
}

func (m *manager) startPairing(ctx context.Context, id, reconnect string) error {
	if m.appID <= 0 || m.appHash == "" {
		return errConfig
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.pairings[id]; exists {
		return nil
	}
	if _, err := m.store.userID(ctx, id); !errors.Is(err, session.ErrNotFound) {
		if err != nil {
			return err
		}
		return errAccountConnected
	}
	if reconnect != "" {
		if _, err := m.store.userID(ctx, reconnect); err != nil {
			return telegramError(err)
		}
	}
	if err := m.store.discardUnclaimed(ctx); err != nil {
		return err
	}

	runCtx, cancel := context.WithTimeout(context.Background(), pairingTimeout)
	p := &pairing{
		cancel:    cancel,
		done:      make(chan struct{}),
		passwords: make(chan string, 1),
		status:    pairingStatus{State: "Pairing"},
	}
	m.pairings[id] = p
	go m.runPairing(runCtx, id, reconnect, p)
	time.AfterFunc(2*pairingTimeout, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.pairings[id] == p {
			delete(m.pairings, id)
		}
	})
	return nil
}

func (m *manager) saveSession(ctx context.Context, id, reconnect string, userID int64, data []byte) error {
	if reconnect == "" {
		created, err := m.store.create(ctx, id, userID, data)
		if err == nil && !created {
			return errAccountConnected
		}
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	linked, err := m.store.userID(ctx, reconnect)
	if err != nil {
		return telegramError(err)
	}
	if linked != userID {
		return errDifferentAccount
	}
	if a := m.clients[reconnect]; a != nil {
		a.cancel()
		<-a.done
		delete(m.clients, reconnect)
	}
	return (accountStorage{sessionStore: m.store, id: reconnect}).StoreSession(ctx, data)
}

func (m *manager) pairing(id string) *pairing {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pairings[id]
}

func (m *manager) remove(id string, pairingOnly bool) error {
	if id == "" || m.store == nil {
		return nil
	}
	p := m.pairing(id)
	if p != nil {
		p.cancel()
		<-p.done
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.pairings[id] == p {
		delete(m.pairings, id)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	removed, err := m.store.remove(ctx, id, pairingOnly)
	if account := m.clients[id]; removed && account != nil {
		account.cancel()
		delete(m.clients, id)
	}
	return err
}

func (m *manager) account(ctx context.Context, id string) (*account, error) {
	if m.appID <= 0 || m.appHash == "" {
		return nil, errConfig
	}
	m.mu.Lock()
	a := m.clients[id]
	if a == nil {
		runCtx, cancel := context.WithCancel(context.Background())
		a = &account{
			cancel:    cancel,
			ready:     make(chan struct{}),
			done:      make(chan struct{}),
			listeners: make(map[chan incomingMessage]int64),
			seen:      make(map[messageKey]struct{}),
		}
		m.clients[id] = a
		go func() {
			a.err = telegramError(m.runAccount(runCtx, id, a))
			if a.err == nil {
				a.err = errReconnect
			}
			close(a.done)
			cancel()
			m.mu.Lock()
			if m.clients[id] == a {
				delete(m.clients, id)
			}
			m.mu.Unlock()
		}()
	}
	m.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-a.done:
		return nil, a.err
	case <-a.ready:
		return a, nil
	}
}

func telegramError(err error) error {
	if errors.Is(err, session.ErrNotFound) || auth.IsUnauthorized(err) {
		return errReconnect
	}
	return err
}
