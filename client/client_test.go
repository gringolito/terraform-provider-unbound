package client_test

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gringolito/terraform-provider-unbound/client"
	"github.com/gringolito/terraform-provider-unbound/testserver"
)

func newClient(t *testing.T, address, ca, token string) *client.Client {
	t.Helper()

	roots := x509.NewCertPool()
	require.True(t, roots.AppendCertsFromPEM([]byte(ca)))

	c, err := client.New(address, token, client.WithRootCAs(roots))
	require.NoError(t, err)

	return c
}

func TestStubZoneLifecycle(t *testing.T) {
	t.Parallel()

	server := testserver.Start(t)
	c := newClient(t, server.URL, server.CA, server.Token)

	created, err := c.CreateStubZone(t.Context(), client.StubZone{
		Name:      "Corp.Example.",
		Addresses: []string{"192.0.2.53", "2001:DB8:0::53"},
	})
	require.NoError(t, err)

	canonical := client.StubZone{Name: "corp.example", Addresses: []string{"192.0.2.53", "2001:db8::53"}}
	assert.Equal(t, canonical, created)

	found, err := c.FindStubZone(t.Context(), "CORP.example")
	require.NoError(t, err)
	assert.Equal(t, canonical, found)

	updated, err := c.UpdateStubZone(t.Context(), client.StubZone{
		Name:      "corp.example",
		Addresses: []string{"192.0.2.54"},
	})
	require.NoError(t, err)
	assert.Equal(t, client.StubZone{Name: "corp.example", Addresses: []string{"192.0.2.54"}}, updated)

	require.NoError(t, c.DeleteStubZone(t.Context(), "corp.example"))

	_, err = c.FindStubZone(t.Context(), "corp.example")
	require.ErrorIs(t, err, client.ErrNotFound)
	require.ErrorIs(t, c.DeleteStubZone(t.Context(), "corp.example"), client.ErrNotFound)
}

func TestCreateExistingStubZone(t *testing.T) {
	t.Parallel()

	server := testserver.Start(t)
	c := newClient(t, server.URL, server.CA, server.Token)
	zone := client.StubZone{Name: "twice.example", Addresses: []string{"192.0.2.53"}}

	_, err := c.CreateStubZone(t.Context(), zone)
	require.NoError(t, err)

	_, err = c.CreateStubZone(t.Context(), zone)
	require.ErrorIs(t, err, client.ErrAlreadyExists)
	assert.EqualError(t, err, "client: create stub zone twice.example: The entry is already declared.\n"+
		"File: /etc/unbound/unbound-manager.d/stub-zones.conf")
}

func TestRejectedToken(t *testing.T) {
	t.Parallel()

	server := testserver.Start(t)
	c := newClient(t, server.URL, server.CA, "wrong-token")

	_, err := c.FindStubZone(t.Context(), "corp.example")
	require.EqualError(t, err,
		"client: read stub zone corp.example: The bearer token is missing or isn't valid.")
	assert.NotErrorIs(t, err, client.ErrNotFound)
}

func TestUntrustedCertificate(t *testing.T) {
	t.Parallel()

	server := testserver.Start(t)
	otherCA, _ := testserver.NewCA(t)
	c := newClient(t, server.URL, otherCA, server.Token)

	_, err := c.FindStubZone(t.Context(), "corp.example")
	require.ErrorAs(t, err, new(*tls.CertificateVerificationError))
}

// startPlain runs a TLS server that isn't unbound-manager, as a proxy or a wrong address would be.
func startPlain(t *testing.T, handler http.HandlerFunc) *client.Client {
	t.Helper()

	ca, certificate := testserver.NewCA(t)
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12}
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)

	return newClient(t, server.URL, ca, "s3cret")
}

func TestAnswersFromSomethingElse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		handler http.HandlerFunc
		status  string
	}{
		{name: "unknown path", handler: http.NotFound, status: "404 Not Found"},
		{
			name: "redirect",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/elsewhere" {
					t.Error("the redirect was followed")
				}

				http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
			},
			status: "307 Temporary Redirect",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := startPlain(t, test.handler).FindStubZone(t.Context(), "corp.example")
			require.EqualError(t, err,
				"client: read stub zone corp.example: unexpected response: "+test.status)
			assert.NotErrorIs(t, err, client.ErrNotFound)
		})
	}
}

