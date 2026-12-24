// Package alerts dispatches non-blocking webhook notifications to Slack, Discord,
// ntfy, Gotify, and generic JSON endpoints with per-event deduplication/cooldown.
package alerts

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/blockerd-app/blockerd/internal/pqtls"
)

const (
	ProviderSlack   = "slack"
	ProviderDiscord = "discord"
	ProviderNtfy    = "ntfy"
	ProviderGotify  = "gotify"
	ProviderGeneric = "generic"

	EventBlocklistError = "blocklist_error"
	EventUpstreamDown   = "upstream_down"
	EventThreatAlert    = "threat_alert"
	EventNewClient      = "new_client"
	EventTest           = "test"

	SettingKey = "alert_webhooks"

	defaultCooldown = 5 * time.Minute
	maxHistory      = 30
)

// AllEvents lists all subscribable alert event types.
var AllEvents = []string{
	EventBlocklistError,
	EventUpstreamDown,
	EventThreatAlert,
	EventNewClient,
}

// Webhook is one configured alert destination.
type Webhook struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Provider   string   `json:"provider"` // slack | discord | ntfy | gotify | generic
	URL        string   `json:"url"`
	Token      string   `json:"token,omitempty"`
	HasToken   bool     `json:"has_token,omitempty"`
	Enabled    bool     `json:"enabled"`
	Events     []string `json:"events"`
	CreatedAt  int64    `json:"created_at,omitempty"`
	LastSentAt int64    `json:"last_sent_at,omitempty"`
	LastError  string   `json:"last_error,omitempty"`
}

// Event is an alert emitted by BlockerD subsystems.
type Event struct {
	Type     string            `json:"event"`
	Severity string            `json:"severity"` // info | warning | critical
	Title    string            `json:"title"`
	Message  string            `json:"message"`
	DedupKey string            `json:"-"` // optional per-webhook cooldown key
	Details  map[string]string `json:"details,omitempty"`
	Time     time.Time         `json:"timestamp"`
}

// Delivery records the outcome of one webhook HTTP delivery.
type Delivery struct {
	Time        int64  `json:"time"`
	WebhookID   string `json:"webhook_id"`
	WebhookName string `json:"webhook_name"`
	Provider    string `json:"provider"`
	Event       string `json:"event"`
	Title       string `json:"title"`
	OK          bool   `json:"ok"`
	StatusCode  int    `json:"status_code,omitempty"`
	Error       string `json:"error,omitempty"`
	LatencyMs   int64  `json:"latency_ms"`
}

// SettingsStore is the key/value persistence subset of *store.Store.
type SettingsStore interface {
	Setting(key string) (string, error)
	SetSetting(key, value string) error
}

// Manager persists webhooks and dispatches alerts asynchronously without
// ever blocking the DNS hot path.
type Manager struct {
	Store      SettingsStore
	Client     *http.Client
	ServerName string
	Cooldown   time.Duration

	mu       sync.RWMutex
	webhooks []Webhook
	history  []Delivery
	dedup    map[string]time.Time
	queue    chan Event
	startOne sync.Once
}

func NewManager(st SettingsStore, serverName string, client *http.Client) *Manager {
	if client == nil {
		client = &http.Client{
			Timeout: 8 * time.Second,
			Transport: &http.Transport{
				Proxy:             http.ProxyFromEnvironment,
				TLSClientConfig:   pqtls.ClientConfig(pqtls.ModeHybrid),
				ForceAttemptHTTP2: true,
			},
		}
	}
	m := &Manager{
		Store:      st,
		Client:     client,
		ServerName: strings.TrimSpace(serverName),
		Cooldown:   defaultCooldown,
		webhooks:   []Webhook{},
		history:    []Delivery{},
		dedup:      map[string]time.Time{},
		queue:      make(chan Event, 64),
	}
	m.Reload()
	return m
}

// Reload reads saved webhooks from Store.
func (m *Manager) Reload() {
	if m == nil || m.Store == nil {
		return
	}
	raw, err := m.Store.Setting(SettingKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return
	}
	var list []Webhook
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return
	}
	m.mu.Lock()
	m.webhooks = list
	m.mu.Unlock()
}

