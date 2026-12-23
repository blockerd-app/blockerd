package store

import "testing"

func TestGravity(t *testing.T) {
	g, err := OpenGravity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if err := g.Replace(1, map[string]struct{}{"ads.example.com": {}, "t.net": {}}); err != nil {
		t.Fatal(err)
	}
	if !g.Has([]string{"x.ads.example.com", "ads.example.com"}) || g.Has([]string{"example.com"}) {
		t.Error("lookup wrong")
	}
	if n, _ := g.Loaded(); n[1] != 2 {
		t.Errorf("loaded=%v", n)
	}
	_ = g.Replace(1, map[string]struct{}{"other.org": {}}) // replace drops old rows
	if g.Has([]string{"ads.example.com"}) || !g.Has([]string{"other.org"}) {
		t.Error("replace wrong")
	}
	_ = g.Remove(1)
	if g.Has([]string{"other.org"}) {
		t.Error("remove wrong")
	}
}
