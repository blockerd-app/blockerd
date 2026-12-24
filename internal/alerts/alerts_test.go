package alerts

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type memSettings struct {
	mu sync.Mutex
	m  map[string]string
}

func (s *memSettings) Setting(k string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[k], nil
}

func (s *memSettings) SetSetting(k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]string{}
	}
	s.m[k] = v
	return nil
}

func TestWebhookPayloadsAndDelivery(t *testing.T) {
	var mu sync.Mutex
	var got []struct {
		headers http.Header
		body    string
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, struct {
			headers http.Header
			body    string
		}{headers: r.Header.Clone(), body: string(b)})
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	st := &memSettings{}
	mgr := NewManager(st, "raspi-400", srv.Client())
	mgr.Cooldown = 2 * time.Second

	providers := []string{ProviderSlack, ProviderDiscord, ProviderNtfy, ProviderGotify, ProviderGeneric}
	for _, p := range providers {
		wh, err := mgr.Create(Webhook{
			Name:     "Test " + p,
			Provider: p,
			URL:      srv.URL,
			Token:    "tok-" + p,
			Enabled:  true,
			Events:   []string{EventBlocklistError, EventNewClient},
		})
		if err != nil {
			t.Fatalf("Create %s: %v", p, err)
		}
		if wh.Token != "" || !wh.HasToken {
			t.Fatalf("expected token masked for %s: %+v", p, wh)
		}
		del, err := mgr.SendTest(context.Background(), wh.ID)
		if err != nil || !del.OK || del.StatusCode != 200 {
			t.Fatalf("SendTest %s failed: del=%+v err=%v", p, del, err)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(got) != len(providers) {
		t.Fatalf("expected %d deliveries, got %d", len(providers), len(got))
	}
	// Slack payload has "text"
	if !strings.Contains(got[0].body, "BlockerD Test Alert") {
		t.Errorf("unexpected Slack body: %s", got[0].body)
	}
	// Discord payload has "embeds"
	if !strings.Contains(got[1].body, `"embeds"`) {
		t.Errorf("unexpected Discord body: %s", got[1].body)
	}
	// ntfy has Title header & Bearer token
	if got[2].headers.Get("Title") == "" || got[2].headers.Get("Authorization") != "Bearer tok-ntfy" {
		t.Errorf("unexpected ntfy headers: %+v", got[2].headers)
	}
	// Gotify has X-Gotify-Key
	if got[3].headers.Get("X-Gotify-Key") != "tok-gotify" {
		t.Errorf("unexpected Gotify headers: %+v", got[3].headers)
	}
	// Generic JSON has event + server
	var gen map[string]any
	if err := json.Unmarshal([]byte(got[4].body), &gen); err != nil || gen["server"] != "raspi-400" {
		t.Errorf("unexpected Generic JSON: %s", got[4].body)
	}
}

func TestWebhookCooldownDeduplication(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	mgr := NewManager(&memSettings{}, "raspi-400", srv.Client())
	mgr.Cooldown = 10 * time.Minute
	_, err := mgr.Create(Webhook{
		Name:     "Ops",
		Provider: ProviderGeneric,
		URL:      srv.URL,
		Enabled:  true,
		Events:   []string{EventUpstreamDown},
	})
	if err != nil {
		t.Fatal(err)
	}

	ev := Event{Type: EventUpstreamDown, Severity: "critical", Title: "Upstream down", Message: "1.1.1.1 failed", DedupKey: "1.1.1.1"}
	mgr.dispatch(context.Background(), ev)
	mgr.dispatch(context.Background(), ev) // must be deduplicated within cooldown
	if calls != 1 {
		t.Fatalf("expected 1 delivery with cooldown dedup, got %d", calls)
	}
}
