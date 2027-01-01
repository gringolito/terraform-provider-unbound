// Package client talks to the HTTPS API of unbound-manager.
package client

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var (
	// ErrNotFound means the service manages no such entry.
	ErrNotFound = errors.New("not found")
	// ErrAlreadyExists means the resolver already declares the entry.
	ErrAlreadyExists = errors.New("already exists")

	ErrInvalidAddress = errors.New("the address isn't of the form https://host:port, without a user name, password or query")
	ErrInvalidToken   = errors.New("the token is empty, or has spaces, line breaks or other characters a bearer token can't have")
)

const (
	codeNotFound      = "not_found"
	codeAlreadyExists = "already_exists"

	requestTimeout = time.Minute
)

// Error is a request that the service answered with a failure.
type Error struct {
	Status int
	// Code and Detail are empty when the answer isn't one the API defines.
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("unexpected response: %d %s", e.Status, http.StatusText(e.Status))
	}

	return e.Detail
}

// Is matches on the code and not the status alone, so that a wrong address that answers 404 isn't
// taken for a deleted entry.
func (e *Error) Is(target error) bool {
	switch e.Code {
	case codeNotFound:
		return target == ErrNotFound
	case codeAlreadyExists:
		return target == ErrAlreadyExists
	default:
		return false
	}
}

// Client sends requests to one unbound-manager.
type Client struct {
	base  *url.URL
	token string
	roots *x509.CertPool
	tls   *tls.Config
	http  *http.Client

	certificate          tls.Certificate
	advice               string
	certificateRequested atomic.Bool
}

type Option func(*Client)

// WithRootCAs trusts these CAs in place of the system's.
func WithRootCAs(roots *x509.CertPool) Option {
	return func(c *Client) { c.roots = roots }
}

// New returns a client for the service at address. It doesn't connect to it. Its errors never quote
// the address or the token, which may be secret.
func New(address, token string, opts ...Option) (*Client, error) {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, ErrInvalidAddress
	}

	if token == "" || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, ErrInvalidToken
	}

	c := &Client{base: parsed.JoinPath("api/v1"), token: token}
	for _, opt := range opts {
		opt(c)
	}

	c.tls = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: c.roots, GetClientCertificate: c.presentCertificate}
	c.http = &http.Client{
		Timeout: requestTimeout,
		Transport: &http.Transport{
			Proxy:             http.ProxyFromEnvironment,
			ForceAttemptHTTP2: true,
			// Cloned, because HTTP/2 adds its protocols to the configuration it's given.
			TLSClientConfig: c.tls.Clone(),
		},
		// The API doesn't redirect, and following one could send the token somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	return c, nil
}

// do sends in, if not nil, and decodes a response with the wanted status into out, if not nil. It
// escapes each segment, which must not be empty, "." or "..", because those would change the path.
func (c *Client) do(ctx context.Context, method string, want int, in, out any, segments ...string) (err error) {
	target := c.base
	for _, segment := range segments {
		target = target.JoinPath(url.PathEscape(segment))
	}

	fields := map[string]any{"method": method, "path": target.EscapedPath()}

	defer func() {
		if err != nil {
			fields["error"] = err.Error()
		}

		tflog.Debug(ctx, "unbound-manager request", fields)
	}()

	var body io.Reader

	if in != nil {
		encoded, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}

		body = bytes.NewReader(encoded)
	}

	request, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return err
	}

	request.Header.Set("Authorization", "Bearer "+c.token)

	if in != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := c.http.Do(request)
	if err != nil {
		return c.explain(ctx, err)
	}

	defer func() { _ = response.Body.Close() }()

	fields["status"] = response.StatusCode

	if response.StatusCode != want {
		failure := &Error{}
		// An answer that isn't a problem document leaves Code and Detail empty.
		_ = json.NewDecoder(response.Body).Decode(failure)
		failure.Status = response.StatusCode

		return failure
	}

	if out == nil {
		return nil
	}

	if err := json.NewDecoder(response.Body).Decode(out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}

	return nil
}
