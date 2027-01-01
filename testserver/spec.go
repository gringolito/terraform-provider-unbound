package testserver

import (
	"bytes"
	_ "embed"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
)

// openapi.yaml is a copy of unbound-manager's specification, fetched by `make update-openapi`.
//
//go:embed openapi.yaml
var specification []byte

// Conform serves next, and fails t for every request and response that the specification doesn't
// allow.
func Conform(t testing.TB, next http.Handler) http.Handler {
	t.Helper()

	router := newRouter(t)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route, pathParams, err := router.FindRoute(r)
		if err != nil {
			t.Errorf("testserver: %s %s isn't in the specification: %v", r.Method, r.URL.Path, err)
			http.NotFound(w, r)

			return
		}

		input := &openapi3filter.RequestValidationInput{
			Request:    r,
			PathParams: pathParams,
			Route:      route,
			Options: &openapi3filter.Options{
				AuthenticationFunc:    openapi3filter.NoopAuthenticationFunc,
				IncludeResponseStatus: true,
			},
		}
		if err := openapi3filter.ValidateRequest(r.Context(), input); err != nil {
			t.Errorf("testserver: request %s %s breaks the specification: %v", r.Method, r.URL.Path, err)
		}

		recorder := httptest.NewRecorder()
		next.ServeHTTP(recorder, r)

		err = openapi3filter.ValidateResponse(r.Context(), &openapi3filter.ResponseValidationInput{
			RequestValidationInput: input,
			Status:                 recorder.Code,
			Header:                 recorder.Header(),
			Body:                   io.NopCloser(bytes.NewReader(recorder.Body.Bytes())),
			Options:                input.Options,
		})
		if err != nil {
			t.Errorf("testserver: response to %s %s breaks the specification: %v", r.Method, r.URL.Path, err)
		}

		maps.Copy(w.Header(), recorder.Header())

		w.WriteHeader(recorder.Code)
		_, _ = w.Write(recorder.Body.Bytes())
	})
}

func newRouter(t testing.TB) routers.Router {
	t.Helper()

	document, err := openapi3.NewLoader().LoadFromData(specification)
	if err != nil {
		t.Fatalf("testserver: load the specification: %v", err)
	}

	// The specification's server has a host variable, and the test server listens elsewhere.
	document.Servers = openapi3.Servers{{URL: "/api/v1"}}
	dropLineBreakExclusions(document)

	router, err := gorillamux.NewRouter(document)
	if err != nil {
		t.Fatalf("testserver: route the specification: %v", err)
	}

	return router
}

// dropLineBreakExclusions removes the `not: {pattern: '[\r\n]'}` clauses, because kin-openapi can't
// decode a path parameter or a header that has one. They guard against regular expression engines
// where `$` matches before a line break. Go's doesn't, so the patterns beside them already refuse the
// same values.
func dropLineBreakExclusions(document *openapi3.T) {
	schemas := make([]*openapi3.SchemaRef, 0, 1+len(document.Components.Schemas))
	schemas = append(schemas, document.Components.Headers["Location"].Value.Schema)

	for _, schema := range document.Components.Schemas {
		schemas = append(schemas, schema)
	}

	for _, schema := range schemas {
		if not := schema.Value.Not; not != nil && not.Value.Pattern == `[\r\n]` {
			schema.Value.Not = nil
		}
	}
}
