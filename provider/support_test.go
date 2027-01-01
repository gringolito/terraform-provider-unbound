package provider_test

import (
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const resolverImage = "TEST_RESOLVER_IMAGE"

// Resources the pinned unbound-manager lacks, each with its API collection. See README.md.
var notOnRealService = map[string]string{}

func testPrefix(resource string) string {
	prefix := "TestAcc"
	for word := range strings.SplitSeq(strings.TrimPrefix(resource, "unbound_"), "_") {
		prefix += strings.ToUpper(word[:1]) + word[1:]
	}

	return prefix
}

func TestMain(m *testing.M) {
	if os.Getenv(resolverImage) != "" {
		untested := strings.Join(slices.Sorted(maps.Keys(notOnRealService)), ", ")
		if untested == "" {
			untested = "none"
		}

		fmt.Println("Resources not tested against the real service yet:", untested)
	}

	os.Exit(m.Run())
}

func TestAccRealServiceSupport(t *testing.T) {
	t.Parallel()

	if os.Getenv(resolverImage) == "" || os.Getenv("TF_ACC") == "" {
		t.Skip("needs the real service")
	}

	if len(notOnRealService) == 0 {
		t.Skip("every resource is tested against the real service")
	}

	server := newService(t)
	specification, err := openapi3.NewLoader().LoadFromFile("../testserver/openapi.yaml")
	require.NoError(t, err)

	for resource, collection := range notOnRealService {
		path := "/" + collection
		// A misspelled collection would answer 404 forever.
		require.NotNil(t, specification.Paths.Value(path), "%s: no %s in the specification", resource, path)

		response, err := server.requestAPI(t.Context(), http.MethodGet, path, nil)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		assert.Equal(t, http.StatusNotFound, response.StatusCode,
			"the pinned unbound-manager serves %s: remove %s from notOnRealService", path, resource)
	}
}
