package main

import (
	"bufio"
	"strconv"
	"strings"
	"testing"
)

func TestNATSReplyParsing(t *testing.T) {
	for _, tt := range []struct {
		name, headers, payload, status string
	}{
		{"plain", "", `{"stream":"AGENTDOCK_EVENTS","seq":1}`, ""},
		{"delivery", "NATS/1.0\r\nNats-Msg-Id: 123\r\n\r\n", "event", ""},
		{"empty", "NATS/1.0 404 No Messages\r\n\r\n", "", "404"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := tt.headers + tt.payload
			fields := []string{"MSG", "_INBOX.test", "1"}
			if tt.headers != "" {
				fields[0] = "HMSG"
				fields = append(fields, strconv.Itoa(len(tt.headers)))
			}
			fields = append(fields, strconv.Itoa(len(body)))
			broker := eventBroker{in: bufio.NewReader(strings.NewReader(body + "\r\n")), sid: 1}
			reply, err := broker.readReply(fields, "_INBOX.test", false)
			if err != nil || string(reply.body) != tt.payload || reply.status != tt.status {
				t.Fatalf("reply = %+v, error = %v", reply, err)
			}
		})
	}
}

func TestNATSRejectsOversizedFrame(t *testing.T) {
	broker := eventBroker{in: bufio.NewReader(strings.NewReader("")), sid: 1}
	_, err := broker.readReply([]string{"MSG", "_INBOX.test", "1", strconv.Itoa(maxNATSFrame + 1)}, "_INBOX.test", false)
	if err == nil {
		t.Fatal("oversized frame accepted")
	}
}

func TestJetStreamPullUsesOriginalSubject(t *testing.T) {
	headers := "NATS/1.0\r\nNats-Msg-Id: 123\r\n\r\n"
	body := "event"
	ack := "$JS.ACK.AGENTDOCK_EVENTS.agentdock_gateway_v1.1.1.1.1.0"
	fields := []string{"HMSG", eventSubject, "1", ack, strconv.Itoa(len(headers)), strconv.Itoa(len(headers) + len(body))}
	newBroker := func() *eventBroker {
		return &eventBroker{in: bufio.NewReader(strings.NewReader(headers + body + "\r\n")), sid: 1}
	}
	reply, err := newBroker().readReply(fields, "_INBOX.test", true)
	if err != nil || reply.reply != ack || string(reply.body) != body {
		t.Fatalf("reply = %+v, error = %v", reply, err)
	}
	if _, err := newBroker().readReply(fields, "_INBOX.test", false); err == nil {
		t.Fatal("ordinary request accepted an unrelated subject")
	}
	fields[2] = "2"
	if _, err := newBroker().readReply(fields, "_INBOX.test", true); err == nil {
		t.Fatal("pull accepted the wrong subscription")
	}
}
