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
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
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
	codeNotFound       = "not_found"
	codeAlreadyExists  = "already_exists"
	codeChangeRejected = "change_rejected"
	codeInternalError  = "internal_error"

	readTimeout = time.Minute
	// The service ends a request that changes something after 4.5 minutes, so its answer arrives first.
	changeTimeout = 5 * time.Minute
	// Together these are how long an unreachable service takes to fail. Behind a proxy that doesn't
	// answer CONNECT, net/http's own limit of one minute applies.
	dialTimeout      = 10 * time.Second
	handshakeTimeout = 20 * time.Second
)

// Error is a request that the service answered with a failure. Its message has everything the
// service said about the reason.
type Error struct {
	Status int
	// The other fields are empty when the answer isn't one the API defines, or doesn't have them.
	Code      string `json:"code"`
	Detail    string `json:"detail"`
	RequestID string `json:"requestId"`
	// File declares or overrides the entry, or can't be read.
	File string `json:"file"`
	// Option is the server option that File overrides.
	Option string `json:"option"`
	// Scope is the one the token lacks.
	Scope         string       `json:"scope"`
	UnboundOutput []string     `json:"unboundOutput"`
	Errors        []InputError `json:"errors"`
}

// InputError is a value of a request that the service refused.
type InputError struct {
	// Field is a path parameter's name or a JSON Pointer into the body, and empty for the whole body.
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	if e.Detail == "" {
		return fmt.Sprintf("unexpected response: %d %s", e.Status, http.StatusText(e.Status))
	}

	var message strings.Builder

	message.WriteString(e.Detail)

	for _, field := range []struct{ label, value string }{
		{"File", e.File}, {"Option", e.Option}, {"Missing scope", e.Scope},
	} {
		if field.value != "" {
			fmt.Fprintf(&message, "\n%s: %s", field.label, field.value)
		}
	}

	for _, invalid := range e.Errors {
		if invalid.Field == "" {
			fmt.Fprintf(&message, "\n  %s", invalid.Message)
		} else {
			fmt.Fprintf(&message, "\n  %s: %s", invalid.Field, invalid.Message)
		}
	}

	if e.Code == codeChangeRejected {
		if len(e.UnboundOutput) == 0 {
			message.WriteString("\nUnbound gave no message.")
		} else {
			// Indented to keep each of Unbound's lines whole.
			message.WriteString("\nUnbound's message:\n  " + strings.Join(e.UnboundOutput, "\n  "))
		}
	}

	// Only an internal error is one the service asks people to report.
	if e.Code == codeInternalError && e.RequestID != "" {
		message.WriteString("\nRequest ID: " + e.RequestID)
	}

	return message.String()
}

// redact removes secret from the text the service sent, in case it repeats the request.
func (e *Error) redact(secret string) {
	hide := func(text *string) { *text = strings.ReplaceAll(*text, secret, "(redacted)") }

	for _, text := range []*string{&e.Detail, &e.RequestID, &e.File, &e.Option, &e.Scope} {
		hide(text)
	}

	for i := range e.UnboundOutput {
		hide(&e.UnboundOutput[i])
	}

	for i := range e.Errors {
		hide(&e.Errors[i].Field)
		hide(&e.Errors[i].Message)
	}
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
	dial  func(ctx context.Context, network, address string) (net.Conn, error)
	http  *http.Client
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

	c := &Client{base: parsed.JoinPath("api/v1"), token: token, dial: (&net.Dialer{}).DialContext}
	for _, opt := range opts {
		opt(c)
	}

	c.http = &http.Client{
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				ctx, cancel := context.WithTimeout(ctx, dialTimeout)
				defer cancel()

				return c.dial(ctx, network, address)
			},
			TLSHandshakeTimeout: handshakeTimeout,
			ForceAttemptHTTP2:   true,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: c.roots},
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

	timeout := readTimeout
	if method != http.MethodGet {
		timeout = changeTimeout
	}

	timed, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	sent := false
	traced := httptrace.WithClientTrace(timed, &httptrace.ClientTrace{
		// A connection that was dead before anything was written is replaced, which starts over.
		GetConn: func(string) { sent = false },
		GotConn: func(httptrace.GotConnInfo) { sent = true },
	})

	request, err := http.NewRequestWithContext(traced, method, target.String(), body)
	if err != nil {
		return err
	}

	request.Header.Set("Authorization", "Bearer "+c.token)

	if in != nil {
		request.Header.Set("Content-Type", "application/json")
	}

	response, err := c.http.Do(request)
	if err != nil {
		if sent {
			return unanswered(method, err)
		}

		return err
	}

	defer func() { _ = response.Body.Close() }()

	fields["status"] = response.StatusCode

	if response.StatusCode != want {
		failure := &Error{}
		// An answer that isn't a problem document leaves Code and Detail empty.
		_ = json.NewDecoder(response.Body).Decode(failure)
		failure.Status = response.StatusCode
		failure.redact(c.token)

		return failure
	}

	if out == nil {
		return nil
	}

	if err := json.NewDecoder(response.Body).Decode(out); err != nil {
		return unanswered(method, fmt.Errorf("decode response: %w", err))
	}

	return nil
}

// unanswered adds what the caller can't know about a request whose answer didn't arrive.
func unanswered(method string, err error) error {
	if method == http.MethodGet {
		return err
	}

	advice := "The next plan shows the real state."
	// A plan doesn't look for entries that aren't in the state, so it shows a created one as new.
	if method == http.MethodPost {
		advice = "If the entry was created, import it: the next plan still shows it as new."
	}

	return fmt.Errorf("%w\nNo complete answer came back, so the change may still have been made. %s", err, advice)
}
