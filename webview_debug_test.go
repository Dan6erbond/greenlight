//go:build !production

package main

import "testing"

func TestDebugPort(t *testing.T) {
	for value, want := range map[string]int{"1": 1, "9222": 9222, "65535": 65535} {
		if got, ok := debugPort(value); !ok || got != want {
			t.Errorf("debugPort(%q) = %d, %v; want %d", value, got, ok, want)
		}
	}
	for _, value := range []string{"0", "65536", "-1", "abc", "9222 --foo", " 9222"} {
		if got, ok := debugPort(value); ok {
			t.Errorf("debugPort(%q) = %d; want it rejected", value, got)
		}
	}
}

func TestWebviewDebugArgs(t *testing.T) {
	t.Setenv(webviewDebugPortEnv, "")
	if args := webviewDebugArgs(); args != nil {
		t.Errorf("without the variable: %v", args)
	}
	t.Setenv(webviewDebugPortEnv, "9222 --disable-web-security")
	if args := webviewDebugArgs(); args != nil {
		t.Errorf("with an invalid port: %v", args)
	}
	t.Setenv(webviewDebugPortEnv, "9222")
	if args := webviewDebugArgs(); len(args) != 1 || args[0] != "--remote-debugging-port=9222" {
		t.Errorf("with port 9222: %v", args)
	}
}
