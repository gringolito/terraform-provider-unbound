// Package testserver is an in-memory unbound-manager that follows its OpenAPI specification.
package testserver

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
)

// Server is a running test server, with what a client needs to connect to it.
type Server struct {
	URL   string
	CA    string
	Token string
	// ReadOnlyToken has only the unbound:read scope.
	ReadOnlyToken string

	failChanges atomic.Bool
	rejection   atomic.Pointer[[]string]
	loseAnswers atomic.Bool

	mu                sync.Mutex
	stubZones         map[string][]string
	declaredStubZones map[string]string
}

// Start runs a server until the test ends.
func Start(t testing.TB) *Server {
	t.Helper()

	ca, certificate := NewCA(t)
	s := &Server{
		CA: ca, Token: "test-token-" + rand.Text(), ReadOnlyToken: "test-read-token-" + rand.Text(),
		stubZones: map[string][]string{}, declaredStubZones: map[string]string{},
	}

	mux := http.NewServeMux()
	s.handleStubZones(mux)

	server := httptest.NewUnstartedServer(Conform(t, s.guard(mux)))
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	t.Cleanup(server.Close)

	s.URL = server.URL

	return s
}

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization := r.Header.Get("Authorization")
		readOnly := authorization == "Bearer "+s.ReadOnlyToken

		if !readOnly && authorization != "Bearer "+s.Token {
			fail(w, problem{
				Status: http.StatusUnauthorized,
				Code:   "unauthenticated",
				Detail: "The bearer token is missing or isn't valid.",
			})

			return
		}

		if refusal, refused := s.refusal(r.Method, readOnly); refused {
			fail(w, refusal)

			return
		}

		if r.Method != http.MethodGet && s.loseAnswers.Load() {
			next.ServeHTTP(httptest.NewRecorder(), r)
			panic(http.ErrAbortHandler)
		}

		next.ServeHTTP(w, r)
	})
}

// LoseAnswers makes the server make each change and drop the connection without answering.
func (s *Server) LoseAnswers(lose bool) {
	s.loseAnswers.Store(lose)
}

func (s *Server) refusal(method string, readOnly bool) (problem, bool) {
	if method == http.MethodGet {
		return problem{}, false
	}

	if readOnly {
		return problem{
			Status: http.StatusForbidden,
			Code:   "missing_scope",
			Detail: "The token lacks the scope unbound:write.",
			Scope:  "unbound:write",
		}, true
	}

	if s.failChanges.Load() {
		return problem{
			Status: http.StatusInternalServerError,
			Code:   "internal_error",
			Detail: "The service failed to handle the request.",
		}, true
	}

	if output := s.rejection.Load(); output != nil {
		return problem{
			Status:        http.StatusUnprocessableEntity,
			Code:          "change_rejected",
			Detail:        "Unbound rejected the change.",
			UnboundOutput: *output,
		}, true
	}

	return problem{}, false
}

// FailChanges makes the server fail every request that changes something, while reads still work.
func (s *Server) FailChanges(fail bool) {
	s.failChanges.Store(fail)
}

// RejectChanges makes Unbound reject every change, giving output as its message, until called with
// nil.
func (s *Server) RejectChanges(output []string) {
	if output == nil {
		s.rejection.Store(nil)

		return
	}

	s.rejection.Store(&output)
}

type problem struct {
	Status    int          `json:"status"`
	Title     string       `json:"title"`
	Detail    string       `json:"detail"`
	Code      string       `json:"code"`
	RequestID string       `json:"requestId"`
	Errors    []inputError `json:"errors,omitempty"`
	File      string       `json:"file,omitempty"`
	Scope     string       `json:"scope,omitempty"`
	// omitzero keeps an empty list, which a rejection without a message has.
	UnboundOutput []string `json:"unboundOutput,omitzero"`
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
