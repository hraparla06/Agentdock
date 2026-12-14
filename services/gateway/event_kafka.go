package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const kafkaTopic = "agentdock-events-v1"
const kafkaJSON = "application/vnd.kafka.v2+json"
const kafkaBinary = "application/vnd.kafka.binary.v2+json"

type kafkaTransport struct {
	endpoint string
	consumer string
	db       database
	next     int64
	client   *http.Client
	records  []kafkaRecord
}

type kafkaRecord struct {
	Topic     string `json:"topic"`
	Partition int    `json:"partition"`
	Offset    int64  `json:"offset"`
	Value     []byte `json:"value"`
}

func newKafkaTransport(endpoint string) (*kafkaTransport, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" || u.Hostname() == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid Kafka proxy endpoint")
	}
	return &kafkaTransport{endpoint: strings.TrimRight(endpoint, "/"), client: &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func openKafkaTransport(ctx context.Context, db database, endpoint, group string) (*kafkaTransport, error) {
	if !requestKey.MatchString(group) {
		return nil, errors.New("invalid Kafka consumer group")
	}
	k, err := newKafkaTransport(endpoint)
	if err != nil {
		return nil, err
	}
	k.db, k.consumer = db, group
	out, err := db.query(ctx, "SELECT COALESCE((SELECT next_offset FROM agentdock.kafka_transport_cursors WHERE consumer="+sqlText(group)+"),0);")
	if err != nil {
		return nil, err
	}
	k.next, err = strconv.ParseInt(string(out), 10, 64)
	if err != nil {
		return nil, err
	}
	return k, nil
}

func (k *kafkaTransport) Close() {
	k.client.CloseIdleConnections()
}

func (k *kafkaTransport) Publish(ctx context.Context, id string, payload []byte) error {
	if !runID.MatchString(id) || len(payload) > maxEventBytes {
		return errors.New("invalid Kafka event")
	}
	var ack struct {
		Offsets []struct {
			Offset int64 `json:"offset"`
			Error  int   `json:"error_code"`
		} `json:"offsets"`
	}
	input := map[string][]map[string]any{"records": {{"partition": 0, "key": []byte(id), "value": payload}}}
	if err := k.call(ctx, http.MethodPost, "/topics/"+kafkaTopic, kafkaBinary, kafkaJSON, input, &ack); err != nil {
		return err
	}
	if len(ack.Offsets) != 1 || ack.Offsets[0].Error != 0 || ack.Offsets[0].Offset < 0 {
		return errors.New("Kafka publish not acknowledged")
	}
	return nil
}

func (k *kafkaTransport) Pull(ctx context.Context) (*eventDelivery, error) {
	if len(k.records) == 0 {
		if err := k.call(ctx, http.MethodGet, fmt.Sprintf("/topics/%s/partitions/0/records?offset=%d&timeout=300&max_bytes=262144", kafkaTopic, k.next), "", kafkaBinary, nil, &k.records); err != nil {
			return nil, err
		}
	}
	if len(k.records) == 0 {
		return nil, nil
	}
	current := k.records[0]
	if current.Topic != kafkaTopic || current.Partition != 0 || current.Offset < k.next || current.Offset == int64(^uint64(0)>>1) {
		return nil, errors.New("invalid Kafka record position")
	}
	settled := false
	settle := func(ctx context.Context) error {
		if settled {
			return nil
		}
		next := current.Offset + 1
		if err := k.saveOffset(ctx, next); err != nil {
			return err
		}
		k.next = next
		settled = true
		k.records = k.records[1:]
		return nil
	}
	return &eventDelivery{Payload: current.Value, ack: settle, reject: settle}, nil
}

func (k *kafkaTransport) saveOffset(ctx context.Context, next int64) error {
	_, err := k.db.query(ctx, fmt.Sprintf(`
INSERT INTO agentdock.kafka_transport_cursors AS c (consumer,next_offset) VALUES (%s,%d)
ON CONFLICT (consumer) DO UPDATE SET next_offset=GREATEST(c.next_offset,excluded.next_offset);
`, sqlText(k.consumer), next))
	return err
}

func (k *kafkaTransport) call(ctx context.Context, method, path, contentType, accept string, input, output any) error {
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	r, err := http.NewRequestWithContext(ctx, method, k.endpoint+path, body)
	if err != nil {
		return err
	}
	r.Header.Set("Accept", accept)
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	res, err := k.client.Do(r)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("Kafka proxy %s returned HTTP %d", method, res.StatusCode)
	}
	if output == nil {
		return nil
	}
	const maxResponse = 2 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil {
		return err
	}
	if len(data) > maxResponse {
		return errors.New("Kafka proxy response is too large")
	}
	return json.Unmarshal(data, output)
}
