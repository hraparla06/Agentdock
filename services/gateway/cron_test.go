package main

import (
	"testing"
	"time"
)

func TestCronOccurrences(t *testing.T) {
	cases := []struct{ expression, zone, after, want string }{
		{"30 2 * * *", "America/New_York", "2026-03-08T06:59:00Z", "2026-03-09T06:30:00Z"},
		{"30 1 * * *", "America/New_York", "2026-11-01T05:30:00Z", "2026-11-01T06:30:00Z"},
		{"0 0 13 * 1", "UTC", "2026-04-12T23:59:00Z", "2026-04-13T00:00:00Z"},
		{"0 0 12 * 1", "UTC", "2026-04-12T00:00:00Z", "2026-04-13T00:00:00Z"},
		{"5-15/5,45 9 * * 7", "UTC", "2026-04-12T09:10:15Z", "2026-04-12T09:15:00Z"},
	}
	for _, tc := range cases {
		schedule, err := parseCron(tc.expression, tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		after, err := time.Parse(time.RFC3339, tc.after)
		if err != nil {
			t.Fatal(err)
		}
		got, err := schedule.next(after)
		if err != nil || got.Format(time.RFC3339) != tc.want {
			t.Errorf("%s after %s: got %s (%v), want %s", tc.expression, tc.after, got, err, tc.want)
		}
	}
}

func TestCronInvalid(t *testing.T) {
	for _, expression := range []string{"0 0 * *", "60 0 * * *", "*/0 * * * *", "1-0 * * * *", "*, * * * *", "0 0 * * 8"} {
		if _, err := parseCron(expression, "UTC"); err == nil {
			t.Errorf("accepted %q", expression)
		}
	}
	for _, zone := range []string{"", "Local", "invalid/zone"} {
		if _, err := parseCron("* * * * *", zone); err == nil {
			t.Errorf("accepted zone %q", zone)
		}
	}
}
