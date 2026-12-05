package handler

import "testing"

func TestSameServer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"https://api.example.com/v1", "https://api.example.com/v2/chat", true},
		{"https://api.example.com/v1", "https://API.Example.com:443/v1", true},
		{"http://localhost:11434/v1", "http://localhost:11434", true},
		{"https://api.example.com/v1", "https://api.example.com.taken.example/v1", false},
		{"https://api.example.com/v1", "https://taken.example/api.example.com/v1", false},
		{"https://api.example.com/v1", "https://api.example.com@taken.example/v1", false},
		{"https://api.example.com/v1", "http://api.example.com/v1", false},
		{"https://api.example.com/v1", "https://api.example.com:8443/v1", false},
		{"http://localhost:11434/v1", "http://localhost:11435/v1", false},
		{"", "https://api.example.com/v1", false},
		{"", "", false},
		{"not a url", "not a url", false},
	} {
		if got := sameServer(c.a, c.b); got != c.want {
			t.Errorf("sameServer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
