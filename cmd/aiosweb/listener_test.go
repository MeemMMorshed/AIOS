package main

import "testing"

func TestContainerListenerRequiresExplicitLoopbackAuthority(t *testing.T) {
	for _, c := range []struct{ address, host string }{
		{"0.0.0.0:0", ""}, {"0.0.0.0:0", "example.com:7400"},
		{"0.0.0.0:0", "127.0.0.1:0"}, {"0.0.0.0:0", "127.0.0.1:65536"},
		{"0.0.0.0:0", "user@127.0.0.1:7400"},
	} {
		if l, _, err := webListener(c.address, c.host); err == nil {
			l.Close()
			t.Fatal("unsafe listener accepted")
		}
	}
}
