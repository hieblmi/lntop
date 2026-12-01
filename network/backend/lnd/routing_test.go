package lnd

import (
	"testing"

	"github.com/hieblmi/lntop/network/models"
	"github.com/lightningnetwork/lnd/lnrpc"
	"github.com/lightningnetwork/lnd/lnrpc/routerrpc"
)

func TestReceiveAmountFromInvoiceShards(t *testing.T) {
	receive := protoToRoutingEvent(&routerrpc.HtlcEvent{
		EventType: routerrpc.HtlcEvent_RECEIVE, IncomingChannelId: 12, IncomingHtlcId: 3,
		Event: &routerrpc.HtlcEvent_SettleEvent{SettleEvent: &routerrpc.SettleEvent{}},
	})
	if receive == nil || receive.AmountKnown {
		t.Fatalf("unexpected receipt: %+v", receive)
	}
	shards := settledReceives(&lnrpc.Invoice{Htlcs: []*lnrpc.InvoiceHTLC{
		{ChanId: 12, HtlcIndex: 3, AmtMsat: 12345, State: lnrpc.InvoiceHTLCState_SETTLED},
		{ChanId: 14, HtlcIndex: 1, AmtMsat: 54321, State: lnrpc.InvoiceHTLCState_SETTLED},
		{ChanId: 12, HtlcIndex: 4, State: lnrpc.InvoiceHTLCState_CANCELED},
	}})
	if len(shards) != 2 || !receive.Equals(shards[0]) || receive.Equals(shards[1]) {
		t.Fatalf("wrong shard match: %+v", shards)
	}
	for _, pair := range [][2]*models.RoutingEvent{{receive, shards[0]}, {shards[0], receive}} {
		row := *pair[0]
		row.Update(pair[1])
		if !row.AmountKnown || row.AmountMsat != 12345 {
			t.Fatalf("lost shard amount: %+v", row)
		}
	}
}

func TestIgnoreRouterControlEvents(t *testing.T) {
	for _, event := range []*routerrpc.HtlcEvent{
		{Event: &routerrpc.HtlcEvent_SubscribedEvent{SubscribedEvent: &routerrpc.SubscribedEvent{}}},
		{IncomingChannelId: 42, Event: &routerrpc.HtlcEvent_FinalHtlcEvent{FinalHtlcEvent: &routerrpc.FinalHtlcEvent{}}},
	} {
		if got := protoToRoutingEvent(event); got != nil {
			t.Fatalf("unexpected routing row: %+v", got)
		}
	}
}
