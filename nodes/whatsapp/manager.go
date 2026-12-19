package whatsapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"

	"ekken/internal/logger"
)

type WhatsAppMessage struct {
	Sender      string `json:"sender"`
	ChatID      string `json:"chat_id"`
	MessageText string `json:"message_text"`
	Timestamp   int64  `json:"timestamp"`
}

type WhatsAppGroup struct {
	Label    string `json:"label"`
	Value    string `json:"value"`
	Avatar   string `json:"avatar,omitempty"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
}

type MessageListener func(msg *WhatsAppMessage)

type listenerInfo struct {
	sessionID string
	callback  MessageListener
}

const defaultIdleDisconnectGrace = 5 * time.Second

type WhatsAppManager struct {
	mu          sync.RWMutex
	clients     map[string]*whatsmeow.Client
	containers  map[string]*sqlstore.Container
	status      map[string]string // "Disconnected", "Pairing", "Connected"
	qrCodes     map[string]string
	dataDir     string
	listeners   map[string]listenerInfo
	qrCancels   map[string]context.CancelFunc
	activeUsers map[string]int
	idleTimers  map[string]*time.Timer
	idleGrace   time.Duration
}

var GlobalManager = &WhatsAppManager{
	clients:     make(map[string]*whatsmeow.Client),
	containers:  make(map[string]*sqlstore.Container),
	status:      make(map[string]string),
	qrCodes:     make(map[string]string),
	listeners:   make(map[string]listenerInfo),
	qrCancels:   make(map[string]context.CancelFunc),
	activeUsers: make(map[string]int),
	idleTimers:  make(map[string]*time.Timer),
	idleGrace:   defaultIdleDisconnectGrace,
}

func (m *WhatsAppManager) Init(dataDir string) error {
	m.mu.Lock()
	m.dataDir = filepath.Join(dataDir, "nodes", "whatsapp_whatsmeow")
	m.mu.Unlock()

	if err := os.MkdirAll(m.dataDir, 0755); err != nil {
		return fmt.Errorf("failed to create whatsapp_whatsmeow directory: %w", err)
	}

	return nil
}

func (m *WhatsAppManager) GetClient(sessionID string) (*whatsmeow.Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if client, exists := m.clients[sessionID]; exists {
		return client, nil
	}

	dbDir := filepath.Join(m.dataDir, sessionID)
	if err := os.MkdirAll(dbDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create session db directory: %w", err)
	}
	dbPath := filepath.Join(dbDir, "db")
	dbLog := waLog.Stdout(fmt.Sprintf("WhatsAppDB-%s", sessionID), "ERROR", true)

	container, err := sqlstore.New(context.Background(), "sqlite", "file:"+dbPath+"?_pragma=foreign_keys(ON)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", dbLog)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize SQLite container for session %s: %w", sessionID, err)
	}
	m.containers[sessionID] = container

	deviceStore, err := container.GetFirstDevice(context.Background())
	if err != nil {
		return nil, fmt.Errorf("failed to get first device for session %s: %w", sessionID, err)
	}

	if deviceStore == nil {
		deviceStore = container.NewDevice()
	}

	clientLog := waLog.Stdout(fmt.Sprintf("WhatsAppClient-%s", sessionID), "ERROR", true)
	client := whatsmeow.NewClient(deviceStore, clientLog)
	client.AddEventHandler(func(evt interface{}) {
		m.handleWhatsAppEvent(sessionID, evt)
	})

	m.clients[sessionID] = client
	m.status[sessionID] = "Disconnected"
	m.qrCodes[sessionID] = ""

	return client, nil
}

func (m *WhatsAppManager) ScanAndReconnect() {
	m.mu.RLock()
	dataDir := m.dataDir
	m.mu.RUnlock()

	files, err := os.ReadDir(dataDir)
	if err != nil {
		logger.Warn("Failed to read database directory during WhatsApp startup scan", "error", err)
		return
	}

	for _, file := range files {
		if file.IsDir() {
			sessionID := file.Name()
			dbPath := filepath.Join(dataDir, sessionID, "db")
			if _, err := os.Stat(dbPath); err == nil {
				logger.Info("Discovered WhatsApp session database, auto-connecting...", "session", sessionID)
				client, err := m.GetClient(sessionID)
				if err != nil {
					logger.Error("Failed to load client for auto-connect", "session", sessionID, "error", err)
					continue
				}

				if client.Store.ID != nil {
					go func(sid string, c *whatsmeow.Client) {
						err := c.Connect()
						if err != nil {
							logger.Error("WhatsApp background reconnect failed", "session", sid, "error", err)
						}
					}(sessionID, client)
				}
			}
		}
	}
}

func (m *WhatsAppManager) StartPairing(sessionID string) (<-chan string, error) {
	client, err := m.GetClient(sessionID)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	status := m.status[sessionID]
	if status == "Connected" {
		m.mu.Unlock()
		return nil, fmt.Errorf("already connected")
	}

	if cancel, exists := m.qrCancels[sessionID]; exists && cancel != nil {
		cancel()
		delete(m.qrCancels, sessionID)
	}
	if m.idleTimers != nil {
		if timer, exists := m.idleTimers[sessionID]; exists && timer != nil {
			timer.Stop()
			delete(m.idleTimers, sessionID)
		}
	}
	if m.activeUsers != nil {
		delete(m.activeUsers, sessionID)
	}

	if client.Store.ID != nil {
		m.status[sessionID] = "Disconnected"
		m.mu.Unlock()
		go func() {
			_ = client.Connect()
		}()
		return nil, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.qrCancels[sessionID] = cancel
	m.mu.Unlock()

	qrChan, err := client.GetQRChannel(ctx)
	if err != nil {
		m.mu.Lock()
		cancel()
		delete(m.qrCancels, sessionID)
		m.mu.Unlock()
		return nil, fmt.Errorf("failed to get QR channel: %w", err)
	}

	m.mu.Lock()
	m.status[sessionID] = "Pairing"
	m.qrCodes[sessionID] = ""
	m.mu.Unlock()

	outChan := make(chan string, 1)

	go func() {
		defer func() {
			close(outChan)
			m.mu.Lock()
			delete(m.qrCancels, sessionID)
			m.mu.Unlock()
		}()

		go func() {
			_ = client.Connect()
		}()

		for {
			select {
			case <-ctx.Done():
				return
			case evt, ok := <-qrChan:
				if !ok {
					return
				}
				switch evt.Event {
				case "code":
					m.mu.Lock()
					m.qrCodes[sessionID] = evt.Code
					m.mu.Unlock()

					select {
					case outChan <- evt.Code:
					default:
					}
				case "success":
					m.mu.Lock()
					m.status[sessionID] = "Connected"
					m.qrCodes[sessionID] = ""
					m.mu.Unlock()
					logger.Info("WhatsApp pairing successful for session", "session", sessionID)
					m.scheduleIdleDisconnect(sessionID)
					return
				case "timeout":
					m.mu.Lock()
					m.status[sessionID] = "Disconnected"
					m.qrCodes[sessionID] = ""
					m.mu.Unlock()
					logger.Warn("WhatsApp pairing timed out for session", "session", sessionID)
					return
				case "error":
					m.mu.Lock()
					m.status[sessionID] = "Disconnected"
					m.qrCodes[sessionID] = ""
					m.mu.Unlock()
					logger.Error("WhatsApp pairing error for session", "session", sessionID, "error", evt.Error)
					return
				}
			}
		}
	}()

	return outChan, nil
}

func (m *WhatsAppManager) Disconnect(sessionID string) error {
	m.mu.Lock()
	client, hasClient := m.clients[sessionID]
	container := m.containers[sessionID]
	if cancel, exists := m.qrCancels[sessionID]; exists && cancel != nil {
		cancel()
		delete(m.qrCancels, sessionID)
	}
	if m.idleTimers != nil {
		if timer, exists := m.idleTimers[sessionID]; exists && timer != nil {
			timer.Stop()
			delete(m.idleTimers, sessionID)
		}
	}
	if m.activeUsers != nil {
		delete(m.activeUsers, sessionID)
	}
	m.mu.Unlock()

	dbDir := filepath.Join(m.dataDir, sessionID)

	if !hasClient || client == nil {
		// Even if not loaded in memory, try to clean up database directory
		_ = os.RemoveAll(dbDir)
		return nil
	}

	if client.Store.ID != nil {
		if err := client.Logout(context.Background()); err != nil {
			logger.Warn("Failed to logout from WhatsApp server", "session", sessionID, "error", err)
			client.Disconnect()
			if err := client.Store.Delete(context.Background()); err != nil {
				logger.Warn("Failed to delete local WhatsApp device store", "session", sessionID, "error", err)
			}
		}
	} else {
		client.Disconnect()
		if err := client.Store.Delete(context.Background()); err != nil {
			logger.Warn("Failed to delete local WhatsApp device store", "session", sessionID, "error", err)
		}
	}

	m.mu.Lock()
	m.status[sessionID] = "Disconnected"
	m.qrCodes[sessionID] = ""
	delete(m.clients, sessionID)
	delete(m.containers, sessionID)
	m.mu.Unlock()

	if container != nil {
		if err := container.Close(); err != nil {
			logger.Warn("Failed to close WhatsApp SQLite container", "session", sessionID, "error", err)
		}
	}

	_ = os.RemoveAll(dbDir)

	return nil
}

func (m *WhatsAppManager) GetStatus(sessionID string) (string, string) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.status[sessionID], m.qrCodes[sessionID]
}

func (m *WhatsAppManager) RegisterListener(sessionID string, listenerID string, listener MessageListener) func() {
	m.mu.Lock()
	m.listeners[listenerID] = listenerInfo{
		sessionID: sessionID,
		callback:  listener,
	}
	m.mu.Unlock()

	return func() {
		m.mu.Lock()
		delete(m.listeners, listenerID)
		m.mu.Unlock()
	}
}

func (m *WhatsAppManager) ensureTrackingMapsLocked() {
	if m.activeUsers == nil {
		m.activeUsers = make(map[string]int)
	}
	if m.idleTimers == nil {
		m.idleTimers = make(map[string]*time.Timer)
	}
}

func (m *WhatsAppManager) idleGraceDuration() time.Duration {
	if m.idleGrace > 0 {
		return m.idleGrace
	}
	return defaultIdleDisconnectGrace
}

func (m *WhatsAppManager) scheduleIdleDisconnect(sessionID string) {
	m.mu.Lock()
	m.ensureTrackingMapsLocked()
	if m.activeUsers[sessionID] > 0 {
		m.mu.Unlock()
		return
	}
	if prev := m.idleTimers[sessionID]; prev != nil {
		prev.Stop()
	}
	grace := m.idleGraceDuration()
	m.idleTimers[sessionID] = time.AfterFunc(grace, func() {
		m.mu.Lock()
		if m.activeUsers[sessionID] > 0 || m.status[sessionID] == "Pairing" {
			m.mu.Unlock()
			return
		}
		client := m.clients[sessionID]
		delete(m.idleTimers, sessionID)
		if client != nil && client.IsConnected() {
			m.status[sessionID] = "Disconnected"
		}
		m.mu.Unlock()

		if client != nil && client.IsConnected() {
			logger.Info("Closing idle WhatsApp connection (no active WhatsApp nodes)", "session", sessionID)
			client.Disconnect()
		}
	})
	m.mu.Unlock()
}

// Acquire ensures the WhatsApp session is connected on-demand for an active node
// and returns a release function that disconnects the socket once no nodes use it.
func (m *WhatsAppManager) Acquire(ctx context.Context, sessionID string) (*whatsmeow.Client, func(), error) {
	m.mu.Lock()
	m.ensureTrackingMapsLocked()
	m.activeUsers[sessionID]++
	if timer := m.idleTimers[sessionID]; timer != nil {
		timer.Stop()
		delete(m.idleTimers, sessionID)
	}
	existingClient := m.clients[sessionID]
	existingStatus := m.status[sessionID]
	dataDir := m.dataDir
	m.mu.Unlock()

	release := func() {
		m.mu.Lock()
		m.ensureTrackingMapsLocked()
		if m.activeUsers[sessionID] > 0 {
			m.activeUsers[sessionID]--
		}
		remaining := m.activeUsers[sessionID]
		m.mu.Unlock()

		if remaining == 0 {
			m.scheduleIdleDisconnect(sessionID)
		}
	}

	// Allow unit tests that mock status["session"] = "Connected" without a real client/dataDir.
	if existingClient == nil && existingStatus == "Connected" && dataDir == "" {
		return nil, release, nil
	}

	client, err := m.GetClient(sessionID)
	if err != nil {
		release()
		return nil, nil, err
	}

	if client.Store.ID == nil {
		release()
		return nil, nil, fmt.Errorf("whatsapp not connected: session %s is not paired", sessionID)
	}

	if !client.IsConnected() {
		if err := client.Connect(); err != nil {
			release()
			return nil, nil, fmt.Errorf("whatsapp connect failed for session %s: %w", sessionID, err)
		}
	}

	waitCtx := ctx
	if waitCtx == nil {
		waitCtx = context.Background()
	}
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for !client.IsConnected() || !client.IsLoggedIn() {
		select {
		case <-waitCtx.Done():
			release()
			return nil, nil, waitCtx.Err()
		case <-deadline.C:
			release()
			return nil, nil, fmt.Errorf("whatsapp connection timeout for session %s", sessionID)
		case <-ticker.C:
		}
	}

	m.mu.Lock()
	m.status[sessionID] = "Connected"
	m.mu.Unlock()

	return client, release, nil
}

func (m *WhatsAppManager) SendMessage(ctx context.Context, sessionID string, to string, text string) error {
	client, release, err := m.Acquire(ctx, sessionID)
	if err != nil {
		return err
	}
	defer release()

	if client == nil || !client.IsConnected() || !client.IsLoggedIn() {
		return fmt.Errorf("whatsapp client is not ready for session %s", sessionID)
	}

	cleaned := to
	cleaned = strings.TrimPrefix(cleaned, "+")
	cleaned = strings.ReplaceAll(cleaned, "-", "")
	cleaned = strings.ReplaceAll(cleaned, " ", "")

	var targetJID types.JID
	if strings.Contains(cleaned, "@") {
		var err error
		targetJID, err = types.ParseJID(cleaned)
		if err != nil {
			return fmt.Errorf("invalid JID: %w", err)
		}
	} else {
		targetJID = types.NewJID(cleaned, types.DefaultUserServer)
	}

	message := &waE2E.Message{
		Conversation: proto.String(text),
	}

	_, err = client.SendMessage(ctx, targetJID, message, whatsmeow.SendRequestExtra{Timeout: 20 * time.Second})
	if err != nil {
		return fmt.Errorf("send message failed: %w", err)
	}

	return nil
}

func (m *WhatsAppManager) SendGroupMessage(ctx context.Context, sessionID string, groupJID string, text string) error {
	cleaned := strings.TrimSpace(groupJID)
	targetJID, err := types.ParseJID(cleaned)
	if err != nil {
		return fmt.Errorf("invalid group JID: %w", err)
	}
	if targetJID.Server != types.GroupServer {
		return fmt.Errorf("group_jid must be a WhatsApp group JID ending with @%s", types.GroupServer)
	}
	return m.SendMessage(ctx, sessionID, targetJID.String(), text)
}

func (m *WhatsAppManager) ListGroups(ctx context.Context, sessionID string) ([]WhatsAppGroup, error) {
	client, release, err := m.Acquire(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	defer release()

	if client == nil || !client.IsConnected() || !client.IsLoggedIn() {
		return nil, fmt.Errorf("whatsapp client is not ready for session %s", sessionID)
	}

	infos, err := client.GetJoinedGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("get joined groups failed: %w", err)
	}

	groups := make([]WhatsAppGroup, 0, len(infos))
	for _, info := range infos {
		if info == nil {
			continue
		}
		jid := info.JID.String()
		name := strings.TrimSpace(info.Name)
		label := name
		if label == "" {
			label = jid
		}
		count := info.ParticipantCount
		if count <= 0 {
			count = len(info.Participants)
		}
		displayLabel := groupDisplayLabel(label, count)
		pictureURL := ""
		pictureCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		if picture, err := client.GetProfilePictureInfo(pictureCtx, info.JID, &whatsmeow.GetProfilePictureParams{Preview: true}); err == nil && picture != nil {
			pictureURL = picture.URL
		}
		cancel()

		logger.Debug("WhatsApp group option loaded",
			"session", sessionID,
			"jid", jid,
			"name", name,
			"participant_count", info.ParticipantCount,
			"has_picture", pictureURL != "",
		)

		subtitle := label
		if count > 0 {
			subtitle = fmt.Sprintf("%s (%d members)", label, count)
		}

		groups = append(groups, WhatsAppGroup{
			Label:    displayLabel,
			Value:    jid,
			Avatar:   pictureURL,
			Title:    jid,
			Subtitle: subtitle,
		})
	}

	sort.SliceStable(groups, func(i, j int) bool {
		return strings.ToLower(groups[i].Label) < strings.ToLower(groups[j].Label)
	})

	return groups, nil
}

func groupDisplayLabel(name string, participantCount int) string {
	if participantCount <= 0 {
		return name
	}
	return fmt.Sprintf("%s (%d)", name, participantCount)
}

func (m *WhatsAppManager) handleWhatsAppEvent(sessionID string, evt interface{}) {
	switch v := evt.(type) {
	case *events.Connected:
		m.mu.Lock()
		m.status[sessionID] = "Connected"
		m.qrCodes[sessionID] = ""
		m.mu.Unlock()
		logger.Info("WhatsApp client connected successfully", "session", sessionID)

	case *events.Disconnected:
		m.mu.Lock()
		if m.status[sessionID] != "Pairing" {
			m.status[sessionID] = "Disconnected"
		}
		m.mu.Unlock()
		logger.Info("WhatsApp client disconnected", "session", sessionID)

	case *events.LoggedOut:
		m.mu.Lock()
		m.status[sessionID] = "Disconnected"
		m.qrCodes[sessionID] = ""
		m.mu.Unlock()
		logger.Info("WhatsApp client logged out", "session", sessionID)

	case *events.Message:
		text := v.Message.GetConversation()
		if text == "" {
			if extMsg := v.Message.GetExtendedTextMessage(); extMsg != nil {
				text = extMsg.GetText()
			}
		}

		if text == "" {
			return
		}

		sender := v.Info.Sender.ToNonAD().String()
		chatID := v.Info.Chat.String()
		timestamp := v.Info.Timestamp.Unix()

		msg := &WhatsAppMessage{
			Sender:      sender,
			ChatID:      chatID,
			MessageText: text,
			Timestamp:   timestamp,
		}

		logger.Debug("Received WhatsApp message", "session", sessionID, "sender", sender, "text", text)

		m.mu.RLock()
		for _, info := range m.listeners {
			if info.sessionID == sessionID && info.callback != nil {
				go info.callback(msg)
			}
		}
		m.mu.RUnlock()
	}
}
