package config

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"time"
)

func DefaultFileContent() string {
	cfg := NewDefault()
	return fmt.Sprintf(`
[logger]
type = %[1]s
dest = %[2]s

# Optional persistent routing event log (JSON Lines).
# [routing_log]
# path = "/path/to/routing.jsonl"
# max_size_mb = 1

[network]
name = %[3]s
type = %[4]s
address = %[5]s # host:port format, e.g. "localhost:10009"
cert = %[6]s
macaroon = %[7]s
macaroon_timeout = %[8]d
max_msg_recv_size = %[9]d
conn_timeout = %[10]d
pool_capacity = %[11]d

# Optional loopd integration. Uncomment and adjust paths to enable the LOOP
# menu entry. When 'enabled' is false (or this section is missing), lntop
# runs without Loop integration and the LOOP menu entry is hidden.
#
# [loop]
# enabled = true
# address = "127.0.0.1:11010"
# cert = "/home/user/.loop/mainnet/tls.cert"
# macaroon = "/home/user/.loop/mainnet/loop.macaroon"
# macaroon_timeout = 60
# max_msg_recv_size = 209715200

[views]
# views.channels is the view displaying channel list.
[views.channels]
# It is possible to add, remove and order columns of the
# table with the array columns. The available values are:
columns = [
	"STATUS",      # status of the channel (on/off + disabled arrows)
	"ALIAS",       # alias of the channel node (truncated to 15 chars)
	"GAUGE",       # ascii bar with percent local/capacity
	"LOCAL",       # the local amount of the channel
	"REMOTE",      # the remote amount of the channel
	"CAP",         # the total capacity of the channel
	"SENT",        # the total amount sent
	"RECEIVED",    # the total amount received
	"HTLC",        # the number of pending HTLC
	"UNSETTLED",   # the amount unsettled in the channel
	"CFEE",        # the commit fee
	"LAST UPDATE", # last update of the channel
	"AGE",         # approximate channel age
	"PRIVATE",     # true if channel is private
	"ID",          # the id of the channel
	"CHANNEL_POINT", # the funding outpoint txid:vout on-chain
	# "SCID",      # short channel id (BxTxO formatted)
	# "NUPD",      # number of channel updates
	# "INBOUND_BASE", # your inbound base fee in msat (LND 0.18+, negative = discount)
	# "INBOUND_RATE", # your inbound fee rate in milli-msat (LND 0.18+, negative = discount)
]

[views.channels.options]
# Currently only one option for the AGE column. If enabled, uses multiple colors
# from green to orange to indicate the channel age using 256 color scheme in
# supported terminals

# AGE = { color = "color" }

[views.fwdinghist]
columns = [
	"ALIAS_IN",
	"ALIAS_OUT",
	"AMT_IN",
	"AMT_OUT",
	"FEE",
	"TIMESTAMP_NS",
	# "CHAN_ID_IN",
	# "CHAN_ID_OUT",
	# "INBOUND_BASE_IN",  # your inbound base fee on the incoming channel (LND 0.18+)
	# "INBOUND_RATE_IN",  # your inbound fee rate on the incoming channel (LND 0.18+)
]

[views.fwdinghist.options]
# The forwarding history options determine how many forwarding events the 
# forwarding history tab is displaying. The higher the number of fetched 
# forwarding events is the higher the alias lookup time, so only increase these
# values if you can tolerate the longer loading times.
START_TIME = { start_time = "-12h" }
MAX_NUM_EVENTS = { max_num_events = "333" }

[views.transactions]
# It is possible to add, remove and order columns of the
# table with the array columns. The available values are:
columns = [
	"DATE",      # date of the transaction
	"HEIGHT",    # block height of the transaction
	"CONFIR",    # number of confirmations
	"AMOUNT",    # amount moved by the transaction
	"FEE",       # fee of the transaction
	"ADDRESSES", # number of transaction output addresses
]

[views.routing]
columns = [
	"DIR",            # event type:  send, receive, forward
	"STATUS",         # one of: active, settled, failed, linkfail
	"IN_CHANNEL",     # channel id of the incomming channel
	"IN_ALIAS",       # incoming channel node alias
	# "INBOUND_BASE_IN",  # your inbound base fee on the incoming channel (LND 0.18+)
	# "INBOUND_RATE_IN",  # your inbound fee rate on the incoming channel (LND 0.18+)
	# "IN_SCID",      # incoming short channel id (BxTxO)
	# "IN_HTLC",      # htlc id on incoming channel
	# "IN_TIMELOCK",  # incoming timelock height
	"OUT_CHANNEL",    # channel id of the outgoing channel
	"OUT_ALIAS",      # outgoing channel node alias
	# "OUT_SCID",     # outgoing short channel id (BxTxO)
	# "OUT_HTLC",     # htlc id on outgoing channel
	# "OUT_TIMELOCK", # outgoing timelock height
	"AMOUNT",         # routed amount
	"FEE",            # routing fee
	"LAST UPDATE",    # last update
	"DETAIL",         # error description
]

[views.received]
columns = [
	"TYPE",    # invoice or keysend
	"TIME",    # settle time, falling back to creation time
	"AMOUNT",  # settled amount in satoshis
	"MEMO",    # invoice memo/description
	"R_HASH",  # payment hash
]

[views.payments]
columns = [
	"TYPE",      # invoice or keysend
	"TIME",      # payment creation time
	"STATUS",    # payment status
	"AMOUNT",    # amount paid in satoshis
	"AMOUNT_MSAT", # amount paid in millisatoshis
	"FEE",       # fee paid in satoshis
	"FEE_MSAT",  # fee paid in millisatoshis
	"ATTEMPTS",  # number of HTLC attempts
	"FAILURE",   # failure reason, if any
	"INDEX",     # payment index
	"HASH",      # payment hash
	"PREIMAGE",  # payment preimage
	"REQUEST",   # original payment request
]

# Optional Loop tab columns. These sections are only shown in the UI when
# [loop] is enabled above.
[views.loop]
columns = [
	"TYPE",       # OUT, IN, INSTANT-OUT, STATIC-IN
	"TIME",       # initiation time
	"STATE",      # swap state
	"AMOUNT",     # swap amount in sats
	"COST_SRV",   # server fee in sats
	"COST_CHAIN", # on-chain cost in sats
	"COST_OFFCH", # off-chain routing cost in sats
	"LABEL",      # user label
	"ID",         # swap hash, truncated
	"FAILURE",    # failure reason if any
]

[views.loop_deposits]
columns = [
	"STATE",       # deposit state
	"AMOUNT",      # deposit value in sats
	"OUTPOINT",    # txid:vout
	"CONF_HEIGHT", # confirmation block height
	"BLOCKS_LEFT", # blocks until deposit expires
	"SWAP_HASH",   # associated swap hash, if any
]
`,
		quoteConfigString(cfg.Logger.Type),
		quoteConfigString(cfg.Logger.Dest),
		quoteConfigString(cfg.Network.Name),
		quoteConfigString(cfg.Network.Type),
		quoteConfigString(cfg.Network.Address),
		quoteConfigString(cfg.Network.Cert),
		quoteConfigString(cfg.Network.Macaroon),
		cfg.Network.MacaroonTimeOut,
		cfg.Network.MaxMsgRecvSize,
		cfg.Network.ConnTimeout,
		cfg.Network.PoolCapacity,
	)
}