// Run processes queued alert events until ctx is cancelled.
func (m *Manager) Run(ctx context.Context) {
	if m == nil {
		return
	}
	m.startOne.Do(func() {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case ev := <-m.queue:
					m.dispatch(ctx, ev)
				}
			}
		}()
	})
}

// Notify enqueues an event for async delivery. Drops silently if the queue is full
// or no enabled webhook subscribes to ev.Type.
func (m *Manager) Notify(ev Event) {
	if m == nil || ev.Type == "" {
		return
	}
	if ev.Time.IsZero() {
		ev.Time = time.Now().UTC()
	}
	if ev.Severity == "" {
		ev.Severity = "warning"
	}

	// Fast check without allocating if nobody is listening.
	m.mu.RLock()
	hasMatch := false
	for _, w := range m.webhooks {
		if w.Enabled && subscribes(w.Events, ev.Type) {
			hasMatch = true
			break
		}
	}
	m.mu.RUnlock()
	if !hasMatch {
		return
	}

	select {
	case m.queue <- ev:
	default:
	}
}

func (m *Manager) dispatch(ctx context.Context, ev Event) {
	m.mu.RLock()
	targets := make([]Webhook, 0, len(m.webhooks))
	for _, w := range m.webhooks {
		if w.Enabled && subscribes(w.Events, ev.Type) {
			targets = append(targets, w)
		}
	}
	m.mu.RUnlock()

	cooldown := m.Cooldown
	if cooldown <= 0 {
		cooldown = defaultCooldown
	}

	for _, w := range targets {
		if ev.Type != EventTest && cooldown > 0 {
			key := w.ID + "\x00" + ev.Type + "\x00" + ev.DedupKey
			m.mu.Lock()
			last, seen := m.dedup[key]
			now := time.Now()
			if seen && now.Sub(last) < cooldown {
				m.mu.Unlock()
				continue
			}
			m.dedup[key] = now
			m.mu.Unlock()
		}
		del := m.sendOne(ctx, w, ev)
		m.recordDelivery(del)
	}
}

// SendTest sends a synchronous test notification to the webhook identified by id.
func (m *Manager) SendTest(ctx context.Context, id string) (Delivery, error) {
	m.mu.RLock()
	var target *Webhook
	for i := range m.webhooks {
		if m.webhooks[i].ID == id {
			cp := m.webhooks[i]
			target = &cp
			break
		}
	}
	m.mu.RUnlock()
	if target == nil {
		return Delivery{}, errors.New("webhook not found")
	}
	ev := Event{
		Type:     EventTest,
		Severity: "info",
		Title:    "BlockerD Test Alert",
		Message:  "Your alert webhook is configured and receiving notifications from BlockerD.",
		Details: map[string]string{
			"server":   m.serverLabel(),
			"provider": target.Provider,
		},
		Time: time.Now().UTC(),
	}
	del := m.sendOne(ctx, *target, ev)
	m.recordDelivery(del)
	return del, nil
}

// List returns sanitized webhooks (tokens masked) and recent delivery history.
func (m *Manager) List() ([]Webhook, []Delivery) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ws := make([]Webhook, len(m.webhooks))
	for i, w := range m.webhooks {
		w.HasToken = w.Token != ""
		w.Token = ""
		ws[i] = w
	}
	hist := append([]Delivery(nil), m.history...)
	return ws, hist
}

// Create validates, adds, and persists a new webhook.
func (m *Manager) Create(in Webhook) (Webhook, error) {
	w, err := validateWebhook(in)
	if err != nil {
		return Webhook{}, err
	}
	w.ID = newID()
	w.CreatedAt = time.Now().Unix()

	m.mu.Lock()
	m.webhooks = append(m.webhooks, w)
	err = m.saveLocked()
	m.mu.Unlock()
	if err != nil {
		return Webhook{}, err
	}
	return sanitize(w), nil
}

