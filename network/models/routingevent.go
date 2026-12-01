package models

import (
	"time"
)

const (
	RoutingSend = iota + 1
	RoutingReceive
	RoutingForward
)

const (
	RoutingStatusActive = iota + 1
	RoutingStatusFailed
	RoutingStatusSettled
	RoutingStatusLinkFailed
)

type RoutingEvent struct {
	IncomingChannelId uint64
	OutgoingChannelId uint64
	IncomingHtlcId    uint64
	OutgoingHtlcId    uint64
	LastUpdate        time.Time
	Direction         int
	Status            int
	IncomingTimelock  uint32
	OutgoingTimelock  uint32
	AmountMsat        uint64
	AmountKnown       bool
	FeeMsat           uint64
	FailureCode       int32
	FailureDetail     string
}

func (u *RoutingEvent) Equals(other *RoutingEvent) bool {
	if u.Direction == RoutingReceive && other.Direction == RoutingReceive {
		return u.IncomingChannelId == other.IncomingChannelId && u.IncomingHtlcId == other.IncomingHtlcId
	}
	return u.Direction == other.Direction && u.IncomingChannelId == other.IncomingChannelId &&
		u.IncomingHtlcId == other.IncomingHtlcId &&
		u.OutgoingChannelId == other.OutgoingChannelId &&
		u.OutgoingHtlcId == other.OutgoingHtlcId
}

func (u *RoutingEvent) Update(newer *RoutingEvent) {
	if newer.AmountKnown {
		u.AmountMsat = newer.AmountMsat
		u.FeeMsat = newer.FeeMsat
		u.AmountKnown = true
	}
	if newer.LastUpdate.Before(u.LastUpdate) {
		return
	}
	u.LastUpdate = newer.LastUpdate
	u.Status = newer.Status
	u.FailureCode = newer.FailureCode
	u.FailureDetail = newer.FailureDetail
}
