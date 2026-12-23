package localdns

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/miekg/dns"
)

func TestCanonRejectsBadRecords(t *testing.T) {
	long := strings.Repeat("a", 64)
	tooLong := strings.Repeat("a.", 130) + "lan"
	cases := []struct {
		why string
		r   Record
	}{
		{"empty name", Record{Name: "", Type: "A", Value: "1.2.3.4"}},
		{"leading hyphen", Record{Name: "-x.lan", Type: "A", Value: "1.2.3.4"}},
		{"trailing hyphen", Record{Name: "x-.lan", Type: "A", Value: "1.2.3.4"}},
		{"empty label", Record{Name: "a..lan", Type: "A", Value: "1.2.3.4"}},
		{"space", Record{Name: "my nas.lan", Type: "A", Value: "1.2.3.4"}},
		{"label over 63", Record{Name: long + ".lan", Type: "A", Value: "1.2.3.4"}},
		{"name over 253", Record{Name: tooLong, Type: "A", Value: "1.2.3.4"}},
		{"wildcard not first", Record{Name: "a.*.lan", Type: "A", Value: "1.2.3.4"}},
		{"bare wildcard", Record{Name: "*", Type: "A", Value: "1.2.3.4"}},
		{"unknown type", Record{Name: "x.lan", Type: "MX", Value: "1.2.3.4"}},
		{"A with IPv6", Record{Name: "x.lan", Type: "A", Value: "::1"}},
		{"A with host", Record{Name: "x.lan", Type: "A", Value: "nas.lan"}},
		{"A incomplete", Record{Name: "x.lan", Type: "A", Value: "1.2.3"}},
		{"A leading zeros (ambiguous octal)", Record{Name: "x.lan", Type: "A", Value: "192.168.001.010"}},
		{"AAAA with IPv4", Record{Name: "x.lan", Type: "AAAA", Value: "1.2.3.4"}},
		{"AAAA v4-mapped", Record{Name: "x.lan", Type: "AAAA", Value: "::ffff:1.2.3.4"}},
		{"CNAME to itself", Record{Name: "x.lan", Type: "CNAME", Value: "X.lan."}},
		{"CNAME bad target", Record{Name: "x.lan", Type: "CNAME", Value: "bad target"}},
		{"CNAME wildcard", Record{Name: "*.lan", Type: "CNAME", Value: "y.lan"}},
		{"ttl too large", Record{Name: "x.lan", Type: "A", Value: "1.2.3.4", TTL: maxTTL + 1}},
		{"comment too long", Record{Name: "x.lan", Type: "A", Value: "1.2.3.4", Comment: strings.Repeat("c", 201)}},
	}
	for _, c := range cases {
		_, err := canon(c.r)
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", c.why, err)
		}
	}
}

func TestCanonNormalizes(t *testing.T) {
	cases := []struct{ in, want Record }{
		{Record{Name: " NAS.Home.LAN. ", Type: "a", Value: " 192.168.1.10 "}, Record{Name: "nas.home.lan", Type: "A", Value: "192.168.1.10", TTL: 300}},
		{Record{Name: "v6.lan", Type: "aaaa", Value: "2001:0DB8:0:0:0:0:0:1"}, Record{Name: "v6.lan", Type: "AAAA", Value: "2001:db8::1", TTL: 300}},
		{Record{Name: "alias.lan", Type: "cname", Value: "NAS.lan."}, Record{Name: "alias.lan", Type: "CNAME", Value: "nas.lan", TTL: 300}},
		{Record{Name: "*.apps.lan", Type: "A", Value: "10.0.0.5", TTL: 60, Comment: "  wild "}, Record{Name: "*.apps.lan", Type: "A", Value: "10.0.0.5", TTL: 60, Comment: "wild"}},
		{Record{Name: "nas", Type: "A", Value: "10.0.0.5"}, Record{Name: "nas", Type: "A", Value: "10.0.0.5", TTL: 300}},
		{Record{Name: "my_host.lan", Type: "A", Value: "10.0.0.5"}, Record{Name: "my_host.lan", Type: "A", Value: "10.0.0.5", TTL: 300}},
	}
	for _, c := range cases {
		got, err := canon(c.in)
		if err != nil || got != c.want {
			t.Errorf("canon(%+v) = %+v, %v\nwant %+v", c.in, got, err, c.want)
		}
	}
}

