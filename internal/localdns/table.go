package localdns

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"sort"
	"strings"
	"sync"

	"github.com/miekg/dns"
)

const (
	defaultTTL   = 300
	maxTTL       = 7 * 24 * 3600
	maxCNAMEHops = 8
)

// maxRecords is a variable so a test can lower it.
var maxRecords = 5000

// Record is one admin-defined local DNS entry.
type Record struct {
	ID      string `json:"id"`
	Name    string `json:"name"`  // "nas.lan", "*.apps.lan", or a bare "nas"
	Type    string `json:"type"`  // A, AAAA or CNAME
	Value   string `json:"value"` // an IP address, or the target host for CNAME
	TTL     uint32 `json:"ttl,omitempty"`
	Comment string `json:"comment,omitempty"`
}

// Table holds the records and answers lookups. It is safe for concurrent use.
type Table struct {
	mu     sync.RWMutex
	recs   []Record
	byName map[string][]Record
	rev    map[string][]string // reverse name (no trailing dot) -> host names
}

func NewTable() *Table {
	t := &Table{}
	t.rebuild()
	return t
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func normName(s string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".")) }

// canon validates a record and returns it in canonical form (without an ID).
func canon(r Record) (Record, error) {
	r.Name = normName(r.Name)
	r.Type = strings.ToUpper(strings.TrimSpace(r.Type))
	r.Value = strings.TrimSpace(r.Value)
	r.Comment = strings.TrimSpace(r.Comment)
	if len(r.Comment) > 200 {
		return r, invalidf("comment is too long (max 200 characters)")
	}
	if !validHostname(r.Name, true) {
		return r, invalidf("invalid name %q", r.Name)
	}
	switch r.Type {
	case "A":
		ip := net.ParseIP(r.Value)
		if ip == nil || ip.To4() == nil || strings.Contains(r.Value, ":") {
			return r, invalidf("%q is not an IPv4 address", r.Value)
		}
		r.Value = ip.To4().String()
	case "AAAA":
		ip := net.ParseIP(r.Value)
		if ip == nil || !strings.Contains(r.Value, ":") || ip.To4() != nil {
			return r, invalidf("%q is not an IPv6 address", r.Value)
		}
		r.Value = ip.String()
	case "CNAME":
		r.Value = normName(r.Value)
		if !validHostname(r.Value, false) {
			return r, invalidf("invalid CNAME target %q", r.Value)
		}
		if r.Value == r.Name {
			return r, invalidf("a CNAME cannot point to itself")
		}
		if strings.HasPrefix(r.Name, "*.") {
			return r, invalidf("a wildcard name cannot be a CNAME")
		}
	default:
		return r, invalidf("type must be A, AAAA or CNAME, got %q", r.Type)
	}
	if r.TTL == 0 {
		r.TTL = defaultTTL
	}
	if r.TTL > maxTTL {
		return r, invalidf("ttl is too large (max %d seconds)", maxTTL)
	}
	return r, nil
}

// Add validates and stores a record, returning it with its new ID.
func (t *Table) Add(r Record) (Record, error) { return t.add(r, "") }

// add stores a record under id, or a fresh ID when id is empty.
func (t *Table) add(r Record, id string) (Record, error) {
	r, err := canon(r)
	if err != nil {
		return r, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.recs) >= maxRecords {
		return r, invalidf("too many records (max %d)", maxRecords)
	}
	for _, o := range t.byName[r.Name] {
		switch {
		case o.Type == r.Type && o.Value == r.Value:
			return r, conflictf("%s %s %s already exists", r.Name, r.Type, r.Value)
		case o.Type == "CNAME" && r.Type == "CNAME":
			return r, conflictf("%s already has a CNAME", r.Name)
		case o.Type == "CNAME" || r.Type == "CNAME":
			return r, conflictf("%s cannot have a CNAME together with other records", r.Name)
		}
	}
	r.ID = id
	if r.ID == "" {
		r.ID = newID()
	}
	t.recs = append(t.recs, r)
	t.rebuild()
	return r, nil
}

func (t *Table) Delete(id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, r := range t.recs {
		if r.ID == id {
			t.recs = append(t.recs[:i:i], t.recs[i+1:]...)
			t.rebuild()
			return true
		}
	}
	return false
}

