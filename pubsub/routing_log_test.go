package pubsub

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hieblmi/lntop/config"
	"github.com/hieblmi/lntop/events"
	"github.com/hieblmi/lntop/network/models"
)

func TestPersistentRoutingStream(t *testing.T) {
	if log, err := OpenRoutingLog(config.RoutingLog{}); log != nil || err != nil {
		t.Fatal("default logging must be disabled")
	}
	path := filepath.Join(t.TempDir(), "events.jsonl")
	cfg := config.RoutingLog{Path: path, MaxSizeMB: 1}
	log, err := OpenRoutingLog(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := OpenRoutingLog(cfg); err == nil {
		second.Close()
		t.Fatal("second writer opened")
	}
	ps := PubSub{RoutingLog: log}
	event := &models.RoutingEvent{Status: models.RoutingStatusLinkFailed, Direction: models.RoutingForward,
		IncomingChannelId: 1 << 60, AmountKnown: true, AmountMsat: 2400, FailureDetail: "peer unavailable", LastUpdate: time.Now()}
	stream := make(chan *events.Event, 1)
	if !ps.publishRouting(t.Context(), stream, event) || (<-stream).Data != event {
		t.Fatal("event was not delivered")
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	log, err = OpenRoutingLog(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	if err := log.Write(&models.RoutingEvent{Status: models.RoutingStatusFailed}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected two records after restart: %s", data)
	}
	var record routingRecord
	if err := json.Unmarshal([]byte(lines[0]), &record); err != nil {
		t.Fatal(err)
	}
	if record.Status != "linkfail" || record.IncomingChannel != event.IncomingChannelId || record.Amount == nil || *record.Amount != 2400 || record.FailureDetail != "peer unavailable" {
		t.Fatalf("wrong record: %+v", record)
	}
	if strings.Contains(lines[1], "amount_msat") {
		t.Fatal("unknown amount serialized as zero")
	}
	event.FailureDetail = strings.Repeat("x", 600000)
	for range 2 {
		if err := log.Write(event); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadBytes('\n')
	if err != nil || len(line) < 600000 || !json.Valid(line) {
		t.Fatalf("rotated record: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(path), "events-*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("rotation backups %v: %v", files, err)
	}
}
