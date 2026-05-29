package p2pnet

import (
	"os"
	"strconv"
	"time"

	"github.com/libp2p/go-libp2p/core/network"
	rcmgr "github.com/libp2p/go-libp2p/p2p/host/resource-manager"
	relayv2 "github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/relay"
)

const (
	meteredRelayDuration      = 45 * time.Second
	meteredRelayDataBytes     = 64 * 1024
	meteredMaxStreams         = 256
	meteredMaxStreamsInbound  = 128
	meteredMaxStreamsOutbound = 128
	meteredMaxConns           = 96
	meteredMaxConnsInbound    = 48
	meteredMaxConnsOutbound   = 48
)

// IsMeteredConnection indicates whether this node is on a metered connection.
func IsMeteredConnection() bool {
	isMetered, err := strconv.ParseBool(os.Getenv("OMNYXNET_METERED_CONNECTION"))
	return err == nil && isMetered
}

// GetRelayConfig returns relay options tuned for current connection constraints.
func GetRelayConfig(isMetered bool) []relayv2.Option {
	resources := relayResourcesForConnection(isMetered)
	return []relayv2.Option{
		relayv2.WithResources(resources),
	}
}

func relayResourcesForConnection(isMetered bool) relayv2.Resources {
	resources := relayv2.DefaultResources()
	if !isMetered {
		return resources
	}

	resources.Limit = &relayv2.RelayLimit{
		Duration: meteredRelayDuration,
		Data:     meteredRelayDataBytes,
	}
	resources.MaxCircuits = 4
	resources.MaxReservations = 32

	return resources
}

func newResourceManager(isMetered bool) (network.ResourceManager, error) {
	limits := rcmgr.DefaultLimits
	if isMetered {
		limits.StreamBaseLimit.Streams = meteredMaxStreams
		limits.StreamBaseLimit.StreamsInbound = meteredMaxStreamsInbound
		limits.StreamBaseLimit.StreamsOutbound = meteredMaxStreamsOutbound
		limits.ConnBaseLimit.Conns = meteredMaxConns
		limits.ConnBaseLimit.ConnsInbound = meteredMaxConnsInbound
		limits.ConnBaseLimit.ConnsOutbound = meteredMaxConnsOutbound
	}

	return rcmgr.NewResourceManager(rcmgr.NewFixedLimiter(limits.AutoScale()))
}
