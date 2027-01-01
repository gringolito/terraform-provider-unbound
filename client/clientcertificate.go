package client

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"slices"
	"time"
)

var (
	ErrClientCertificateRequired = errors.New("the service requires a client certificate, and none is configured")
	ErrClientCertificateRefused  = errors.New("the service refused the client certificate")
)

const probeTimeout = 2 * time.Second

// The TLS alerts a server answers a missing or untrusted client certificate with.
var certificateAlerts = []tls.AlertError{
	40,  // handshake_failure: a missing certificate, in TLS 1.2
	42,  // bad_certificate
	43,  // unsupported_certificate
	44,  // certificate_revoked
	45,  // certificate_expired
	46,  // certificate_unknown
	48,  // unknown_ca
	49,  // access_denied
	116, // certificate_required: a missing certificate, in TLS 1.3
}

// WithClientCertificate presents this certificate when the service asks for one.
func WithClientCertificate(certificate tls.Certificate) Option {
	return func(c *Client) { c.certificate = certificate }
}

// WithClientCertificateAdvice ends the error about a missing or refused client certificate with how
// the caller's user sets one.
func WithClientCertificateAdvice(advice string) Option {
	return func(c *Client) { c.advice = advice }
}

// presentCertificate sends the certificate even when the server names other CAs, so that the server
// says what is wrong with it. Without one, it sends none.
func (c *Client) presentCertificate(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
	c.certificateRequested.Store(true)

	return &c.certificate, nil
}

// explain says so when a request failed because of the client certificate.
func (c *Client) explain(ctx context.Context, err error) error {
	// A handshake failure before the server asked for a certificate is about something else.
	if !c.certificateRequested.Load() {
		return err
	}

	cause := err
	if !isCertificateAlert(cause) {
		// In TLS 1.3 the refusal arrives after the handshake, and the failure to send the request can
		// hide it. A connection that sends nothing receives it.
		if cause = c.probe(ctx); !isCertificateAlert(cause) {
			return err
		}
	}

	reason := ErrClientCertificateRefused
	if len(c.certificate.Certificate) == 0 {
		reason = ErrClientCertificateRequired
	}

	if c.advice == "" {
		return fmt.Errorf("%w: %w", reason, cause)
	}

	return fmt.Errorf("%w: %w. %s", reason, cause, c.advice)
}

// probe connects and returns the first thing the service says. It ignores proxies, so behind one the
// error stays as it was.
func (c *Client) probe(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	config := c.tls.Clone()
	// An HTTP/2 server that accepts the connection speaks first, which ends the wait.
	config.NextProtos = []string{"h2", "http/1.1"}

	address := net.JoinHostPort(c.base.Hostname(), cmp.Or(c.base.Port(), "443"))

	conn, err := (&tls.Dialer{Config: config}).DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}

	defer func() { _ = conn.Close() }()

	// TLS 1.2 refuses during the handshake, so there is nothing more to hear.
	if conn.(*tls.Conn).ConnectionState().Version < tls.VersionTLS13 { //nolint:forcetypeassert // A tls.Dialer's.
		return nil
	}

	deadline, _ := ctx.Deadline()
	if err := conn.SetReadDeadline(deadline); err != nil {
		return err
	}

	_, err = conn.Read(make([]byte, 1))

	return err
}

func isCertificateAlert(err error) bool {
	opError, ok := errors.AsType[*net.OpError](err)
	if !ok || opError.Op != "remote error" {
		return false
	}

	// crypto/tls keeps the received alert's type to itself, but it reads as the AlertError does.
	return slices.ContainsFunc(certificateAlerts, func(alert tls.AlertError) bool {
		return opError.Err.Error() == alert.Error()
	})
}
