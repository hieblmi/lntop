package pubsub

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"gopkg.in/natefinch/lumberjack.v2"

	"github.com/hieblmi/lntop/config"
	"github.com/hieblmi/lntop/network/models"
)

type RoutingLog struct {
	file *lumberjack.Logger
	lock *flock.Flock
}

func OpenRoutingLog(cfg config.RoutingLog) (*RoutingLog, error) {
	if cfg.Path == "" {
		return nil, nil
	}
	if cfg.MaxSizeMB < 0 {
		return nil, errors.New("routing_log.max_size_mb must be positive")
	}
	if cfg.MaxSizeMB == 0 {
		cfg.MaxSizeMB = 1
	}
	if err := os.MkdirAll(filepath.Dir(cfg.Path), 0700); err != nil {
		return nil, err
	}
	lock := flock.New(cfg.Path + ".lock")
	locked, err := lock.TryLock()
	if err != nil {
		return nil, err
	}
	if !locked {
		return nil, fmt.Errorf("routing log %q already in use", cfg.Path)
	}
	// Rotation inherits the permissions of this initial file.
	f, err := os.OpenFile(cfg.Path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err == nil {
		err = f.Close()
	}
	if err != nil {
		return nil, errors.Join(err, lock.Unlock())
	}
	return &RoutingLog{file: &lumberjack.Logger{Filename: cfg.Path, MaxSize: cfg.MaxSizeMB, MaxBackups: 1}, lock: lock}, nil
}

func (l *RoutingLog) Close() error {
	return errors.Join(l.file.Close(), l.lock.Unlock())
}

type routingRecord struct {
	Time            time.Time `json:"time"`
	Direction       string    `json:"direction"`
	Status          string    `json:"status"`
	IncomingChannel uint64    `json:"incoming_channel,string"`
	OutgoingChannel uint64    `json:"outgoing_channel,string"`
	IncomingHTLC    uint64    `json:"incoming_htlc,string"`
	OutgoingHTLC    uint64    `json:"outgoing_htlc,string"`
	Amount          *uint64   `json:"amount_msat,omitempty"`
	Fee             *uint64   `json:"fee_msat,omitempty"`
	FailureCode     int32     `json:"failure_code,omitempty"`
	FailureDetail   string    `json:"failure_detail,omitempty"`
}

var directions = map[int]string{models.RoutingSend: "send", models.RoutingReceive: "receive", models.RoutingForward: "forward"}
var statuses = map[int]string{models.RoutingStatusActive: "active", models.RoutingStatusSettled: "settled", models.RoutingStatusFailed: "failed", models.RoutingStatusLinkFailed: "linkfail"}

func (l *RoutingLog) Write(event *models.RoutingEvent) error {
	record := routingRecord{Time: event.LastUpdate.UTC(), Direction: directions[event.Direction], Status: statuses[event.Status],
		IncomingChannel: event.IncomingChannelId, OutgoingChannel: event.OutgoingChannelId,
		IncomingHTLC: event.IncomingHtlcId, OutgoingHTLC: event.OutgoingHtlcId,
		FailureCode: event.FailureCode, FailureDetail: event.FailureDetail}
	if event.AmountKnown {
		record.Amount = &event.AmountMsat
		if event.Direction == models.RoutingForward {
			record.Fee = &event.FeeMsat
		}
	}
	return json.NewEncoder(l.file).Encode(record)
}
