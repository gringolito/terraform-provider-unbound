package provider_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/gringolito/terraform-provider-unbound/testserver"
)

// clearEnvironment keeps the developer's own settings out of a test.
func clearEnvironment(t *testing.T) {
	t.Helper()

	for _, name := range []string{
		"UNBOUND_ADDRESS", "UNBOUND_TOKEN", "UNBOUND_CA_CERTIFICATE",
		"UNBOUND_CLIENT_CERTIFICATE", "UNBOUND_CLIENT_KEY",
	} {
		t.Setenv(name, "")
	}
}

func TestAccProviderSettingsFromEnvironment(t *testing.T) {
	clearEnvironment(t)

	server := newService(t)
	t.Setenv("UNBOUND_ADDRESS", server.address)
	t.Setenv("UNBOUND_TOKEN", server.token)
	t.Setenv("UNBOUND_CA_CERTIFICATE", server.ca)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasStubZone(t, "environment.example"),
		Steps: []resource.TestStep{{
			Config: stubZoneConfig("environment.example", "192.0.2.53"),
			Check:  server.hasStubZone(t, "environment.example", "192.0.2.53"),
		}},
	})
}

func TestAccProviderRefusesSettings(t *testing.T) {
	clearEnvironment(t)

	server := newService(t)
	otherCA, _ := testserver.NewCA(t)
	settings := func(address, token, ca string) string {
		return fmt.Sprintf("provider \"unbound\" {\n%s%s%s}\n",
			attribute("address", address), attribute("token", token), attribute("ca_certificate", ca))
	}

	tests := []struct {
		name     string
		provider string
		error    string
	}{
		{name: "no address", provider: settings("", server.token, server.ca), error: `(?s)Missing service address.*UNBOUND_ADDRESS`},
		{name: "no token", provider: settings(server.address, "", server.ca), error: `(?s)Missing bearer token.*UNBOUND_TOKEN`},
		{name: "plain HTTP", provider: settings("http://127.0.0.1:8443", server.token, server.ca), error: `Invalid service address`},
		{name: "token with a space", provider: settings(server.address, "two words", server.ca), error: `Invalid bearer token`},
		{name: "not a certificate", provider: settings(server.address, server.token, "ca.pem"), error: `Invalid CA certificate`},
		// The system's CAs don't include the test server's.
		{name: "no CA", provider: settings(server.address, server.token, ""), error: `failed\s+to\s+verify\s+certificate`},
		{name: "another CA", provider: settings(server.address, server.token, otherCA), error: `unknown authority`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories,
				Steps: []resource.TestStep{{
					Config:      test.provider + stubZoneConfig("refused.example", "192.0.2.53"),
					ExpectError: regexp.MustCompile(test.error),
				}},
			})
		})
	}

	if err := server.hasStubZone(t, "refused.example")(nil); err != nil {
		t.Error(err)
	}
}

// The configuration wins over the environment, and "" opts out of the environment.
func TestAccProviderSettingsPrecedence(t *testing.T) {
	clearEnvironment(t)

	server := newService(t)
	t.Setenv("UNBOUND_ADDRESS", "https://127.0.0.1:1")
	t.Setenv("UNBOUND_TOKEN", "wrong-token")
	t.Setenv("UNBOUND_CA_CERTIFICATE", "not a certificate")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasStubZone(t, "precedence.example"),
		Steps: []resource.TestStep{
			{
				Config: fmt.Sprintf("provider \"unbound\" {\n  address = %q\n  token = \"\"\n}\n", server.address) +
					stubZoneConfig("precedence.example", "192.0.2.53"),
				ExpectError: regexp.MustCompile(`Missing bearer token`),
			},
			{
				Config: server.config(stubZoneConfig("precedence.example", "192.0.2.53")),
				Check:  server.hasStubZone(t, "precedence.example", "192.0.2.53"),
			},
		},
	})
}

func attribute(name, value string) string {
	if value == "" {
		return ""
	}

	return fmt.Sprintf("  %s = %q\n", name, value)
}
