package main

import (
	"context"
	"strings"
	"testing"
)

func TestLoadConfigDefaults(t *testing.T) {
	const databaseURL = "postgresql://user:secret@localhost:5432/agentdock?sslmode=disable"
	cfg, err := loadConfig(func(name string) string {
		if name == "AGENTDOCK_DATABASE_URL" {
			return databaseURL
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.listenAddr != "127.0.0.1:8080" || len(cfg.db.env) == 0 {
		t.Fatal("expected a loopback listener and the configured database URL")
	}
}

func TestLoadConfigRejectsInvalidSettings(t *testing.T) {
	const validURL = "postgresql://user:secret@localhost/agentdock"
	cases := []struct {
		name     string
		addr     string
		database string
		allow    string
		variable string
	}{
		{"missing database", "", "", "", "AGENTDOCK_DATABASE_URL"},
		{"invalid scheme", "", "http://secret@localhost/agentdock", "", "AGENTDOCK_DATABASE_URL"},
		{"missing host", "", "postgresql:///agentdock", "", "AGENTDOCK_DATABASE_URL"},
		{"missing database name", "", "postgresql://localhost/", "", "AGENTDOCK_DATABASE_URL"},
		{"invalid database port", "", "postgresql://user:secret@localhost:70000/agentdock", "", "AGENTDOCK_DATABASE_URL"},
		{"invalid uri escape", "", "postgresql://user:secret%@localhost/agentdock", "", "AGENTDOCK_DATABASE_URL"},
		{"implicit wildcard", ":8080", validURL, "", "AGENTDOCK_LISTEN_ADDR"},
		{"unapproved IPv4 wildcard", "0.0.0.0:8080", validURL, "", "AGENTDOCK_LISTEN_ADDR"},
		{"unapproved IPv6 wildcard", "[::]:8080", validURL, "", "AGENTDOCK_LISTEN_ADDR"},
		{"DNS bind", "localhost:8080", validURL, "", "AGENTDOCK_LISTEN_ADDR"},
		{"invalid port", "127.0.0.1:70000", validURL, "", "AGENTDOCK_LISTEN_ADDR"},
		{"invalid opt-in", "", validURL, "yes", "AGENTDOCK_ALLOW_NON_LOOPBACK"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			values := map[string]string{
				"AGENTDOCK_LISTEN_ADDR":        tc.addr,
				"AGENTDOCK_DATABASE_URL":       tc.database,
				"AGENTDOCK_ALLOW_NON_LOOPBACK": tc.allow,
			}
			_, err := loadConfig(func(name string) string { return values[name] })
			if err == nil || !strings.Contains(err.Error(), tc.variable) || strings.Contains(err.Error(), "secret") {
				t.Fatalf("expected an error mentioning %s with credentials omitted, got %v", tc.variable, err)
			}
		})
	}
}

func TestLoadConfigExplicitNonLoopbackOptIn(t *testing.T) {
	values := map[string]string{
		"AGENTDOCK_LISTEN_ADDR":        "0.0.0.0:8080",
		"AGENTDOCK_DATABASE_URL":       "postgres://agentdock@localhost/agentdock",
		"AGENTDOCK_ALLOW_NON_LOOPBACK": "true",
	}
	cfg, err := loadConfig(func(name string) string { return values[name] })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.listenAddr != values["AGENTDOCK_LISTEN_ADDR"] {
		t.Fatalf("listener is %s", cfg.listenAddr)
	}
}

func TestRunRejectsInvalidStartup(t *testing.T) {
	getenv := func(string) string { return "" }
	if err := run(context.Background(), nil, getenv); err == nil || !strings.Contains(err.Error(), "AGENTDOCK_DATABASE_URL") {
		t.Fatalf("expected missing database config error, got %v", err)
	}
	if err := run(context.Background(), []string{"unsupported"}, getenv); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("expected command usage error, got %v", err)
	}
}