func TestAddConflicts(t *testing.T) {
	tb := NewTable()
	add := func(n, ty, v string) error { _, err := tb.Add(Record{Name: n, Type: ty, Value: v}); return err }

	for _, ok := range [][3]string{
		{"nas.lan", "A", "10.0.0.1"},
		{"nas.lan", "A", "10.0.0.2"},   // round robin
		{"nas.lan", "AAAA", "fd00::1"}, // dual stack
		{"alias.lan", "CNAME", "nas.lan"},
	} {
		if err := add(ok[0], ok[1], ok[2]); err != nil {
			t.Fatalf("%v: %v", ok, err)
		}
	}
	for why, c := range map[string][3]string{
		"exact duplicate":     {"NAS.lan.", "a", "10.0.0.1"},
		"second CNAME":        {"alias.lan", "CNAME", "other.lan"},
		"A beside a CNAME":    {"alias.lan", "A", "10.0.0.9"},
		"CNAME beside an A":   {"nas.lan", "CNAME", "other.lan"},
		"CNAME beside a AAAA": {"nas.lan", "CNAME", "other.lan"},
	} {
		if err := add(c[0], c[1], c[2]); !errors.Is(err, ErrConflict) {
			t.Errorf("%s: err = %v, want ErrConflict", why, err)
		}
	}
	if tb.Len() != 4 {
		t.Errorf("Len = %d, want 4", tb.Len())
	}
}

