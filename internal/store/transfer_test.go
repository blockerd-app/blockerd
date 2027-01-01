package store

import (
	"errors"
	"strings"
	"testing"
)

func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func norm(s string) (string, error) {
	if strings.ContainsAny(s, " ") {
		return "", errors.New("invalid pattern")
	}
	return strings.ToLower(strings.TrimSpace(s)), nil
}

func ruleByDomain(t *testing.T, s *Store, d string) Rule {
	t.Helper()
	rs, _ := s.Rules()
	for _, r := range rs {
		if r.Domain == d {
			return r
		}
	}
	t.Fatalf("rule %s not found", d)
	return Rule{}
}

func TestExportImportMerge(t *testing.T) {
	a, b := openStore(t), openStore(t)

	// Server A: an extra list, one global rule, one rule limited to a named client.
	if err := a.AddList("https://example.com/extra.txt"); err != nil {
		t.Fatal(err)
	}
	mac, _ := a.ClientForIP("10.0.0.2")
	_ = a.RenameClient(mac, "macbook")
	_, _ = a.UpsertRule("*.ads.example.com", "deny", true, nil)
	_, _ = a.UpsertRule("ok.example.com", "allow", false, []string{mac})

	ex, err := a.Export(true, true)
	if err != nil {
		t.Fatal(err)
	}
	wantSeeded := 1 + len(StarterLists)
	if len(ex.Lists) != wantSeeded+1 || len(ex.Rules) != 2 || len(ex.Clients) != 1 || ex.Clients[0].Name != "macbook" {
		t.Fatalf("export: %+v", ex)
	}
	if only, _ := a.Export(false, true); len(only.Lists) != 0 || len(only.Rules) != 2 {
		t.Errorf("include=rules must omit lists: %+v", only)
	}

	// Server B already has the default list; everything else is new.
	res, err := b.Import(ex, false, norm)
	if err != nil {
		t.Fatal(err)
	}
	if res.Lists.Added != 1 || res.Lists.Existing != wantSeeded || res.Rules.Added != 2 || res.Clients.Created != 1 {
		t.Errorf("first import: %+v", res)
	}
	scoped := ruleByDomain(t, b, "ok.example.com")
	if scoped.Global || len(scoped.Clients) != 1 {
		t.Fatalf("scoped rule: %+v", scoped)
	}
	if cl, _ := b.Clients(); len(cl) != 1 || cl[0].Name != "macbook" || cl[0].IPs[0] != "10.0.0.2" || cl[0].Auto {
		t.Errorf("client was not recreated: %+v", cl)
	}

	// Importing the same document again changes nothing.
	res, err = b.Import(ex, false, norm)
	if err != nil || res.Rules.Added != 0 || res.Rules.Unchanged != 2 || res.Lists.Added != 0 || res.Clients.Matched != 1 || res.Clients.Created != 0 {
		t.Errorf("second import: %+v %v", res, err)
	}

	// Merge widens an existing rule and never narrows or removes.
	_, _ = b.UpsertRule("only.example.com", "deny", false, []string{scoped.Clients[0]})
	widen := Export{Rules: []ExportRule{{Domain: "only.example.com", Kind: "deny", Global: true}}}
	if res, _ = b.Import(widen, false, norm); res.Rules.Merged != 1 || !ruleByDomain(t, b, "only.example.com").Global {
		t.Errorf("widen: %+v", res)
	}
	narrow := Export{Rules: []ExportRule{{Domain: "only.example.com", Kind: "deny", Clients: []string{scoped.Clients[0]}}}}
	if res, _ = b.Import(narrow, false, norm); res.Rules.Unchanged != 1 || !ruleByDomain(t, b, "only.example.com").Global {
		t.Errorf("an import must not narrow a global rule: %+v", res)
	}

	// Dry run reports but changes nothing.
	before, _ := b.Rules()
	dry := Export{Rules: []ExportRule{{Domain: "new.example.com", Kind: "deny", Global: true}}}
	if res, _ = b.Import(dry, true, norm); !res.DryRun || res.Rules.Added != 1 {
		t.Errorf("dry run result: %+v", res)
	}
	if after, _ := b.Rules(); len(after) != len(before) {
		t.Error("dry run must not write")
	}

	// Bad entries are reported, good ones still apply.
	mixed := Export{
		Lists: []ExportList{{URL: "ftp://nope"}, {URL: "https://example.org/ok.txt", Enabled: true}},
		Rules: []ExportRule{
			{Domain: "has space", Kind: "deny", Global: true},
			{Domain: "a.example.com", Kind: "block", Global: true},
			{Domain: "ghost.example.com", Kind: "deny", Clients: []string{"deadbeef00"}},
			{Domain: "fine.example.com", Kind: "deny", Global: true},
		},
	}
	res, err = b.Import(mixed, false, norm)
	if err != nil || len(res.Rules.Invalid) != 3 || len(res.Lists.Invalid) != 1 || res.Rules.Added != 1 || res.Lists.Added != 1 {
		t.Errorf("mixed import: %+v %v", res, err)
	}
}
