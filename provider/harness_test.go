package provider_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/gringolito/terraform-provider-unbound/provider"
	"github.com/gringolito/terraform-provider-unbound/testserver"
)

var providerFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"unbound": providerserver.NewProtocol6WithError(provider.New("test")()),
}

// service is the unbound-manager under test. It reads and changes stub zones without the provider's
// client, so that a test sees what is really on the server.
type service struct {
	address string
	ca      string
	token   string
	http    *http.Client

	failChanges func(bool)
}

func newService(t *testing.T) service {
	t.Helper()

	image := os.Getenv(resolverImage)
	if image == "" {
		return startTestServer(t)
	}

	for resource := range notOnRealService {
		if strings.HasPrefix(t.Name(), testPrefix(resource)) {
			t.Skipf("only against the test server: the real service doesn't support %s yet", resource)
		}
	}

	return startResolver(t, image)
}

func newTestServer(t *testing.T) service {
	t.Helper()

	if os.Getenv(resolverImage) != "" {
		t.Skip("only against the test server: uses controls that the real service doesn't have")
	}

	return startTestServer(t)
}

func startTestServer(t *testing.T) service {
	t.Helper()

	server := testserver.Start(t)
	s := newClient(t, server.URL, server.CA, server.Token)
	s.failChanges = server.FailChanges

	return s
}

func newClient(t *testing.T, address, ca, token string) service {
	t.Helper()

	roots := x509.NewCertPool()
	roots.AppendCertsFromPEM([]byte(ca))

	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	t.Cleanup(transport.CloseIdleConnections)

	return service{address: address, ca: ca, token: token, http: &http.Client{Transport: transport}}
}

func (s service) config(resources string) string {
	return fmt.Sprintf(`
provider "unbound" {
  address        = %q
  token          = %q
  ca_certificate = %q
}
%s`, s.address, s.token, s.ca, resources)
}

func stubZoneConfig(name string, addresses ...string) string {
	quoted, _ := json.Marshal(addresses)

	return fmt.Sprintf(`
resource "unbound_stub_zone" "test" {
  name      = %q
  addresses = %s
}`, name, quoted)
}

func (s service) request(ctx context.Context, method, path string, body any) (*http.Response, error) {
	return s.requestAPI(ctx, method, "/stub-zones"+path, body)
}

func (s service) requestAPI(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var encoded bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&encoded).Encode(body); err != nil {
			return nil, err
		}
	}

	request, err := http.NewRequestWithContext(ctx, method, s.address+"/api/v1"+path, &encoded)
	if err != nil {
		return nil, err
	}

	request.Header.Set("Authorization", "Bearer "+s.token)
	request.Header.Set("Content-Type", "application/json")

	return s.http.Do(request)
}

// send changes the server outside Terraform.
func (s service) send(t *testing.T, method, path string, body any, want int) {
	t.Helper()

	response, err := s.request(t.Context(), method, path, body)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != want {
		t.Fatalf("%s %s: %s", method, path, response.Status)
	}
}

// hasStubZone checks that the server has the zone with exactly these addresses, in this order, or
// that it has no such zone when none is given.
func (s service) hasStubZone(t *testing.T, name string, addresses ...string) func(*terraform.State) error {
	t.Helper()

	return func(*terraform.State) error {
		response, err := s.request(t.Context(), http.MethodGet, "/"+name, nil)
		if err != nil {
			return err
		}

		defer func() { _ = response.Body.Close() }()

		if len(addresses) == 0 {
			if response.StatusCode != http.StatusNotFound {
				return fmt.Errorf("stub zone %s is still there: %s", name, response.Status)
			}

			return nil
		}

		var zone struct {
			Name      string
			Addresses []string
		}
		if err := json.NewDecoder(response.Body).Decode(&zone); err != nil {
			return fmt.Errorf("stub zone %s: %s: %w", name, response.Status, err)
		}

		if zone.Name != name || !slices.Equal(zone.Addresses, addresses) {
			return fmt.Errorf("stub zone %s: the server has %q with %q, not %q",
				name, zone.Name, zone.Addresses, addresses)
		}

		return nil
	}
}
