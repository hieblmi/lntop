package models

import (
	"testing"
	"time"

	netmodels "github.com/hieblmi/lntop/network/models"
)

func TestRoutingLogUpsertMaintainsSort(t *testing.T) {
	log := &RoutingLog{
		Log: []*netmodels.RoutingEvent{
			{IncomingChannelId: 1, IncomingHtlcId: 1, LastUpdate: time.Unix(10, 0)},
			{IncomingChannelId: 2, IncomingHtlcId: 1, LastUpdate: time.Unix(20, 0)},
		},
	}

	log.Sort(func(a, b *netmodels.RoutingEvent) bool {
		at, bt := a.LastUpdate, b.LastUpdate
		return DateSort(&at, &bt, Desc)
	})

	log.Upsert(&netmodels.RoutingEvent{
		IncomingChannelId: 3,
		IncomingHtlcId:    1,
		LastUpdate:        time.Unix(30, 0),
	})

	if got := log.Log[0].IncomingChannelId; got != 3 {
		t.Fatalf("first routing event channel = %d, want 3", got)
	}
}

func TestRoutingLogEvictsOldestWhenSorted(t *testing.T) {
	log := &RoutingLog{}
	event := func(i int) *netmodels.RoutingEvent {
		return &netmodels.RoutingEvent{IncomingHtlcId: uint64(i), LastUpdate: time.Unix(int64(i), 0)}
	}
	for i := range MaxRoutingEvents {
		log.Upsert(event(i + 1))
	}
	log.Sort(func(a, b *netmodels.RoutingEvent) bool { return a.LastUpdate.After(b.LastUpdate) })
	log.Upsert(event(MaxRoutingEvents + 1))
	log.Upsert(event(0)) // A delayed event outside the retention window.
	if log.Len() != MaxRoutingEvents {
		t.Fatalf("retained %d events", log.Len())
	}
	for i, entry := range log.Log {
		if want := uint64(MaxRoutingEvents + 1 - i); entry.IncomingHtlcId != want {
			t.Fatalf("row %d: got %d, want %d", i, entry.IncomingHtlcId, want)
		}
	}
}
