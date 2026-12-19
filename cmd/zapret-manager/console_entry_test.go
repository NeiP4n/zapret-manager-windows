package main

import "testing"

func TestConsoleCompanionCommand(t *testing.T) {
	tests := []struct {
		entry, arg, want string
		ok               bool
	}{
		{"", "", "", true}, {"", "--menu", "menu", true}, {"", "--update", "update", true},
		{"help", "", "help", true}, {"help", "--status", "status", true}, {"help", "/version", "version", true},
		{"help", "help", "help", true}, {"menu", "open", "", false}, {"menu", "install", "", false},
		{"menu", "update", "", false}, {"menu", "service", "", false}, {"menu", "restart-helper", "", false},
	}
	for _, tt := range tests {
		got, ok := invocationCommand(tt.arg, tt.entry)
		if got != tt.want || ok != tt.ok {
			t.Errorf("invocationCommand(%q,%q)=(%q,%v), want (%q,%v)", tt.arg, tt.entry, got, ok, tt.want, tt.ok)
		}
	}
}
