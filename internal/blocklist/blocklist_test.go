package blocklist

import (
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

type fakeGravity struct {
	set   map[string]bool
	byID  map[int64]map[string]bool
	calls int
}

func (f *fakeGravity) Has(names []string) bool {
	f.calls++
	for _, n := range names {
		if f.set[n] {
			return true
		}
	}
	return false
}

func (f *fakeGravity) HasIn(names []string, listIDs []int64) bool {
	f.calls++
	if len(listIDs) == 0 {
		return false
	}
	for _, id := range listIDs {
		m := f.byID[id]
		if m == nil {
			continue
		}
		for _, n := range names {
			if m[n] {
				return true
			}
		}
	}
	return false
}

func TestParseAndMatch(t *testing.T) {
	src := `# comment
127.0.0.1 localhost
0.0.0.0 ads.example.com tracker.example.net
plain.example.org
||adblock.example.io^
example.com##.banner
`
	set := Parse(strings.NewReader(src))
	for _, d := range []string{"ads.example.com", "tracker.example.net", "plain.example.org", "adblock.example.io"} {
		if _, ok := set[d]; !ok {
			t.Errorf("missing %s", d)
		}
	}
	if _, ok := set["localhost"]; ok {
		t.Error("localhost must be skipped")
	}
	if _, ok := set["example.com"]; ok {
		t.Error("cosmetic filter must be skipped")
	}

	m := NewMatcher(nil)
	m.Swap(Rules{Block: set, Allow: map[string]struct{}{"good.ads.example.com": {}}})
	cases := map[string]bool{
		"ads.example.com":           true,
		"x.y.ads.example.com":       true,
		"good.ads.example.com":      false,
		"deep.good.ads.example.com": false,
		"example.com":               false,
	}
	for name, want := range cases {
		if got := m.Blocked(name); got != want {
			t.Errorf("Blocked(%q)=%v want %v", name, got, want)
		}
	}
}

func TestWildcardAndRegex(t *testing.T) {
	var blockRe, allowRe []*regexp.Regexp
	add := func(raw string, allow bool) {
		_, typ, re, err := ParseRule(raw)
		if err != nil || typ == RuleExact {
			t.Fatalf("ParseRule(%q): typ=%v err=%v", raw, typ, err)
		}
		if allow {
			allowRe = append(allowRe, re)
		} else {
			blockRe = append(blockRe, re)
		}
	}
	add("*.tracker.net", false)
	add("ads*.example.com", false)
	add(`/^(metrics|telemetry)\d*\./`, false)
	add(`/^ok\./`, true)

	m := NewMatcher(nil)
	m.Swap(Rules{BlockRe: blockRe, AllowRe: allowRe})
	cases := map[string]bool{
		"a.tracker.net":        true,
		"x.a.tracker.net":      true,
		"tracker.net":          false,
		"ads1.example.com":     true,
		"sub.ads1.example.com": true,
		"example.com":          false,
		"metrics42.foo.com":    true,
		"telemetry.foo.com":    true,
		"mymetrics.foo.com":    false,
		"ok.a.tracker.net":     false,
	}
	for name, want := range cases {
		if got := m.Blocked(name); got != want {
			t.Errorf("Blocked(%q)=%v want %v", name, got, want)
		}
	}
	for _, bad := range []string{"/(unclosed/", "a b.com", "foo/bar", "ex*mple!.com"} {
		if _, _, _, err := ParseRule(bad); err == nil {
			t.Errorf("ParseRule(%q) should fail", bad)
		}
	}
	if n, typ, _, _ := ParseRule("Example.COM."); n != "example.com" || typ != RuleExact {
		t.Errorf("exact normalisation failed: %q %v", n, typ)
	}
}

func TestGravityAndDecisionCache(t *testing.T) {
	g := &fakeGravity{set: map[string]bool{"ads.example.com": true, "safe.net": true}}
	m := NewMatcher(g)
	m.Swap(Rules{Allow: map[string]struct{}{"safe.net": {}}})

	if !m.Blocked("x.ads.example.com") {
		t.Fatal("subdomain of a gravity domain must be blocked")
	}
	if g.calls != 1 {
		t.Fatalf("calls=%d want 1", g.calls)
	}
	m.Blocked("x.ads.example.com")
	m.Blocked("x.ads.example.com")
	if g.calls != 1 {
		t.Errorf("verdict should be cached, calls=%d", g.calls)
	}
	if m.Blocked("safe.net") {
		t.Error("allow rule must beat gravity")
	}
	before := g.calls
	m.Swap(Rules{}) // rules changed -> cache dropped
	m.Blocked("x.ads.example.com")
	if g.calls != before+1 {
		t.Errorf("cache should reset on Swap, calls=%d", g.calls)
	}
}

func TestSuffixes(t *testing.T) {
	got := suffixes("a.b.example.com")
	want := []string{"a.b.example.com", "b.example.com", "example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	if len(suffixes("com")) != 0 {
		t.Error("bare TLD must yield no suffixes")
	}
}

func TestPerClientRulesAndPause(t *testing.T) {
	set := func(d ...string) map[string]struct{} {
		m := map[string]struct{}{}
		for _, x := range d {
			m[x] = struct{}{}
		}
		return m
	}
	m := NewMatcher(nil)
	m.SetClientIPs(map[string]string{"10.0.0.2": "A", "10.0.0.3": "B"})
	m.Swap(Rules{
		Block: set("news.example.org"), // global deny
		Clients: map[string]*Rules{
			"A": {Block: set("ads.example.com")},  // A only
			"B": {Allow: set("news.example.org")}, // B overrides the global deny
		},
	})
	cases := []struct {
		name, ip string
		want     bool
	}{
		{"ads.example.com", "10.0.0.2", true},
		{"ads.example.com", "10.0.0.3", false},
		{"ads.example.com", "10.0.0.9", false}, // unknown client
		{"news.example.org", "10.0.0.2", true},
		{"news.example.org", "10.0.0.3", false},
		{"news.example.org", "10.0.0.9", true},
	}
	for _, c := range cases {
		if got := m.Check(c.name, c.ip); got != c.want {
			t.Errorf("Check(%q,%q)=%v want %v", c.name, c.ip, got, c.want)
		}
	}
	m.PauseClient("A", time.Hour)
	if m.Check("ads.example.com", "10.0.0.2") || m.Check("news.example.org", "10.0.0.2") {
		t.Error("paused client must not be blocked")
	}
	if !m.Check("news.example.org", "10.0.0.9") {
		t.Error("pausing A must not affect others")
	}
	m.ResumeClient("A")
	if !m.Check("ads.example.com", "10.0.0.2") {
		t.Error("resume failed")
	}
}

func TestFlushDecisions(t *testing.T) {
	g := &fakeGravity{set: map[string]bool{"ads.example.com": true}}
	m := NewMatcher(g)
	m.Blocked("ads.example.com")
	m.Blocked("ads.example.com")
	if g.calls != 1 {
		t.Fatalf("verdict should be cached, calls=%d", g.calls)
	}
	m.FlushDecisions()
	if !m.Blocked("ads.example.com") || g.calls != 2 {
		t.Errorf("verdict must be recomputed after a flush, calls=%d", g.calls)
	}
}

func TestDynamicAdDomains(t *testing.T) {
	// 1. Gravity has apex domain amusedlotus.com
	g := &fakeGravity{set: map[string]bool{"amusedlotus.com": true}}
	m := NewMatcher(g)

	// Apex domain lookup
	if !m.Blocked("amusedlotus.com") {
		t.Fatal("apex domain amusedlotus.com must be blocked")
	}
	if g.calls != 1 {
		t.Fatalf("calls=%d want 1", g.calls)
	}

	// Subdomain stg.amusedlotus.com hits cached apex domain in cache
	if !m.Blocked("stg.amusedlotus.com") {
		t.Fatal("subdomain stg.amusedlotus.com must be blocked")
	}
	if g.calls != 1 {
		t.Errorf("stg.amusedlotus.com should hit parent cache, calls=%d want 1", g.calls)
	}

	// 2. Regex domain covers the staging subdomain
	m3 := NewMatcher(nil)
	re, err := regexp.Compile(`(?i)^stg\.amusedlotus\.com$`)
	if err != nil {
		t.Fatal(err)
	}
	m3.Swap(Rules{
		BlockRe: []*regexp.Regexp{re},
	})
	if !m3.Blocked("stg.amusedlotus.com") {
		t.Error("regex must block stg.amusedlotus.com")
	}

	// 3. Automatic detection: <digit>.stg.<domain> blocks that name, stg.<domain> and
	// <domain>; <digit>.stg.<ad>.<domain> also blocks <ad>.<domain> and the registrable
	// <domain>. Other digits are not added one by one: the parents already cover them.
	blockedSet := func(m *Matcher) []string {
		var l []string
		for d := range m.snap.Load().Block {
			l = append(l, d)
		}
		sort.Strings(l)
		return l
	}

	t.Run("four labels", func(t *testing.T) {
		m := NewMatcher(nil)
		var persisted []string
		m.SetOnBlock(func(d string) { persisted = append(persisted, d) })

		if !m.Blocked("1.stg.amusedlotus.com") {
			t.Fatal("1.stg.amusedlotus.com must be blocked")
		}
		want := []string{"1.stg.amusedlotus.com", "amusedlotus.com", "stg.amusedlotus.com"}
		if got := blockedSet(m); !reflect.DeepEqual(got, want) {
			t.Errorf("block list = %v, want %v", got, want)
		}
		sort.Strings(persisted)
		if !reflect.DeepEqual(persisted, want) {
			t.Errorf("persisted = %v, want %v", persisted, want)
		}

		m.FlushDecisions()
		for _, d := range want {
			if !m.Blocked(d) {
				t.Errorf("%s must stay blocked after a decision cache flush", d)
			}
		}
	})

	t.Run("five labels", func(t *testing.T) {
		m := NewMatcher(nil)
		var persisted []string
		m.SetOnBlock(func(d string) { persisted = append(persisted, d) })

		if !m.Blocked("1.stg.cafe.amusedlotus.com") {
			t.Fatal("1.stg.cafe.amusedlotus.com must be blocked")
		}
		want := []string{"1.stg.cafe.amusedlotus.com", "amusedlotus.com", "cafe.amusedlotus.com", "stg.cafe.amusedlotus.com"}
		if got := blockedSet(m); !reflect.DeepEqual(got, want) {
			t.Errorf("block list = %v, want %v", got, want)
		}
		sort.Strings(persisted)
		if !reflect.DeepEqual(persisted, want) {
			t.Errorf("persisted = %v, want %v", persisted, want)
		}
	})

	t.Run("allow rule wins and nothing is added", func(t *testing.T) {
		m := NewMatcher(nil)
		m.Swap(Rules{Allow: map[string]struct{}{"1.stg.amusedlotus.com": {}}})
		if m.Blocked("1.stg.amusedlotus.com") {
			t.Error("allowed domain must not be blocked")
		}
		if got := blockedSet(m); len(got) != 0 {
			t.Errorf("block list = %v, want empty", got)
		}
	})

	t.Run("other names are not detected", func(t *testing.T) {
		for _, d := range []string{
			"stg.amusedlotus.com",       // no digit label
			"a.stg.amusedlotus.com",     // not a digit
			"10.stg.amusedlotus.com",    // two digits
			"1.dev.amusedlotus.com",     // not stg
			"1.stg.com",                 // too few labels
			"1.stg.a.b.amusedlotus.com", // too many labels
			"normal.amusedlotus.com",    // ordinary subdomain
		} {
			m := NewMatcher(nil)
			if m.Blocked(d) {
				t.Errorf("%s must not be blocked", d)
			}
			if got := blockedSet(m); len(got) != 0 {
				t.Errorf("%s added %v to the block list", d, got)
			}
		}
	})
}
