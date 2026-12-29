package telegram

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"ekken/internal/config"
	"ekken/internal/db"
	"ekken/internal/features/credential"
	"ekken/internal/features/workflow/node"

	"github.com/gin-gonic/gin"
	"github.com/gotd/td/bin"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgmock"
)

func TestTelegramCredentialSession(t *testing.T) {
	previousRegistry := credential.GlobalConnectorRegistry
	credential.GlobalConnectorRegistry = credential.NewConnectorRegistry()
	t.Cleanup(func() { credential.GlobalConnectorRegistry = previousRegistry })

	dir := t.TempDir()
	database, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	t.Setenv("EKKEN_TELEGRAM_API_ID", "1")
	t.Setenv("EKKEN_TELEGRAM_API_HASH", "test")
	m := &Module{}
	cfg := config.Config{DataDir: dir, Mode: "development"}
	if err := m.Init(database, cfg); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	const id = "conn_00000000000000000000000000000000"
	if err := m.manager.saveSession(ctx, id, "", 15, []byte("auth-key")); err != nil {
		t.Fatal(err)
	}
	if err := m.manager.saveSession(ctx, "duplicate", "", 15, []byte("auth-key")); !errors.Is(err, errAccountConnected) {
		t.Fatalf("duplicate pairing: %v", err)
	}
	var stored []byte
	if err := database.Conn().QueryRow("SELECT data FROM telegram_sessions WHERE id = ?", id).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if string(stored) == "auth-key" {
		t.Fatal("session was stored in plaintext")
	}

	// Reopening the store with the same data directory models a server restart.
	if err := m.Init(database, cfg); err != nil {
		t.Fatal(err)
	}
	storage := accountStorage{sessionStore: m.manager.store, id: id}
	got, err := storage.LoadSession(ctx)
	if err != nil || string(got) != "auth-key" {
		t.Fatalf("session after restart: %q, %v", got, err)
	}

	repository, err := credential.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	service := credential.New(repository)
	item, err := service.Create(credential.Credential{
		Name: "Telegram", Key: "telegram", Value: id, Type: "connector",
		Meta: map[string]any{"provider": provider, "session_id": id},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.manager.saveSession(ctx, "attempt", id, 17, []byte("other-account")); !errors.Is(err, errDifferentAccount) {
		t.Fatalf("reconnect with a different account: %v", err)
	}
	if err := m.manager.saveSession(ctx, "attempt", id, 15, []byte("new-auth-key")); err != nil {
		t.Fatal(err)
	}
	got, err = storage.LoadSession(ctx)
	if err != nil || string(got) != "new-auth-key" {
		t.Fatalf("session after reconnect: %q, %v", got, err)
	}
	if err := credential.GlobalConnectorRegistry.Cancel(provider, id); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.LoadSession(ctx); err != nil {
		t.Fatalf("cancel removed an already saved credential session: %v", err)
	}
	if err := service.Delete(item.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.LoadSession(ctx); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("session after credential deletion: %v", err)
	}
	if err := m.manager.saveSession(ctx, id, "", 15, []byte("unsaved")); err != nil {
		t.Fatal(err)
	}
	if err := credential.GlobalConnectorRegistry.Cancel(provider, id); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.LoadSession(ctx); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("orphaned session after cancel: %v", err)
	}
}

func TestPairingQRRotationAndPassword(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &Module{manager: newManager(1, "test", nil)}
		p := &pairing{passwords: make(chan string, 1)}
		m.manager.pairings["pair"] = p
		router := gin.New()
		m.RegisterRoutes(router.Group("/api"))
		fetchQR := func(version string) int {
			resp := httptest.NewRecorder()
			router.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/telegram/qr?session=pair&v="+version, nil))
			return resp.Code
		}
		_ = p.showQR(t.Context(), qrlogin.NewToken([]byte("first"), int(time.Now().Add(time.Second).Unix())))
		if got := fetchQR("1"); got != http.StatusOK {
			t.Fatalf("initial QR status = %d", got)
		}
		time.Sleep(time.Second)
		if got := fetchQR("1"); got != http.StatusNotFound {
			t.Fatalf("expired QR status = %d", got)
		}
		_ = p.showQR(t.Context(), qrlogin.NewToken([]byte("second"), int(time.Now().Add(time.Second).Unix())))
		if old, current := fetchQR("1"), fetchQR("2"); old != http.StatusNotFound || current != http.StatusOK {
			t.Fatalf("rotated QR statuses = %d, %d", old, current)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		first := make(chan string, 1)
		done := make(chan error, 1)
		go func() {
			password, _ := p.waitPassword(ctx, "")
			first <- password
			_, err := p.waitPassword(ctx, "Incorrect password")
			done <- err
		}()
		synctest.Wait()
		status, qr := p.snapshot()
		if status.State != "PasswordRequired" || qr != "" || !p.submitPassword("test-password") {
			t.Fatal("pairing did not request a password")
		}
		synctest.Wait()
		if got := <-first; got != "test-password" {
			t.Fatal("password was not delivered to pairing")
		}
		if status, _ := p.snapshot(); status.State != "PasswordRequired" || status.Error == "" {
			t.Fatal("pairing did not request a retry")
		}
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled pairing: %v", err)
		}
	})
}

