package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var httpClient = &http.Client{Timeout: 4 * time.Second}

// ServerClient talks to one Blocker server directly: discovery, enrollment,
// pause, rules. Port of Net.swift's ServerClient.
type ServerClient struct {
	API      string
	Token    string
	ClientID string
}

func (c ServerClient) headers() map[string]string {
	host, _ := os.Hostname()
	return map[string]string{
		"X-Blocker-Client": c.ClientID,
		"X-Blocker-Name":   host,
	}
}

func checkedDo(ctx context.Context, method, url string, body any, token string, headers map[string]string) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return data, resp.StatusCode, nil
}

// Send issues one request and returns an *APIError for any non-2xx response.
func (c ServerClient) Send(ctx context.Context, path, method string, body any) ([]byte, error) {
	data, status, err := checkedDo(ctx, method, c.API+path, body, c.Token, c.headers())
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, &APIError{Status: status, Message: strings.TrimSpace(string(data))}
	}
	return data, nil
}

func get[T any](ctx context.Context, c ServerClient, path string) (T, error) {
	var out T
	data, err := c.Send(ctx, path, http.MethodGet, nil)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(data, &out)
	return out, err
}

// Discovery calls GET /api/discovery.
func (c ServerClient) Discovery(ctx context.Context) (DiscoveryInfo, error) {
	return get[DiscoveryInfo](ctx, c, "/api/discovery")
}

// Enroll calls POST /api/enroll. An empty, nil-error return means the admin
// must approve this client (HTTP 202); a non-nil error means denied/failed.
func (c ServerClient) Enroll(ctx context.Context) (token string, pending bool, err error) {
	host, _ := os.Hostname()
	data, status, err := checkedDo(ctx, http.MethodPost, c.API+"/api/enroll", map[string]any{
		"id": c.ClientID, "name": host,
	}, "", c.headers())
	if err != nil {
		return "", false, err
	}
	switch status {
	case 200:
		var out struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			return "", false, err
		}
		return out.Token, false, nil
	case 202:
		return "", true, nil
	default:
		return "", false, &APIError{Status: status, Message: strings.TrimSpace(string(data))}
	}
}

// GetBlocking calls GET /api/blocking?self=1.
func (c ServerClient) GetBlocking(ctx context.Context) (BlockingState, error) {
	return get[BlockingState](ctx, c, "/api/blocking?self=1")
}

// GetRules calls GET /api/rules.
func (c ServerClient) GetRules(ctx context.Context) ([]RuleItem, error) {
	return get[[]RuleItem](ctx, c, "/api/rules")
}

// GetNetStatus calls GET /api/pfstatus.
func (c ServerClient) GetNetStatus(ctx context.Context) (NetStatus, error) {
	return get[NetStatus](ctx, c, "/api/pfstatus")
}

// GetSummary calls GET /api/summary.
func (c ServerClient) GetSummary(ctx context.Context) (SummaryStats, error) {
	return get[SummaryStats](ctx, c, "/api/summary")
}

// GetRecentBlocked calls GET /api/queries?blocked=1&limit=25.
func (c ServerClient) GetRecentBlocked(ctx context.Context) (QueryPageResp, error) {
	return get[QueryPageResp](ctx, c, "/api/queries?blocked=1&limit=25")
}

// FlushCache calls POST /api/cache/flush.
func (c ServerClient) FlushCache(ctx context.Context) error {
	_, err := c.Send(ctx, "/api/cache/flush", http.MethodPost, nil)
	return err
}

// SetBlocking calls PUT /api/blocking.
func (c ServerClient) SetBlocking(ctx context.Context, enabled bool, seconds int) error {
	_, err := c.Send(ctx, "/api/blocking", http.MethodPut, map[string]any{
		"enabled": enabled, "seconds": seconds, "self": true,
	})
	return err
}

// AddRule calls POST /api/rules (always client-scoped).
func (c ServerClient) AddRule(ctx context.Context, domain, kind string) error {
	_, err := c.Send(ctx, "/api/rules", http.MethodPost, map[string]any{
		"domain": domain, "kind": kind, "scope": "self",
	})
	return err
}

// RemoveRule calls DELETE /api/rules/{id}.
func (c ServerClient) RemoveRule(ctx context.Context, id int) error {
	_, err := c.Send(ctx, fmt.Sprintf("/api/rules/%d", id), http.MethodDelete, nil)
	return err
}

// Heartbeat calls POST /api/clients/heartbeat.
func (c ServerClient) Heartbeat(ctx context.Context) error {
	_, err := c.Send(ctx, "/api/clients/heartbeat", http.MethodPost, nil)
	return err
}

// SetNetwork calls POST /api/network with whichever fields are non-nil.
func (c ServerClient) SetNetwork(ctx context.Context, pf, sysdns *bool, remoteDNS *string) error {
	body := map[string]any{}
	if pf != nil {
		body["pf"] = *pf
	}
	if sysdns != nil {
		body["sysdns"] = *sysdns
	}
	if remoteDNS != nil {
		body["remote_dns"] = *remoteDNS
	}
	_, err := c.Send(ctx, "/api/network", http.MethodPost, body)
	return err
}

// classifyErr turns an API error into a Link, mirroring AppModel.classify(_:).
func classifyErr(err error) Link {
	if apiErr, ok := err.(*APIError); ok {
		switch apiErr.Status {
		case 401, 403, 409:
			return LinkDenied
		}
	}
	return LinkUnreachable
}
