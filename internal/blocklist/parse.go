package blocklist

import (
	"bufio"
	"io"
	"net"
	"strings"
)

var skipHosts = map[string]bool{
	"localhost": true, "localhost.localdomain": true, "local": true, "broadcasthost": true,
	"ip6-localhost": true, "ip6-loopback": true, "ip6-localnet": true,
	"ip6-mcastprefix": true, "ip6-allnodes": true, "ip6-allrouters": true, "ip6-allhosts": true,
	"0.0.0.0": true, "blockerd.app": true,
}

// publicSuffixes guards against upstream list poisoning blocking an entire
// country second-level domain (e.g. co.uk, com.au).
var publicSuffixes = map[string]bool{
	"co.uk": true, "org.uk": true, "gov.uk": true, "ac.uk": true, "me.uk": true, "net.uk": true,
	"com.au": true, "net.au": true, "org.au": true, "gov.au": true,
	"co.jp": true, "ne.jp": true, "or.jp": true, "go.jp": true,
	"co.in": true, "net.in": true, "org.in": true, "gov.in": true,
	"com.br": true, "net.br": true, "org.br": true,
	"co.nz": true, "org.nz": true, "com.mx": true, "co.za": true,
	"com.sg": true, "com.hk": true, "co.kr": true, "com.tw": true,
	"com.cn": true, "net.cn": true, "org.cn": true, "com.tr": true,
	"com.ar": true, "com.my": true, "com.ph": true, "co.id": true, "co.th": true,
}

// Parse reads hosts-format, plain-domain and simple adblock (||domain^) lists.
func Parse(r io.Reader) map[string]struct{} {
	out := make(map[string]struct{}, 1<<16)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.Contains(line, "##") || strings.Contains(line, "#@#") {
			continue // cosmetic filters
		}
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '!' || line[0] == '[' {
			continue
		}
		if strings.HasPrefix(line, "||") {
			d := line[2:]
			if j := strings.IndexAny(d, "^$/"); j >= 0 {
				d = d[:j]
			}
			add(out, d)
			continue
		}
		f := strings.Fields(line)
		if len(f) == 1 {
			if net.ParseIP(f[0]) == nil {
				add(out, f[0])
			}
			continue
		}
		if net.ParseIP(f[0]) == nil {
			continue
		}
		for _, h := range f[1:] {
			add(out, h)
		}
	}
	return out
}

func add(set map[string]struct{}, d string) {
	d = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(d), "."))
	d = strings.TrimPrefix(d, "*.")
	if skipHosts[d] || publicSuffixes[d] || strings.HasSuffix(d, ".blockerd.app") || !validDomain(d) {
		return
	}
	set[d] = struct{}{}
}

func validDomain(d string) bool {
	if len(d) < 3 || len(d) > 253 || !strings.Contains(d, ".") || strings.Contains(d, "..") {
		return false
	}
	if d[0] == '.' || d[0] == '-' || d[len(d)-1] == '.' || d[len(d)-1] == '-' {
		return false
	}
	for i := 0; i < len(d); i++ {
		c := d[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '.', c == '_':
		default:
			return false
		}
	}
	// Reject leading/trailing hyphen on any label and non-alpha/punycode TLD.
	lastDot := strings.LastIndexByte(d, '.')
	tld := d[lastDot+1:]
	if len(tld) < 2 {
		return false
	}
	isPuny := strings.HasPrefix(tld, "xn--")
	for i := 0; i < len(tld); i++ {
		c := tld[i]
		if !isPuny && (c < 'a' || c > 'z') {
			return false
		}
	}
	return true
}