func TestTelegramSend(t *testing.T) {
	mock := tgmock.New(t)
	raw := tg.NewClient(mock)
	account := &account{raw: raw, peers: (peers.Options{}).Build(raw)}
	user := &tg.User{ID: 15, FirstName: "Test"}
	user.SetAccessHash(120)
	user.SetUsername("example")
	mock.ExpectCall(&tg.ContactsResolveUsernameRequest{Username: "example"}).ThenResult(&tg.ContactsResolvedPeer{
		Peer: &tg.PeerUser{UserID: user.ID}, Users: []tg.UserClass{user},
	})
	mock.ExpectFunc(func(req bin.Encoder) {
		send, ok := req.(*tg.MessagesSendMessageRequest)
		if !ok {
			t.Fatalf("unexpected Telegram request: %T", req)
		}
		peer, ok := send.Peer.(*tg.InputPeerUser)
		if !ok || peer.UserID != user.ID || peer.AccessHash != 120 || send.Message != "hello" {
			t.Fatalf("unexpected send request: %+v", send)
		}
	}).ThenResult(&tg.UpdateShortSentMessage{ID: 23})
	chat, msg, err := account.send(t.Context(), "https://t.me/example", "hello")
	if err != nil || chat != 15 || msg != 23 {
		t.Fatalf("send result = %d, %d, %v", chat, msg, err)
	}
}

func TestTelegramIncomingFilterDeduplicationAndStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &account{selfID: 15, seen: make(map[messageKey]struct{}), listeners: make(map[chan incomingMessage]int64)}
		msg := &tg.Message{ID: 4, PeerID: &tg.PeerChannel{ChannelID: 42}, Message: "news"}
		chat := int64(-1000000000042)
		filtered, stopFiltered := a.subscribe(chat)
		defer stopFiltered()
		a.receive(&tg.Message{ID: 4, PeerID: &tg.PeerChat{ChatID: 42}})
		a.receive(&tg.Message{ID: 4, PeerID: msg.PeerID, Out: true})
		a.receive(&tg.Message{ID: 4, PeerID: msg.PeerID, FromID: &tg.PeerUser{UserID: a.selfID}})
		select {
		case unexpected := <-filtered:
			t.Fatalf("unexpected message: %+v", unexpected)
		default:
		}
		a.receive(msg)
		if got := <-filtered; got.ChatID != chat || got.SenderID != chat || got.MessageID != 4 || got.Text != "news" {
			t.Fatalf("channel update = %+v", got)
		}
		next, unsubscribe := a.subscribe(0)
		defer unsubscribe()
		a.receive(msg)
		select {
		case <-next:
			t.Fatal("replayed Telegram update was delivered again")
		default:
		}

		const sessionID = "conn_00000000000000000000000000000000"
		a.ready = make(chan struct{})
		close(a.ready)
		previous := module.manager
		module.manager = newManager(1, "test", nil)
		module.manager.clients[sessionID] = a
		defer func() { module.manager = previous }()
		trigger := &executor{run: waitForMessage, action: node.Action{
			Fields: []node.NodeField{{Key: "credential", Value: sessionID}},
		}}
		stop := make(chan struct{})
		done := make(chan error, 1)
		go func() {
			_, err := trigger.Execute(&node.NodeContext{Context: t.Context(), Stop: stop})
			done <- err
		}()
		synctest.Wait()
		close(stop)
		if err := <-done; !errors.Is(err, node.ErrNodeStopped) {
			t.Fatalf("waiting trigger returned %v on stop", err)
		}
		if got := len(a.listeners); got != 1 {
			t.Fatalf("cancelled trigger left a listener registered: %d", got)
		}
	})
}
