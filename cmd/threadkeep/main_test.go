package main

import "testing"

func TestListenerPort(t *testing.T) {
	cases := map[string]string{
		"8080":           "8080",
		":8080":          "8080",
		"127.0.0.1:8081": "8081",
		"localhost:8082": "8082",
		"[::1]:8083":     "8083",
		"0.0.0.0:9090":   "9090",
	}
	for input, want := range cases {
		got, err := listenerPort(input)
		if err != nil {
			t.Fatalf("listenerPort(%q): %v", input, err)
		}
		if got != want {
			t.Fatalf("listenerPort(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestListenerPortRejectsInvalidAddr(t *testing.T) {
	for _, input := range []string{"", "localhost", ":not-a-port", "127.0.0.1:not-a-port"} {
		if got, err := listenerPort(input); err == nil {
			t.Fatalf("listenerPort(%q) = %q, want error", input, got)
		}
	}
}
