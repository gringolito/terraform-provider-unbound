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

const advice = "Configure a certificate"

var tlsVersions = []struct {
	name    string
	version uint16
}{{"TLS 1.2", tls.VersionTLS12}, {"TLS 1.3", tls.VersionTLS13}}

func clientCertificate(t *testing.T, certPEM, keyPEM string) client.Option {
	t.Helper()

	certificate, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	require.NoError(t, err)

	return client.WithClientCertificate(certificate)
}

func TestClientCertificate(t *testing.T) {
	t.Parallel()

	for _, version := range tlsVersions {
		t.Run(version.name, func(t *testing.T) {
			t.Parallel()

			server := testserver.Start(t, testserver.RequireClientCertificate(), testserver.MaxTLSVersion(version.version))
			_, otherCert, otherKey := testserver.NewClientCertificate(t)

			tests := []struct {
				name  string
				opts  []client.Option
				want  error
				cause string
			}{
				{name: "trusted", opts: []client.Option{clientCertificate(t, server.ClientCertificate, server.ClientKey)}},
				{name: "none", want: client.ErrClientCertificateRequired},
				{
					name: "from another CA", opts: []client.Option{clientCertificate(t, otherCert, otherKey)},
					want: client.ErrClientCertificateRefused, cause: "unknown certificate authority",
				},
			}

			for _, test := range tests {
				t.Run(test.name, func(t *testing.T) {
					t.Parallel()

					roots := x509.NewCertPool()
					require.True(t, roots.AppendCertsFromPEM([]byte(server.CA)))

					// The refusal races with sending the request, so one attempt proves little.
					for range 100 {
						c, err := client.New(server.URL, server.Token,
							append(test.opts, client.WithRootCAs(roots), client.WithClientCertificateAdvice(advice))...)
						require.NoError(t, err)

						_, err = c.CreateStubZone(t.Context(), client.StubZone{
							Name: "certificate.example", Addresses: []string{"192.0.2.53"},
						})
						if test.want == nil {
							require.NoError(t, err)

							return
						}

						require.ErrorIs(t, err, test.want)
						require.ErrorContains(t, err, test.cause)
						require.ErrorContains(t, err, advice)
					}
				})
			}
		})
	}
}

// A handshake that fails before the server asks for a certificate draws the same alert as a missing
// one in TLS 1.2.
func TestHandshakeFailureBeforeClientCertificate(t *testing.T) {
	t.Parallel()

	ca, certificate := testserver.NewCA(t)
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.TLS = &tls.Config{ //nolint:gosec // The version under test.
		Certificates: []tls.Certificate{certificate}, ClientAuth: tls.RequireAnyClientCert,
		MinVersion: tls.VersionTLS12, MaxVersion: tls.VersionTLS12,
		// No cipher suite for an ECDSA certificate.
		CipherSuites: []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256},
	}
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)

	_, err := newClient(t, server.URL, ca, "token").FindStubZone(t.Context(), "corp.example")
	require.ErrorContains(t, err, "handshake failure")
	assert.NotErrorIs(t, err, client.ErrClientCertificateRequired)
}

func TestFailureUnrelatedToClientCertificate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		asks     tls.ClientAuthType
		protocol bool
	}{
		{name: "server that doesn't ask for one", asks: tls.NoClientCert},
		{name: "server that accepts none", asks: tls.RequestClientCert},
		{name: "server that accepts none over HTTP/2", asks: tls.RequestClientCert, protocol: true},
	}

	for _, version := range tlsVersions {
		for _, test := range tests {
			t.Run(version.name+" "+test.name, func(t *testing.T) {
				t.Parallel()

				ca, certificate := testserver.NewCA(t)
				server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
					panic(http.ErrAbortHandler)
				}))
				server.TLS = &tls.Config{
					Certificates: []tls.Certificate{certificate}, ClientAuth: test.asks,
					MinVersion: tls.VersionTLS12, MaxVersion: version.version,
				}
				server.EnableHTTP2 = test.protocol
				server.Config.ErrorLog = log.New(io.Discard, "", 0)
				server.StartTLS()
				t.Cleanup(server.Close)

				_, err := newClient(t, server.URL, ca, "token").FindStubZone(t.Context(), "corp.example")
				require.Error(t, err)
				require.NotErrorIs(t, err, client.ErrClientCertificateRequired)
				assert.NotErrorIs(t, err, client.ErrClientCertificateRefused)
			})
		}
	}
}
