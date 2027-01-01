// Package testserver is an in-memory unbound-manager that follows its OpenAPI specification.
package testserver

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
)

// Server is a running test server, with what a client needs to connect to it.
type Server struct {
	URL   string
	CA    string
	Token string

	failChanges atomic.Bool

	mu                 sync.Mutex
	stubZones          map[string][]string
	accessControlRules map[netip.Prefix]string
}

// Start runs a server until the test ends.
func Start(t testing.TB) *Server {
	t.Helper()

	ca, certificate := NewCA(t)
	s := &Server{
		CA: ca, Token: "test-token-" + rand.Text(),
		stubZones: map[string][]string{}, accessControlRules: map[netip.Prefix]string{},
	}

	mux := http.NewServeMux()
	s.handleStubZones(mux)
	s.handleAccessControlRules(mux)

	server := httptest.NewUnstartedServer(Conform(t, s.authenticate(mux)))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	t.Cleanup(server.Close)

	s.URL = server.URL

	return s
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+s.Token {
			fail(w, problem{
				Status: http.StatusUnauthorized,
				Code:   "unauthenticated",
				Detail: "The bearer token is missing or isn't valid.",
			})

			return
		}

		if r.Method != http.MethodGet && s.failChanges.Load() {
			fail(w, problem{
				Status: http.StatusInternalServerError,
				Code:   "internal_error",
				Detail: "The service failed to handle the request.",
			})

			return
		}

		next.ServeHTTP(w, r)
	})
}

// FailChanges makes the server fail every request that changes something, while reads still work.
func (s *Server) FailChanges(fail bool) {
	s.failChanges.Store(fail)
}

type problem struct {
	Status    int          `json:"status"`
	Title     string       `json:"title"`
	Detail    string       `json:"detail"`
	Code      string       `json:"code"`
	RequestID string       `json:"requestId"`
	Errors    []inputError `json:"errors,omitempty"`
	File      string       `json:"file,omitempty"`
}

type inputError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func fail(w http.ResponseWriter, p problem) {
	p.Title = http.StatusText(p.Status)
	p.RequestID = rand.Text()
	reply(w, p.Status, "application/problem+json", p)
}

func reply(w http.ResponseWriter, status int, contentType string, body any) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func decode(w http.ResponseWriter, r *http.Request, body any) bool {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(body); err != nil {
		failInput(w, []inputError{{Field: "", Message: "The body isn't a JSON object with known fields."}})

		return false
	}

	return true
}

func failInput(w http.ResponseWriter, invalid []inputError) {
	fail(w, problem{
		Status: http.StatusBadRequest,
		Code:   "invalid_input",
		Detail: "The request has invalid values.",
		Errors: invalid,
	})
}
