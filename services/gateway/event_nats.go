package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	eventSubject = "agentdock.events.v1"
	streamName   = "AGENTDOCK_EVENTS"
	consumerName = "agentdock_gateway_v1"
	maxNATSFrame = 1 << 20
)

type eventDelivery struct {
	Payload []byte
	ack     func(context.Context) error
	reject  func(context.Context) error
}

// eventBroker implements the small subset of NATS required by the local,
// single-server JetStream deployment. A failed request invalidates the socket.
type eventBroker struct {
	mu          sync.Mutex
	conn        net.Conn
	in          *bufio.Reader
	sid         uint64
	inboxPrefix string
}

type natsReply struct {
	body   []byte
	reply  string
	status string
}

func openEventBroker(ctx context.Context, endpoint string) (*eventBroker, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "nats" || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("expected a local nats://host:port endpoint")
	}
	port := u.Port()
	if port == "" {
		port = "4222"
	}
	dialer := net.Dialer{Timeout: 3 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return nil, err
	}
	b := &eventBroker{conn: conn, in: bufio.NewReaderSize(conn, 16<<10), inboxPrefix: "_INBOX.agentdock." + rand.Text()}
	if err := b.initialize(ctx, u.User); err != nil {
		b.Close()
		return nil, err
	}
	return b, nil
}

func (b *eventBroker) initialize(ctx context.Context, credentials *url.Userinfo) error {
	if err := b.deadline(ctx); err != nil {
		return err
	}
	line, err := b.readLine()
	if err != nil || !strings.HasPrefix(line, "INFO ") {
		return errors.New("invalid NATS handshake")
	}
	options := map[string]any{"verbose": false, "pedantic": true, "headers": true, "protocol": 1}
	if credentials != nil {
		password, _ := credentials.Password()
		options["user"], options["pass"] = credentials.Username(), password
	}
	command, err := json.Marshal(options)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(b.conn, "CONNECT %s\r\n", command); err != nil {
		return err
	}

	stream := map[string]any{
		"name": streamName, "subjects": []string{eventSubject}, "storage": "file",
		"retention": "limits", "max_age": int64(7 * 24 * time.Hour),
		"max_bytes": 512 << 20, "max_msg_size": maxNATSFrame - 1024,
	}
	if err := b.ensureResource(ctx, "$JS.API.STREAM.INFO."+streamName, "$JS.API.STREAM.CREATE."+streamName, stream); err != nil {
		return err
	}
	consumer := map[string]any{
		"stream_name": streamName,
		"config": map[string]any{
			"durable_name": consumerName, "ack_policy": "explicit", "filter_subject": eventSubject,
			"ack_wait": int64(30 * time.Second), "max_ack_pending": 128,
		},
	}
	return b.ensureResource(ctx, "$JS.API.CONSUMER.INFO."+streamName+"."+consumerName,
		"$JS.API.CONSUMER.DURABLE.CREATE."+streamName+"."+consumerName, consumer)
}

func (b *eventBroker) ensureResource(ctx context.Context, info, create string, config any) error {
	reply, err := b.request(ctx, info, nil, nil)
	if err != nil {
		return err
	}
	code, err := jetStreamError(reply)
	if err == nil {
		return nil
	}
	if code != 404 {
		return err
	}
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}
	reply, err = b.request(ctx, create, nil, data)
	if err != nil {
		return err
	}
	_, err = jetStreamError(reply)
	return err
}

