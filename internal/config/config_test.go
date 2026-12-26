package config

import "testing"

func TestLocalListenAddress(t *testing.T) {
	for host, want := range map[string]string{
		"localhost":   "127.0.0.1:11245",
		"127.0.0.1":   "127.0.0.1:11245",
		"::1":         "[::1]:11245",
		"0.0.0.0":     "",
		"::":          "",
		"192.0.2.1":   "",
		"example.org": "",
	} {
		t.Run(host, func(t *testing.T) {
			got, err := (Config{Host: host, Port: 11245}).LocalListenAddress()
			if got != want || (err == nil) != (want != "") {
				t.Fatalf("got (%q, %v), want %q", got, err, want)
			}
		})
	}
}
