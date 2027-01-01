package client

import (
	"context"
	"net"
)

// WithDialContext opens connections with dial in place of the network's dialer.
func WithDialContext(dial func(ctx context.Context, network, address string) (net.Conn, error)) Option {
	return func(c *Client) { c.dial = dial }
}