// Update validates and updates an existing webhook (preserving its saved token if blank).
func (m *Manager) Update(id string, in Webhook, clearToken bool) (Webhook, error) {
	m.mu.Lock()
	idx := -1
	for i := range m.webhooks {
		if m.webhooks[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return Webhook{}, errors.New("webhook not found")
	}
	existing := m.webhooks[idx]
	if !clearToken && strings.TrimSpace(in.Token) == "" {
		in.Token = existing.Token
	}
	w, err := validateWebhook(in)
	if err != nil {
		m.mu.Unlock()
		return Webhook{}, err
	}
	w.ID = existing.ID
	w.CreatedAt = existing.CreatedAt
	w.LastSentAt = existing.LastSentAt
	w.LastError = existing.LastError
	m.webhooks[idx] = w
	err = m.saveLocked()
	m.mu.Unlock()
	if err != nil {
		return Webhook{}, err
	}
	return sanitize(w), nil
}

// Delete removes a webhook by ID.
func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	idx := -1
	for i := range m.webhooks {
		if m.webhooks[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return errors.New("webhook not found")
	}
	m.webhooks = append(m.webhooks[:idx], m.webhooks[idx+1:]...)
	err := m.saveLocked()
	m.mu.Unlock()
	return err
}

func (m *Manager) saveLocked() error {
	if m.Store == nil {
		return nil
	}
	raw, err := json.Marshal(m.webhooks)
	if err != nil {
		return err
	}
	return m.Store.SetSetting(SettingKey, string(raw))
}

func (m *Manager) recordDelivery(del Delivery) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.history = append([]Delivery{del}, m.history...)
	if len(m.history) > maxHistory {
		m.history = m.history[:maxHistory]
	}
	for i := range m.webhooks {
		if m.webhooks[i].ID == del.WebhookID {
			if del.OK {
				m.webhooks[i].LastSentAt = del.Time
				m.webhooks[i].LastError = ""
			} else {
				m.webhooks[i].LastError = del.Error
			}
			_ = m.saveLocked()
			break
		}
	}
}

func (m *Manager) sendOne(parent context.Context, w Webhook, ev Event) Delivery {
	start := time.Now()
	del := Delivery{
		Time:        start.Unix(),
		WebhookID:   w.ID,
		WebhookName: w.Name,
		Provider:    w.Provider,
		Event:       ev.Type,
		Title:       ev.Title,
	}

	req, err := m.buildRequest(parent, w, ev)
	if err != nil {
		del.Error = err.Error()
		del.LatencyMs = time.Since(start).Milliseconds()
		return del
	}

	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	resp, err := m.Client.Do(req.WithContext(ctx))
	del.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		del.Error = err.Error()
		return del
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	del.StatusCode = resp.StatusCode
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		del.OK = true
		return del
	}
	msg := strings.TrimSpace(string(body))
	if msg != "" {
		del.Error = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, msg)
	} else {
		del.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return del
}