func TestAddLimit(t *testing.T) {
	old := maxRecords
	maxRecords = 2
	t.Cleanup(func() { maxRecords = old })
	tb := NewTable()
	for _, n := range []string{"a.lan", "b.lan"} {
		if _, err := tb.Add(Record{Name: n, Type: "A", Value: "10.0.0.1"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tb.Add(Record{Name: "c.lan", Type: "A", Value: "10.0.0.1"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
}

func TestDeleteAndListOrder(t *testing.T) {
	tb := NewTable()
	b, _ := tb.Add(Record{Name: "b.lan", Type: "A", Value: "10.0.0.2"})
	tb.Add(Record{Name: "a.lan", Type: "AAAA", Value: "fd00::1"})
	tb.Add(Record{Name: "a.lan", Type: "A", Value: "10.0.0.1"})

	var got []string
	for _, r := range tb.List() {
		got = append(got, r.Name+" "+r.Type)
	}
	if want := []string{"a.lan A", "a.lan AAAA", "b.lan A"}; !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
	if !tb.Delete(b.ID) || tb.Delete(b.ID) || tb.Delete("nope") {
		t.Error("Delete must succeed once and then report false")
	}
	if rrs, _, exists := tb.Lookup("b.lan", dns.TypeA); exists || len(rrs) != 0 {
		t.Error("deleted record still resolves")
	}
	// List returns a copy
	l := tb.List()
	l[0].Name = "changed"
	if tb.List()[0].Name == "changed" {
		t.Error("List must return a copy")
	}
}

func TestReplaceKeepsIDsAndSkipsBadEntries(t *testing.T) {
	tb := NewTable()
	skipped := tb.Replace([]Record{
		{ID: "id-b", Name: "b.lan", Type: "A", Value: "10.0.0.2"},
		{ID: "id-a", Name: "a.lan", Type: "A", Value: "10.0.0.1"},
		{ID: "dup", Name: "a.lan", Type: "A", Value: "10.0.0.1"}, // duplicate
		{ID: "bad", Name: "bad name", Type: "A", Value: "10.0.0.3"},
		{Name: "noid.lan", Type: "A", Value: "10.0.0.4"}, // gets a fresh ID
	})
	if skipped != 2 {
		t.Errorf("skipped = %d, want 2", skipped)
	}
	ids := map[string]string{}
	for _, r := range tb.List() {
		ids[r.Name] = r.ID
	}
	if ids["a.lan"] != "id-a" || ids["b.lan"] != "id-b" {
		t.Errorf("IDs were not preserved: %v", ids)
	}
	if ids["noid.lan"] == "" {
		t.Error("a record without an ID must get one")
	}
}

func TestLookup(t *testing.T) {
	tb := NewTable()
	for _, r := range []Record{
		{Name: "nas.lan", Type: "A", Value: "10.0.0.1", TTL: 60},
		{Name: "nas.lan", Type: "A", Value: "10.0.0.2"},
		{Name: "nas.lan", Type: "AAAA", Value: "fd00::1"},
		{Name: "only4.lan", Type: "A", Value: "10.0.0.9"},
		{Name: "web.lan", Type: "CNAME", Value: "nas.lan"},
		{Name: "chain.lan", Type: "CNAME", Value: "web.lan"},
		{Name: "out.lan", Type: "CNAME", Value: "example.com"},
		{Name: "loop1.lan", Type: "CNAME", Value: "loop2.lan"},
		{Name: "loop2.lan", Type: "CNAME", Value: "loop1.lan"},
		{Name: "*.apps.lan", Type: "A", Value: "10.0.1.1"},
		{Name: "*.b.apps.lan", Type: "A", Value: "10.0.2.2"},
		{Name: "exact.apps.lan", Type: "A", Value: "10.0.3.3"},
	} {
		if _, err := tb.Add(r); err != nil {
			t.Fatalf("%+v: %v", r, err)
		}
	}
	type res struct {
		n      int
		first  string
		tail   string
		exists bool
	}
	describe := func(name string, qt uint16) res {
		rrs, tail, ex := tb.Lookup(name, qt)
		r := res{n: len(rrs), tail: tail, exists: ex}
		if len(rrs) > 0 {
			r.first = strings.TrimSpace(strings.Split(rrs[len(rrs)-1].String(), "\t")[len(strings.Split(rrs[len(rrs)-1].String(), "\t"))-1])
		}
		return r
	}

	if r := describe("nas.lan", dns.TypeA); r.n != 2 || !r.exists {
		t.Errorf("A = %+v, want two records", r)
	}
	if r := describe("NAS.LAN", dns.TypeAAAA); r.n != 1 || r.first != "fd00::1" {
		t.Errorf("AAAA (case-insensitive) = %+v", r)
	}
	if r := describe("only4.lan", dns.TypeAAAA); r.n != 0 || !r.exists {
		t.Errorf("AAAA on an A-only name must be NODATA (exists, empty), got %+v", r)
	}
	if r := describe("nas.lan", dns.TypeMX); r.n != 0 || !r.exists {
		t.Errorf("MX = %+v, want NODATA", r)
	}
	if r := describe("nas.lan", dns.TypeANY); r.n != 3 {
		t.Errorf("ANY = %+v, want all three", r)
	}
	if r := describe("nothing.lan", dns.TypeA); r.exists || r.n != 0 {
		t.Errorf("unknown name = %+v", r)
	}

	// TTLs
	rrs, _, _ := tb.Lookup("nas.lan", dns.TypeA)
	ttls := map[uint32]bool{}
	for _, rr := range rrs {
		ttls[rr.Header().Ttl] = true
	}
	if !ttls[60] || !ttls[defaultTTL] {
		t.Errorf("TTLs = %v, want 60 and the default", ttls)
	}

	// CNAME chains
	rrs, tail, _ := tb.Lookup("chain.lan", dns.TypeA)
	if len(rrs) != 4 || tail != "" { // chain->web, web->nas, nas A x2
		t.Errorf("chain = %d records, tail %q", len(rrs), tail)
	}
	if rrs, _, _ := tb.Lookup("chain.lan", dns.TypeCNAME); len(rrs) != 1 {
		t.Errorf("CNAME query must return just the CNAME, got %d", len(rrs))
	}
	if rrs, tail, ex := tb.Lookup("out.lan", dns.TypeA); len(rrs) != 1 || tail != "example.com" || !ex {
		t.Errorf("external target: %d records, tail %q", len(rrs), tail)
	}
	if _, _, ex := tb.Lookup("loop1.lan", dns.TypeA); !ex { // must terminate
		t.Error("a CNAME loop must still terminate and count as local")
	}

	// wildcards: exact beats wildcard, the closest wildcard wins, the apex does not match
	for name, want := range map[string]string{
		"anything.apps.lan": "10.0.1.1",
		"x.b.apps.lan":      "10.0.2.2",
		"deep.x.b.apps.lan": "10.0.2.2",
		"exact.apps.lan":    "10.0.3.3",
	} {
		if r := describe(name, dns.TypeA); r.first != want {
			t.Errorf("%s -> %q, want %s", name, r.first, want)
		}
	}
	if _, _, ex := tb.Lookup("apps.lan", dns.TypeA); ex {
		t.Error("*.apps.lan must not match apps.lan itself")
	}
}

func TestReverse(t *testing.T) {
	tb := NewTable()
	tb.Add(Record{Name: "nas.lan", Type: "A", Value: "192.168.0.10"})
	tb.Add(Record{Name: "alias.lan", Type: "A", Value: "192.168.0.10"})
	tb.Add(Record{Name: "v6.lan", Type: "AAAA", Value: "fd00::1"})
	tb.Add(Record{Name: "*.wild.lan", Type: "A", Value: "192.168.0.99"})
	tb.Add(Record{Name: "cname.lan", Type: "CNAME", Value: "nas.lan"})

	got := tb.Reverse("10.0.168.192.in-addr.arpa.")
	if want := []string{"alias.lan", "nas.lan"}; !reflect.DeepEqual(got, want) {
		t.Errorf("reverse = %v, want %v", got, want)
	}
	arpa, _ := dns.ReverseAddr("fd00::1")
	if got := tb.Reverse(arpa); !reflect.DeepEqual(got, []string{"v6.lan"}) {
		t.Errorf("v6 reverse = %v", got)
	}
	if got := tb.Reverse("99.0.168.192.in-addr.arpa"); len(got) != 0 {
		t.Errorf("wildcards must not create PTR records, got %v", got)
	}
	if got := tb.Reverse("1.1.1.1.in-addr.arpa"); len(got) != 0 {
		t.Errorf("unknown = %v", got)
	}
}
