package binance

import (
	"context"
	"slices"
	"sync"
	"time"
)

// binanceLiveStreamPool holds the connections every follow shares, and how much each may carry and how long it may last.
type binanceLiveStreamPool struct {
	baseUrl               string
	streamsPerConnection  int
	idleConnectionGrace   time.Duration
	connectionRotationAge time.Duration

	mutex       sync.Mutex
	connections []*binanceLiveStreamConnection
}

// connectionWithRoom returns a living connection under its stream cap, dialling one when there is none. The mutex is released on return, so nobody holds it while subscribing, which waits for the venue.
func (b *binanceLiveStreamPool) connectionWithRoom(
	dialContext context.Context,
) (*binanceLiveStreamConnection, error) {
	b.mutex.Lock()
	defer b.mutex.Unlock()

	liveConnections := make([]*binanceLiveStreamConnection, 0, len(b.connections))
	for _, connection := range b.connections {
		if !connection.isEnded() {
			liveConnections = append(liveConnections, connection)
		}
	}
	b.connections = liveConnections

	for _, connection := range liveConnections {
		if connection.streamCount() < b.streamsPerConnection {
			return connection, nil
		}
	}

	connection, dialError := newBinanceLiveStreamConnection(
		dialContext, b.baseUrl, b.idleConnectionGrace, b.connectionRotationAge)
	if dialError != nil {
		return nil, dialError
	}
	b.connections = slices.Concat(liveConnections, []*binanceLiveStreamConnection{connection})

	return connection, nil
}