func (m *Manager) buildRequest(ctx context.Context, w Webhook, ev Event) (*http.Request, error) {
	srv := m.serverLabel()
	var bodyBytes []byte
	contentType := "application/json"
	targetURL := w.URL
	extraHeaders := map[string]string{}

	switch w.Provider {
	case ProviderSlack:
		var lines []string
		lines = append(lines, fmt.Sprintf("*%s* (%s)", ev.Title, srv))
		if ev.Message != "" {
			lines = append(lines, ev.Message)
		}
		for k, v := range ev.Details {
			lines = append(lines, fmt.Sprintf("• *%s:* `%s`", k, v))
		}
		payload := map[string]any{
			"text": strings.Join(lines, "\n"),
		}
		bodyBytes, _ = json.Marshal(payload)

	case ProviderDiscord:
		color := 0x528B82 // sage/info
		switch ev.Severity {
		case "warning":
			color = 0xE5A93C
		case "critical":
			color = 0xE05A5A
		}
		fields := []map[string]any{
			{"name": "Server", "value": srv, "inline": true},
			{"name": "Event", "value": ev.Type, "inline": true},
		}
		for k, v := range ev.Details {
			fields = append(fields, map[string]any{"name": k, "value": v, "inline": true})
		}
		payload := map[string]any{
			"embeds": []map[string]any{{
				"title":       ev.Title,
				"description": ev.Message,
				"color":       color,
				"fields":      fields,
				"timestamp":   ev.Time.UTC().Format(time.RFC3339),
			}},
		}
		bodyBytes, _ = json.Marshal(payload)

	case ProviderNtfy:
		contentType = "text/plain; charset=utf-8"
		var msg strings.Builder
		msg.WriteString(ev.Message)
		if len(ev.Details) > 0 {
			msg.WriteString("\n")
			for k, v := range ev.Details {
				msg.WriteString(fmt.Sprintf("%s: %s\n", k, v))
			}
		}
		bodyBytes = []byte(strings.TrimSpace(msg.String()))
		extraHeaders["Title"] = fmt.Sprintf("[%s] %s", srv, ev.Title)
		switch ev.Severity {
		case "critical":
			extraHeaders["Priority"] = "high"
			extraHeaders["Tags"] = "rotating_light,shield"
		case "warning":
			extraHeaders["Priority"] = "default"
			extraHeaders["Tags"] = "warning,shield"
		default:
			extraHeaders["Priority"] = "default"
			extraHeaders["Tags"] = "shield"
		}
		if w.Token != "" {
			extraHeaders["Authorization"] = "Bearer " + w.Token
		}

	case ProviderGotify:
		prio := 5
		if ev.Severity == "critical" {
			prio = 8
		}
		var msg strings.Builder
		msg.WriteString(ev.Message)
		for k, v := range ev.Details {
			msg.WriteString(fmt.Sprintf("\n%s: %s", k, v))
		}
		payload := map[string]any{
			"title":    fmt.Sprintf("[%s] %s", srv, ev.Title),
			"message":  msg.String(),
			"priority": prio,
		}
		bodyBytes, _ = json.Marshal(payload)
		if w.Token != "" {
			extraHeaders["X-Gotify-Key"] = w.Token
		}

	default: // ProviderGeneric
		payload := map[string]any{
			"event":     ev.Type,
			"severity":  ev.Severity,
			"title":     ev.Title,
			"message":   ev.Message,
			"server":    srv,
			"details":   ev.Details,
			"timestamp": ev.Time.UTC().Format(time.RFC3339),
		}
		bodyBytes, _ = json.Marshal(payload)
		if w.Token != "" {
			extraHeaders["Authorization"] = "Bearer " + w.Token
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", "BlockerD-Alerts/1.0")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	return req, nil
}

func (m *Manager) serverLabel() string {
	if m.ServerName != "" {
		return m.ServerName
	}
	return "blockerd"
}

func validateWebhook(in Webhook) (Webhook, error) {
	w := in
	w.Name = strings.TrimSpace(w.Name)
	w.URL = strings.TrimSpace(w.URL)
	w.Token = strings.TrimSpace(w.Token)
	w.Provider = strings.ToLower(strings.TrimSpace(w.Provider))

	if w.Name == "" {
		return w, errors.New("webhook name is required")
	}
	switch w.Provider {
	case ProviderSlack, ProviderDiscord, ProviderNtfy, ProviderGotify, ProviderGeneric:
	default:
		return w, fmt.Errorf("invalid provider %q (choose slack, discord, ntfy, gotify, or generic)", w.Provider)
	}
	u, err := url.Parse(w.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return w, errors.New("webhook URL must be a valid http:// or https:// address")
	}

	validEvt := map[string]bool{
		EventBlocklistError: true,
		EventUpstreamDown:   true,
		EventThreatAlert:    true,
		EventNewClient:      true,
	}
	cleanEvents := []string{}
	seen := map[string]bool{}
	for _, e := range w.Events {
		e = strings.TrimSpace(e)
		if validEvt[e] && !seen[e] {
			seen[e] = true
			cleanEvents = append(cleanEvents, e)
		}
	}
	if len(cleanEvents) == 0 {
		return w, errors.New("select at least one alert event")
	}
	w.Events = cleanEvents
	return w, nil
}

func subscribes(events []string, typ string) bool {
	if typ == EventTest {
		return true
	}
	for _, e := range events {
		if e == typ {
			return true
		}
	}
	return false
}

func sanitize(w Webhook) Webhook {
	w.HasToken = w.Token != ""
	w.Token = ""
	return w
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
