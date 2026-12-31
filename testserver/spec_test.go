package testserver_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gringolito/terraform-provider-unbound/testserver"
)

type recorder struct {
	testing.TB

	failures []string
}

func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func TestConform(t *testing.T) {
	t.Parallel()

	const zone = `{"name":"corp.example","addresses":["192.0.2.53"]}`

	tests := []struct {
		name    string
		path    string
		body    string
		status  int
		answer  string
		failure string
	}{
		{name: "allowed exchange", path: "/api/v1/stub-zones", body: zone, status: http.StatusCreated, answer: zone},
		{
			name: "unknown path", path: "/api/v1/zones", body: zone, status: http.StatusCreated, answer: zone,
			failure: "isn't in the specification",
		},
		{
			name: "unknown request field", path: "/api/v1/stub-zones", status: http.StatusCreated, answer: zone,
			body:    `{"name":"corp.example","addresses":["192.0.2.53"],"port":53}`,
			failure: "request POST /api/v1/stub-zones breaks",
		},
		{
			name: "name not in canonical form", path: "/api/v1/stub-zones", body: zone, status: http.StatusCreated,
			answer:  `{"name":"Corp.Example.","addresses":["192.0.2.53"]}`,
			failure: "response to POST /api/v1/stub-zones breaks",
		},
		{
			name: "undeclared status", path: "/api/v1/stub-zones", body: zone, status: http.StatusAccepted, answer: zone,
			failure: "response to POST /api/v1/stub-zones breaks",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			checked := &recorder{TB: t}
			handler := testserver.Conform(checked, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.answer)
			}))

			request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, test.path, strings.NewReader(test.body))
			request.Header.Set("Content-Type", "application/json")
			handler.ServeHTTP(httptest.NewRecorder(), request)

			if test.failure == "" {
				assert.Empty(t, checked.failures)

				return
			}

			require.Len(t, checked.failures, 1)
			assert.Contains(t, checked.failures[0], test.failure)
		})
	}
}
