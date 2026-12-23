package blocklist

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
)

// embeddedDefaultListGZ is a gzip-compressed snapshot of the MIT-licensed
// default ad/tracker blocklist (StevenBlack unified hosts, normalized to one
// domain per line). It is seeded into gravity.db on first startup so BlockerD
// protects immediately offline or behind corporate firewalls, and is then
// kept up to date from https://downloads.blockerd.app/lists/default.txt.
//
// Refresh with: make update-embedded-list
//
//go:embed default_hosts.txt.gz
var embeddedDefaultListGZ []byte

// ParseEmbeddedDefaultList decompresses and parses the built-in default blocklist.
func ParseEmbeddedDefaultList() (map[string]struct{}, error) {
	if len(embeddedDefaultListGZ) == 0 {
		return nil, fmt.Errorf("embedded default blocklist is empty")
	}
	zr, err := gzip.NewReader(bytes.NewReader(embeddedDefaultListGZ))
	if err != nil {
		return nil, fmt.Errorf("decompress embedded default blocklist: %w", err)
	}
	defer zr.Close()
	set := Parse(zr)
	if len(set) == 0 {
		return nil, fmt.Errorf("no domains found in embedded default blocklist")
	}
	return set, nil
}
