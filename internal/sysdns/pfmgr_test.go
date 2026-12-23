package sysdns

import "testing"

func TestRetarget(t *testing.T) {
	cases := []struct {
		in, want string
		changed  bool
	}{
		// as printed by pfctl -s nat
		{"rdr pass on lo0 inet proto tcp from any to 127.0.0.1 port = 53 -> 127.0.0.1 port 5300",
			"rdr pass on lo0 inet proto tcp from any to 127.0.0.1 port = 53 -> 127.0.0.1 port 5454", true},
		// as written by hand
		{"rdr pass on en0 inet proto udp from any to 192.168.0.203 port 53 -> 192.168.0.203 port 5300",
			"rdr pass on en0 inet proto udp from any to 192.168.0.203 port 53 -> 192.168.0.203 port 5454", true},
		{"rdr pass on en0 inet proto tcp from any to any port = 80 -> 127.0.0.1 port 8080",
			"rdr pass on en0 inet proto tcp from any to any port = 80 -> 127.0.0.1 port 8080", false},
		{"rdr pass on lo0 inet proto tcp from any to 127.0.0.1 port = 530 -> 127.0.0.1 port 1",
			"rdr pass on lo0 inet proto tcp from any to 127.0.0.1 port = 530 -> 127.0.0.1 port 1", false},
		{`rdr-anchor "com.apple/*" all`, `rdr-anchor "com.apple/*" all`, false},
	}
	for _, c := range cases {
		got, changed := retarget(c.in, 5454)
		if got != c.want || changed != c.changed {
			t.Errorf("retarget(%q) = %q, %v; want %q, %v", c.in, got, changed, c.want, c.changed)
		}
	}
}
