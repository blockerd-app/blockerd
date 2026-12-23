package blocklist

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type RuleType int

const (
	RuleExact    RuleType = iota // example.com            (domain + all subdomains)
	RuleWildcard                 // *.example.com, ads*.x.com
	RuleRegex                    // /^track(er)?\d*\./
)

const maxPatternLen = 256

// ParseRule validates a user rule and returns its canonical stored form, its
// type, and (for wildcard/regex rules) a compiled matcher.
//
//   - exact:    "example.com" matches example.com and every subdomain.
//   - wildcard: "*" matches any characters, dots included. The pattern is
//     anchored to the whole name and also covers subdomains of whatever it
//     matches. "*.example.com" matches a.example.com, not example.com.
//   - regex:    "/pattern/" is a Go (RE2) regular expression, case-insensitive,
//     NOT anchored: use ^ and $ yourself.
func ParseRule(raw string) (string, RuleType, *regexp.Regexp, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxPatternLen {
		return "", 0, nil, errors.New("rule must be 1-256 characters")
	}
	if len(raw) >= 3 && raw[0] == '/' && raw[len(raw)-1] == '/' {
		re, err := regexp.Compile("(?i)" + raw[1:len(raw)-1])
		if err != nil {
			return "", 0, nil, fmt.Errorf("invalid regex: %v", err)
		}
		return raw, RuleRegex, re, nil
	}
	d := strings.ToLower(strings.TrimSuffix(raw, "."))
	if strings.Contains(d, "*") {
		for i := 0; i < len(d); i++ {
			c := d[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '*') {
				return "", 0, nil, errors.New("wildcards may only contain letters, digits, - . _ and *; wrap regexes in /slashes/")
			}
		}
		parts := strings.Split(d, "*")
		for i, p := range parts {
			parts[i] = regexp.QuoteMeta(p)
		}
		re := regexp.MustCompile(`^(?:.*\.)?` + strings.Join(parts, ".*") + `$`)
		return d, RuleWildcard, re, nil
	}
	if strings.ContainsAny(d, " /:\\") {
		return "", 0, nil, errors.New("enter a domain like example.com, a wildcard like *.example.com, or a /regex/")
	}
	return d, RuleExact, nil, nil
}
