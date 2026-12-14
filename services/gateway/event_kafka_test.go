package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type kafkaTestRoundTrip func(*http.Request) (*http.Response, error)

func (f kafkaTestRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestKafkaProxyFetchesFromExplicitOffset(t *testing.T) {
	for _, tc := range []struct {
		offset, body string
		valid        bool
	}{
		{"5", `[{"topic":"agentdock-events-v1","partition":0,"offset":5,"value":"e30="}]`, true},
		{"5", `[{"topic":"agentdock-events-v1","partition":0,"offset":4,"value":"e30="}]`, false},
	} {
		k := &kafkaTransport{endpoint: "http://broker", next: 5, client: &http.Client{Transport: kafkaTestRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Method != http.MethodGet || r.URL.Path != "/topics/agentdock-events-v1/partitions/0/records" ||
				r.URL.Query().Get("offset") != tc.offset || r.Header.Get("Accept") != kafkaBinary {
				t.Fatalf("unexpected request %s %s", r.Method, r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})}}
		item, err := k.Pull(context.Background())
		if tc.valid {
			if err != nil || item == nil || !bytes.Equal(item.Payload, []byte("{}")) {
				t.Fatalf("pull: %+v %v", item, err)
			}
		} else if err == nil {
			t.Fatal("accepted offset older than durable cursor")
		}
		if k.next != 5 {
			t.Fatal("unacknowledged fetch moved the cursor")
		}
	}
}
