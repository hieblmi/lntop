package lnd

import (
	"encoding/hex"
	"testing"
	"testing/synctest"
	"time"

	"gopkg.in/macaroon.v2"
)

func TestPooledRPCMacaroonExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		base, err := macaroon.New([]byte("test key"), []byte("id"), "test", macaroon.LatestVersion)
		if err != nil {
			t.Fatal(err)
		}
		if err := base.AddFirstPartyCaveat([]byte("ipaddr 127.0.0.1")); err != nil {
			t.Fatal(err)
		}
		cred := rpcMacaroon{base: base, timeout: 60}
		for range 2 {
			md, err := cred.GetRequestMetadata(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			data, err := hex.DecodeString(md["macaroon"])
			if err != nil {
				t.Fatal(err)
			}
			var sent macaroon.Macaroon
			if err := sent.UnmarshalBinary(data); err != nil {
				t.Fatal(err)
			}
			expiry := "time-before " + time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)
			caveats := sent.Caveats()
			if len(caveats) != 2 || string(caveats[0].Id) != "ipaddr 127.0.0.1" || string(caveats[1].Id) != expiry {
				t.Fatalf("unexpected request caveats: %v", caveats)
			}
			time.Sleep(2 * time.Minute)
		}
	})
}