// Replace swaps the whole record set (used when loading). Invalid or duplicate
// entries are skipped; the number skipped is returned.
func (t *Table) Replace(in []Record) (skipped int) {
	nt := NewTable()
	for _, r := range in {
		if _, err := nt.add(r, r.ID); err != nil { // keep IDs that clients already know
			skipped++
		}
	}
	nt.rebuild()
	t.mu.Lock()
	t.recs, t.byName, t.rev = nt.recs, nt.byName, nt.rev
	t.mu.Unlock()
	return skipped
}

func (t *Table) List() []Record {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return append([]Record(nil), t.recs...)
}

func (t *Table) Len() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return len(t.recs)
}

// rebuild recomputes the indexes. Callers hold the write lock (or own the table).
func (t *Table) rebuild() {
	sort.SliceStable(t.recs, func(i, j int) bool {
		a, b := t.recs[i], t.recs[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.Type != b.Type {
			return a.Type < b.Type
		}
		return a.Value < b.Value
	})
	t.byName = make(map[string][]Record, len(t.recs))
	t.rev = map[string][]string{}
	for _, r := range t.recs {
		t.byName[r.Name] = append(t.byName[r.Name], r)
		if (r.Type == "A" || r.Type == "AAAA") && !strings.HasPrefix(r.Name, "*.") {
			if arpa, err := dns.ReverseAddr(r.Value); err == nil {
				k := normName(arpa)
				t.rev[k] = append(t.rev[k], r.Name)
			}
		}
	}
}

func parentName(name string) string {
	if i := strings.IndexByte(name, '.'); i >= 0 {
		return name[i+1:]
	}
	return ""
}

// match finds the records that answer for name: an exact entry, or the closest wildcard.
func (t *Table) match(name string) []Record {
	if rs := t.byName[name]; len(rs) > 0 {
		return rs
	}
	for p := parentName(name); p != ""; p = parentName(p) {
		if rs := t.byName["*."+p]; len(rs) > 0 {
			return rs
		}
	}
	return nil
}

func rrOf(r Record, owner string) dns.RR {
	h := dns.RR_Header{Name: dns.Fqdn(owner), Class: dns.ClassINET, Ttl: r.TTL}
	switch r.Type {
	case "A":
		h.Rrtype = dns.TypeA
		return &dns.A{Hdr: h, A: net.ParseIP(r.Value).To4()}
	case "AAAA":
		h.Rrtype = dns.TypeAAAA
		return &dns.AAAA{Hdr: h, AAAA: net.ParseIP(r.Value)}
	default:
		h.Rrtype = dns.TypeCNAME
		return &dns.CNAME{Hdr: h, Target: dns.Fqdn(r.Value)}
	}
}

// Lookup answers a query from the table.
//
//	exists: the name is defined locally. With no matching records this means
//	        NODATA (NOERROR, empty answer), never "ask upstream".
//	tail:   a CNAME chain ended at a name that is not local; the caller may resolve it.
func (t *Table) Lookup(name string, qtype uint16) (rrs []dns.RR, tail string, exists bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	cur := normName(name)
	for hop := 0; hop <= maxCNAMEHops; hop++ {
		recs := t.match(cur)
		if len(recs) == 0 {
			if hop == 0 {
				return nil, "", false
			}
			return rrs, cur, true // chain left the table
		}
		if recs[0].Type == "CNAME" {
			rrs = append(rrs, rrOf(recs[0], cur))
			if qtype == dns.TypeCNAME {
				return rrs, "", true
			}
			cur = recs[0].Value
			continue
		}
		for _, r := range recs {
			switch {
			case qtype == dns.TypeA && r.Type == "A",
				qtype == dns.TypeAAAA && r.Type == "AAAA",
				qtype == dns.TypeANY:
				rrs = append(rrs, rrOf(r, cur))
			}
		}
		return rrs, "", true
	}
	return rrs, "", true // CNAME loop or chain too long: return what we have
}

// Reverse returns the host names of local A/AAAA records for a reverse lookup name.
func (t *Table) Reverse(arpa string) []string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return append([]string(nil), t.rev[normName(arpa)]...)
}

// MatchRecords returns the raw admin records that match name (exact or closest wildcard)
// without expanding CNAME chains. Used by the Domain Debugger.
func (t *Table) MatchRecords(name string) []Record {
	t.mu.RLock()
	defer t.mu.RUnlock()
	rs := t.match(normName(name))
	if len(rs) == 0 {
		return nil
	}
	return append([]Record(nil), rs...)
}
