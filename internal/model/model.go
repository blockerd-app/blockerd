package model

import (
	"net"
	"strings"
	"time"
)

// Query is one DNS query as seen by the resolver.
type Query struct {
	Time     time.Time `json:"time"`
	Domain   string    `json:"domain"`
	QType    string    `json:"qtype"`
	Client   string    `json:"client"`
	Blocked  bool      `json:"blocked"`
	Cached   bool      `json:"cached"`
	Millis   float64   `json:"ms"`
	Upstream string    `json:"upstream,omitempty"`
	Answer   string    `json:"answer,omitempty"`
}

// NormIP returns the canonical IP from "host:port", "host" or "fe80::1%en0"; "" if invalid.
func NormIP(s string) string {
	if h, _, err := net.SplitHostPort(s); err == nil {
		s = h
	}
	if i := strings.IndexByte(s, '%'); i >= 0 {
		s = s[:i]
	}
	if ip := net.ParseIP(strings.Trim(s, "[]")); ip != nil {
		return ip.String()
	}
	return ""
}

type NetworkReq struct {
	PF        *bool   `json:"pf"`                   // nil = leave as is
	SysDNS    *bool   `json:"sysdns"`               // nil = leave as is
	LanIf     *string `json:"lan_if"`               // nil = unchanged, "" = LAN sharing off, "en0" = on
	RemoteDNS *string `json:"remote_dns,omitempty"` // nil = unchanged, "" = local filtering, "ip:port" = forward all DNS to remote Blocker server
}

type NetStatus struct {
	PFPort    int    `json:"pf_port"`
	PF        bool   `json:"pf"`
	PFActive  bool   `json:"pf_active"`
	SysDNS    bool   `json:"sysdns"`
	RemoteDNS string `json:"remote_dns,omitempty"`
}
