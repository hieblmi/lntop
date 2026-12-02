package lnd

import (
	"context"
	"crypto/tls"
	"os"
	"strings"

	"github.com/pkg/errors"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	macaroon "gopkg.in/macaroon.v2"

	"github.com/lightningnetwork/lnd/macaroons"

	"github.com/hieblmi/lntop/config"
)

// A pooled connection can outlive the timeout on an individual RPC's macaroon.
type rpcMacaroon struct {
	base    *macaroon.Macaroon
	timeout int64
}

func (rpcMacaroon) RequireTransportSecurity() bool { return true }

func (m rpcMacaroon) GetRequestMetadata(ctx context.Context, uri ...string) (map[string]string, error) {
	mac, err := macaroons.AddConstraints(m.base, macaroons.TimeoutConstraint(m.timeout))
	if err != nil {
		return nil, err
	}
	cred := macaroons.MacaroonCredential{Macaroon: mac}
	return cred.GetRequestMetadata(ctx, uri...)
}

func newClientConn(c *config.Network) (*grpc.ClientConn, error) {
	macaroonBytes, err := os.ReadFile(c.Macaroon)
	if err != nil {
		return nil, err
	}

	mac := &macaroon.Macaroon{}
	err = mac.UnmarshalBinary(macaroonBytes)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	constrainedMac, err := macaroons.AddConstraints(mac, macaroons.IPLockConstraint(c.MacaroonIP))
	if err != nil {
		return nil, errors.WithStack(err)
	}

	var cred credentials.TransportCredentials
	if c.Cert != "" {
		cred, err = credentials.NewClientTLSFromFile(c.Cert, "")
		if err != nil {
			return nil, err
		}
	} else {
		cred = credentials.NewTLS(&tls.Config{})
	}

	opts := []grpc.DialOption{
		grpc.WithTransportCredentials(cred),
		grpc.WithPerRPCCredentials(rpcMacaroon{base: constrainedMac, timeout: c.MacaroonTimeOut}),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(c.MaxMsgRecvSize)),
	}

	// Strip legacy "//" prefix that was used with the old grpc.Dial API.
	address := strings.TrimPrefix(c.Address, "//")

	conn, err := grpc.NewClient(address, opts...)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	return conn, nil
}