// JSON string escapes are also valid inside TOML basic strings.
func quoteConfigString(value string) string {
	quoted, _ := json.Marshal(value) // Marshaling a string cannot fail.
	// TOML additionally disallows a literal DEL character.
	return strings.ReplaceAll(string(quoted), "\x7f", "\\u007f")
}

func defaultNetwork() string {
	return cmp.Or(strings.ToLower(os.Getenv("LNCLI_NETWORK")), "mainnet")
}

func NewDefault() *Config {
	usr, _ := user.Current()
	lndAddress, present := os.LookupEnv("LND_ADDRESS")
	if !present {
		lndAddress = "127.0.0.1:10009"
	}
	certPath, present := os.LookupEnv("CERT_PATH")
	if !present {
		certPath = filepath.Join(usr.HomeDir, ".lnd/tls.cert")
	}
	macaroonPath, present := os.LookupEnv("MACAROON_PATH")
	if !present {
		macaroonPath = os.Getenv("LNCLI_MACAROONPATH")
		if macaroonPath == "" {
			macaroonPath = filepath.Join(usr.HomeDir, ".lnd", "data", "chain", "bitcoin", defaultNetwork(), "readonly.macaroon")
		}
	}
	return &Config{
		Logger: Logger{
			Type: "production",
			Dest: filepath.Join(usr.HomeDir, ".lntop/lntop.log"),
		},
		Network: Network{
			Name:            "lnd",
			Type:            "lnd",
			Address:         lndAddress,
			Cert:            certPath,
			Macaroon:        macaroonPath,
			MacaroonTimeOut: 60,
			MaxMsgRecvSize:  52428800,
			ConnTimeout:     int64(time.Minute),
			PoolCapacity:    4,
		},
	}
}