func jetStreamError(reply natsReply) (int, error) {
	if reply.status != "" {
		return 0, fmt.Errorf("JetStream status %s", reply.status)
	}
	var result struct {
		Error *struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(reply.body, &result); err != nil {
		return 0, errors.New("invalid JetStream API response")
	}
	if result.Error != nil {
		return result.Error.Code, fmt.Errorf("JetStream API error %d", result.Error.Code)
	}
	return 0, nil
}

func (b *eventBroker) Close() {
	_ = b.conn.Close()
}

func (b *eventBroker) Publish(ctx context.Context, id string, payload []byte) error {
	if !validNATSToken(id) {
		return errors.New("invalid JetStream message ID")
	}
	headers := []byte("NATS/1.0\r\nNats-Msg-Id: " + id + "\r\n\r\n")
	reply, err := b.request(ctx, eventSubject, headers, payload)
	if err != nil {
		return err
	}
	if _, err := jetStreamError(reply); err != nil {
		return err
	}
	var ack struct {
		Stream string `json:"stream"`
		Seq    uint64 `json:"seq"`
	}
	if err := json.Unmarshal(reply.body, &ack); err != nil || ack.Stream != streamName || ack.Seq == 0 {
		return errors.New("invalid JetStream publish acknowledgment")
	}
	return nil
}

func (b *eventBroker) Pull(ctx context.Context) (*eventDelivery, error) {
	reply, err := b.request(ctx, "$JS.API.CONSUMER.MSG.NEXT."+streamName+"."+consumerName, nil,
		[]byte(`{"batch":1,"no_wait":true}`))
	if err != nil {
		return nil, err
	}
	if reply.status == "404" || reply.status == "408" {
		return nil, nil
	}
	if reply.status != "" || !strings.HasPrefix(reply.reply, "$JS.ACK.") || !validNATSToken(reply.reply) {
		return nil, errors.New("invalid JetStream delivery")
	}
	return &eventDelivery{
		Payload: reply.body,
		ack:     func(ctx context.Context) error { return b.settle(ctx, reply.reply, "+ACK") },
		reject:  func(ctx context.Context) error { return b.settle(ctx, reply.reply, "+TERM") },
	}, nil
}

func (b *eventBroker) settle(ctx context.Context, subject, command string) error {
	reply, err := b.request(ctx, subject, nil, []byte(command))
	if err != nil {
		return err
	}
	if reply.status != "" {
		return fmt.Errorf("JetStream settlement status %s", reply.status)
	}
	return nil
}

func (b *eventBroker) request(ctx context.Context, subject string, headers, body []byte) (response natsReply, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !validNATSToken(subject) || len(headers)+len(body) > maxNATSFrame {
		return natsReply{}, errors.New("invalid NATS request")
	}
	if err := b.deadline(ctx); err != nil {
		return natsReply{}, err
	}
	stopCancellation := context.AfterFunc(ctx, b.Close)
	defer stopCancellation()
	defer func() {
		if err != nil {
			b.Close()
		}
	}()
	b.sid++
	inbox := fmt.Sprintf("%s.%d", b.inboxPrefix, b.sid)
	out := bufio.NewWriter(b.conn)
	fmt.Fprintf(out, "SUB %s %d\r\nUNSUB %d 1\r\n", inbox, b.sid, b.sid)
	if len(headers) == 0 {
		fmt.Fprintf(out, "PUB %s %s %d\r\n", subject, inbox, len(body))
	} else {
		fmt.Fprintf(out, "HPUB %s %s %d %d\r\n", subject, inbox, len(headers), len(headers)+len(body))
		out.Write(headers)
	}
	out.Write(body)
	out.WriteString("\r\n")
	if err := out.Flush(); err != nil {
		return natsReply{}, err
	}
	for {
		line, err := b.readLine()
		if err != nil {
			return natsReply{}, err
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			return natsReply{}, errors.New("empty NATS control line")
		}
		switch fields[0] {
		case "PING":
			if _, err := io.WriteString(b.conn, "PONG\r\n"); err != nil {
				return natsReply{}, err
			}
		case "PONG", "INFO", "+OK":
		case "MSG", "HMSG":
			return b.readReply(fields, inbox, subject == "$JS.API.CONSUMER.MSG.NEXT."+streamName+"."+consumerName)
		default:
			return natsReply{}, errors.New("unexpected NATS control line")
		}
	}
}

func (b *eventBroker) deadline(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	until := time.Now().Add(3 * time.Second)
	if deadline, ok := ctx.Deadline(); ok && deadline.Before(until) {
		until = deadline
	}
	return b.conn.SetDeadline(until)
}

func (b *eventBroker) readLine() (string, error) {
	line, err := b.in.ReadSlice('\n')
	if err != nil {
		return "", err
	}
	if len(line) < 2 || line[len(line)-2] != '\r' {
		return "", errors.New("invalid NATS line terminator")
	}
	return string(line[:len(line)-2]), nil
}

func (b *eventBroker) readReply(fields []string, inbox string, pull bool) (natsReply, error) {
	hasHeaders := fields[0] == "HMSG"
	minimum := 4
	if hasHeaders {
		minimum++
	}
	if len(fields) < minimum || len(fields) > minimum+1 || (fields[1] != inbox && !(pull && fields[1] == eventSubject)) || fields[2] != strconv.FormatUint(b.sid, 10) {
		return natsReply{}, errors.New("invalid NATS message envelope")
	}
	total, err := strconv.Atoi(fields[len(fields)-1])
	if err != nil || total < 0 || total > maxNATSFrame {
		return natsReply{}, errors.New("invalid NATS frame size")
	}
	var reply natsReply
	if len(fields) == minimum+1 {
		reply.reply = fields[3]
	}
	offset := 0
	if hasHeaders {
		offset, err = strconv.Atoi(fields[len(fields)-2])
		if err != nil || offset < len("NATS/1.0\r\n\r\n") || offset > total {
			return natsReply{}, errors.New("invalid NATS headers size")
		}
	}
	raw := make([]byte, total+2)
	if _, err := io.ReadFull(b.in, raw); err != nil {
		return natsReply{}, err
	}
	if string(raw[total:]) != "\r\n" {
		return natsReply{}, errors.New("invalid NATS frame terminator")
	}
	if hasHeaders {
		line, _, _ := strings.Cut(string(raw[:offset]), "\r\n")
		status := strings.Fields(line)
		if len(status) == 0 || status[0] != "NATS/1.0" {
			return natsReply{}, errors.New("invalid NATS header version")
		}
		if len(status) > 1 {
			reply.status = status[1]
		}
	}
	reply.body = raw[offset:total]
	return reply, nil
}

func validNATSToken(value string) bool {
	if value == "" || len(value) > 255 {
		return false
	}
	for _, char := range value {
		if char <= 32 || char >= 127 || char == '*' || char == '>' {
			return false
		}
	}
	return true
}
