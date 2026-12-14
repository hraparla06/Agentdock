package main

import (
	"strings"
	"testing"
)

func TestTaskTransitions(t *testing.T) {
	matrix := map[string]string{
		"BLOCKED":              "QUEUED FAILED CANCELED",
		"QUEUED":               "LEASED CANCELED",
		"LEASED":               "RUNNING QUEUED CANCELED FAILED",
		"RUNNING":              "RETRY_WAIT WAITING_APPROVAL WAITING_TIMER NEEDS_RECONCILIATION SUCCEEDED FAILED CANCEL_REQUESTED",
		"RETRY_WAIT":           "QUEUED FAILED CANCELED",
		"WAITING_APPROVAL":     "QUEUED FAILED CANCELED",
		"WAITING_TIMER":        "QUEUED CANCELED",
		"NEEDS_RECONCILIATION": "SUCCEEDED QUEUED FAILED",
		"CANCEL_REQUESTED":     "CANCELED NEEDS_RECONCILIATION SUCCEEDED",
		"CANCELED":             "", "FAILED": "", "SUCCEEDED": "", "unknown": "",
	}
	for from, destinations := range matrix {
		for to := range matrix {
			want := strings.Contains(" "+destinations+" ", " "+to+" ")
			if got := validTaskTransition(from, to); got != want {
				t.Errorf("%s -> %s: got %t, want %t", from, to, got, want)
			}
		}
	}
}

func TestSQLTextEncodesInput(t *testing.T) {
	if got := sqlText("a'\\é"); got != "convert_from(decode('61275cc3a9','hex'),'UTF8')" {
		t.Fatalf("encoded SQL text: %s", got)
	}
}
