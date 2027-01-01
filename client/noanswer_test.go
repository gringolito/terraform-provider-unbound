package client_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gringolito/terraform-provider-unbound/client"
)

const (
	mayBeMade = "may still have been made."
	nextPlan  = "The next plan shows the real state."
	importIt  = "If the entry was created, import it"
)

type dialer func(ctx context.Context, network, address string) (net.Conn, error)

// startInMemory runs a server that needs no network, so that synctest's clock can pass its timeouts.
func startInMemory(t *testing.T, handler http.HandlerFunc, dial dialer) *client.Client {
	t.Helper()

	server := httptest.NewTestServer(t, handler)

	// Client, and not StartTLS, which would listen on a real port.
	transport, ok := server.Client().Transport.(*http.Transport)
	require.True(t, ok)

	if dial == nil {
		// The client does its own TLS, over the connection under the server's.
		dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := transport.DialTLSContext(ctx, network, address)
			if err != nil {
				return nil, err
			}

			return conn.(*tls.Conn).NetConn(), nil //nolint:forcetypeassert // The test server's.
		}
	}

	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())

	c, err := client.New("https://example.com", "s3cret", client.WithRootCAs(roots), client.WithDialContext(dial))
	require.NoError(t, err)

	return c
}

var zone = client.StubZone{Name: "corp.example", Addresses: []string{"192.0.2.53"}}

// requests are one of each kind the client sends.
var requests = map[string]func(context.Context, *client.Client) error{
	"read": func(ctx context.Context, c *client.Client) error {
		_, err := c.FindStubZone(ctx, zone.Name)

		return err
	},
	"create": func(ctx context.Context, c *client.Client) error {
		_, err := c.CreateStubZone(ctx, zone)

		return err
	},
	"update": func(ctx context.Context, c *client.Client) error {
		_, err := c.UpdateStubZone(ctx, zone)

		return err
	},
	"delete": func(ctx context.Context, c *client.Client) error { return c.DeleteStubZone(ctx, zone.Name) },
}

func TestLostAnswer(t *testing.T) {
	t.Parallel()

	drop := func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }
	// The status says the zone was created, and the rest of the answer never arrives.
	cutShort := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"name":`)
	}

	tests := []struct {
		name    string
		request string
		handler http.HandlerFunc
		changes bool
		creates bool
	}{
		{name: "read", request: "read", handler: drop},
		{name: "create", request: "create", handler: drop, changes: true, creates: true},
		{name: "update", request: "update", handler: drop, changes: true},
		{name: "delete", request: "delete", handler: drop, changes: true},
		{name: "answer cut short", request: "create", handler: cutShort, changes: true, creates: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				err := requests[test.request](t.Context(), startInMemory(t, test.handler, nil))
				require.Error(t, err)
				assert.Equal(t, test.changes, contains(err, mayBeMade), err)
				assert.Equal(t, test.changes && !test.creates, contains(err, nextPlan), err)
				assert.Equal(t, test.creates, contains(err, importIt), err)
			})
		})
	}
}

// The service ends its own requests after 4.5 minutes.
func TestSlowAnswer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		request string
		gaveUp  time.Duration
		changes bool
	}{
		{name: "read", request: "read", gaveUp: time.Minute},
		{name: "create", request: "create", gaveUp: 5 * time.Minute, changes: true},
		{name: "update", request: "update", gaveUp: 5 * time.Minute, changes: true},
		{name: "delete", request: "delete", gaveUp: 5 * time.Minute, changes: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				c := startInMemory(t, func(_ http.ResponseWriter, r *http.Request) {
					_, _ = io.Copy(io.Discard, r.Body)
					<-r.Context().Done()
				}, nil)
				start := time.Now()

				err := requests[test.request](t.Context(), c)
				require.ErrorIs(t, err, context.DeadlineExceeded)
				assert.Equal(t, test.gaveUp, time.Since(start))
				assert.Equal(t, test.changes, contains(err, mayBeMade), err)
			})
		})
	}
}

func TestAnswerAfterTheServiceLimit(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		c := startInMemory(t, func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(4*time.Minute + 30*time.Second)
			w.WriteHeader(http.StatusNoContent)
		}, nil)

		require.NoError(t, c.DeleteStubZone(t.Context(), zone.Name))
	})
}

func TestUnreachableService(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		dial   dialer
		gaveUp time.Duration
	}{
		{
			name: "no connection",
			dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
				<-ctx.Done()

				return nil, ctx.Err()
			},
			gaveUp: 10 * time.Second,
		},
		{
			name: "no TLS handshake",
			dial: func(context.Context, string, string) (net.Conn, error) {
				local, remote := net.Pipe()
				// Reads what the client sends and never answers.
				go func() { _, _ = io.Copy(io.Discard, remote) }()

				return local, nil
			},
			gaveUp: 20 * time.Second,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				c := startInMemory(t, http.NotFound, test.dial)
				start := time.Now()

				_, err := c.CreateStubZone(t.Context(), zone)
				require.Error(t, err)
				assert.Equal(t, test.gaveUp, time.Since(start))
				assert.NotContains(t, err.Error(), mayBeMade)
			})
		})
	}
}

func contains(err error, text string) bool { return strings.Contains(err.Error(), text) }