func TestNewRefusesBadSettings(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		address string
		token   string
		want    error
	}{
		{name: "plain HTTP", address: "http://resolver.example:8443", token: "s3cret", want: client.ErrInvalidAddress},
		{name: "no scheme", address: "resolver.example:8443", token: "s3cret", want: client.ErrInvalidAddress},
		{name: "no host", address: "https://", token: "s3cret", want: client.ErrInvalidAddress},
		{name: "port without a host", address: "https://:8443", token: "s3cret", want: client.ErrInvalidAddress},
		{ //nolint:gosec // A made-up password, to check that the error doesn't quote it.
			name: "password in the address", address: "https://u:s3cret@resolver.example",
			token: "s3cret", want: client.ErrInvalidAddress,
		},
		{name: "query", address: "https://resolver.example?a=b", token: "s3cret", want: client.ErrInvalidAddress},
		{name: "empty token", address: "https://resolver.example", token: "", want: client.ErrInvalidToken},
		{name: "token with a line break", address: "https://resolver.example", token: "s3cret\n", want: client.ErrInvalidToken},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			_, err := client.New(test.address, test.token)
			require.ErrorIs(t, err, test.want)
			assert.NotContains(t, err.Error(), "s3cret")
		})
	}
}

func TestRefusalReasons(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{
			name: "invalid input", status: http.StatusBadRequest,
			body: `{"code":"invalid_input","detail":"The request has invalid values.","errors":[
				{"field":"/addresses/0","message":"Not an IP address."},{"field":"","message":"Bad s3cret."},
				{"field":"/s3cret","message":"Unknown."}]}`,
			want: "The request has invalid values.\n  /addresses/0: Not an IP address.\n  Bad (redacted).\n" +
				"  /(redacted): Unknown.",
		},
		{
			name: "rejected by Unbound", status: http.StatusUnprocessableEntity,
			body: `{"code":"change_rejected","detail":"Unbound rejected the change.","requestId":"4f9c",
				"unboundOutput":["unbound.conf:12: error: bad local-zone type","read unbound.conf failed"]}`,
			want: "Unbound rejected the change.\nUnbound's message:\n" +
				"  unbound.conf:12: error: bad local-zone type\n  read unbound.conf failed",
		},
		{
			name: "rejected without a message", status: http.StatusUnprocessableEntity,
			body: `{"code":"change_rejected","detail":"Unbound rejected the change.","unboundOutput":[]}`,
			want: "Unbound rejected the change.\nUnbound gave no message.",
		},
		{
			name: "overridden option", status: http.StatusConflict,
			body: `{"code":"already_exists","detail":"A declaration elsewhere overrides the option.",
				"file":"/etc/unbound/tuning.conf","option":"num-threads","requestId":"4f9c"}`,
			want: "A declaration elsewhere overrides the option.\n" +
				"File: /etc/unbound/tuning.conf\nOption: num-threads",
		},
		{
			name: "missing scope", status: http.StatusForbidden,
			body: `{"code":"missing_scope","detail":"The operation isn't allowed.","scope":"unbound:write"}`,
			want: "The operation isn't allowed.\nMissing scope: unbound:write",
		},
		{
			name: "unreadable configuration", status: http.StatusInternalServerError,
			body: `{"code":"unreadable_configuration","detail":"A configuration file can't be read.",
				"file":"/etc/unbound/stub-zones.conf","requestId":"4f9c"}`,
			want: "A configuration file can't be read.\nFile: /etc/unbound/stub-zones.conf",
		},
		{
			name: "internal error", status: http.StatusInternalServerError,
			body: `{"code":"internal_error","detail":"The service failed to handle the request.",
				"requestId":"4f9c-s3cret"}`,
			want: "The service failed to handle the request.\nRequest ID: 4f9c-(redacted)",
		},
		{
			name: "token echoed back", status: http.StatusUnprocessableEntity,
			body: `{"code":"change_rejected","detail":"Refused s3cret.","file":"/s3cret","option":"s3cret",
				"scope":"s3cret","unboundOutput":["Authorization: Bearer s3cret"]}`,
			want: "Refused (redacted).\nFile: /(redacted)\nOption: (redacted)\nMissing scope: (redacted)\n" +
				"Unbound's message:\n  Authorization: Bearer (redacted)",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			c := startPlain(t, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})

			_, err := c.FindStubZone(t.Context(), "corp.example")
			require.EqualError(t, err, "client: read stub zone corp.example: "+test.want)
		})
	}
}
