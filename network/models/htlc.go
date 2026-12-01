package models

type HTLC struct {
	ForwardingChannel uint64
	Incoming          bool
	Amount            int64
	Hashlock          []byte
	ExpirationHeight  uint32
}
