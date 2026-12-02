package pool

import (
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

func TestReuseRecentlyReturnedConnection(t *testing.T) {
	p, err := New(func() (*grpc.ClientConn, error) {
		cc, err := grpc.NewClient("passthrough:///unused", grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err == nil {
			t.Cleanup(func() { _ = cc.Close() })
		}
		return cc, err
	}, 1, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	first, err := p.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := p.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if second.ClientConn != first.ClientConn {
		t.Fatal("pool replaced a connection immediately after it was returned")
	}
}
