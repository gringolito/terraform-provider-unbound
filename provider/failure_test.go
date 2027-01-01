package provider_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func TestAccStubZoneWrongToken(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := server.config(stubZoneConfig("token.example", "192.0.2.53"))
	wrongToken := server
	wrongToken.token = "wrong-token"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasStubZone(t, "token.example"),
		Steps: []resource.TestStep{
			{Config: config, Check: server.hasStubZone(t, "token.example", "192.0.2.53")},
			{
				Config:      wrongToken.config(stubZoneConfig("token.example", "192.0.2.53")),
				ExpectError: regexp.MustCompile(`Stub zone token\.example not read`),
			},
			{Config: config, ConfigPlanChecks: expect(plancheck.ResourceActionNoop)},
		},
	})
}

// A failed request must leave the state saying what the server has.
func TestAccStubZoneServiceFailures(t *testing.T) {
	t.Parallel()

	server := newTestServer(t)
	config := func(address string) string {
		return server.config(stubZoneConfig("failure.example", address))
	}
	unchanged := server.hasStubZone(t, "failure.example", "192.0.2.53")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasStubZone(t, "failure.example"),
		Steps: []resource.TestStep{
			{Config: config("192.0.2.53"), Check: unchanged},
			{
				PreConfig:   func() { server.failChanges(true) },
				Config:      config("192.0.2.54"),
				ExpectError: regexp.MustCompile(`Stub zone failure\.example not updated`),
			},
			{
				Config:      config("192.0.2.53"),
				Destroy:     true,
				ExpectError: regexp.MustCompile(`Stub zone failure\.example not deleted`),
			},
			{
				PreConfig: func() {
					if err := unchanged(nil); err != nil {
						t.Error(err)
					}

					server.failChanges(false)
				},
				Config:           config("192.0.2.54"),
				ConfigPlanChecks: expect(plancheck.ResourceActionUpdate),
				Check:            server.hasStubZone(t, "failure.example", "192.0.2.54"),
			},
		},
	})
}

// Values that another resource computes are unknown while planning.
func TestAccStubZoneUnknownValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		input     string
		zone      string
		resource  string
		addresses []string
	}{
		{
			name: "name", input: `"name.unknown.example"`, zone: "name.unknown.example",
			resource:  "name = terraform_data.value.output\n  addresses = [\"192.0.2.53\"]",
			addresses: []string{"192.0.2.53"},
		},
		{
			name: "one address", input: `"192.0.2.54"`, zone: "address.unknown.example",
			resource:  "name = \"address.unknown.example\"\n  addresses = [\"192.0.2.53\", terraform_data.value.output]",
			addresses: []string{"192.0.2.53", "192.0.2.54"},
		},
		{
			name: "address list", input: `tolist(["192.0.2.55"])`, zone: "list.unknown.example",
			resource:  "name = \"list.unknown.example\"\n  addresses = terraform_data.value.output",
			addresses: []string{"192.0.2.55"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := newService(t)

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories,
				CheckDestroy:             server.hasStubZone(t, test.zone),
				Steps: []resource.TestStep{{
					Config: server.config(`
resource "terraform_data" "value" {
  input = ` + test.input + `
}

resource "unbound_stub_zone" "test" {
  ` + test.resource + `
}`),
					Check: server.hasStubZone(t, test.zone, test.addresses...),
				}},
			})
		})
	}
}

func TestAccProviderUnknownSetting(t *testing.T) {
	t.Parallel()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		Steps: []resource.TestStep{{
			Config: `
resource "terraform_data" "token" {
  input = "later"
}

provider "unbound" {
  address = "https://resolver.example.com:8443"
  token   = terraform_data.token.output
}
` + stubZoneConfig("unknown.example", "192.0.2.53"),
			ExpectError: regexp.MustCompile(`Unknown connection setting`),
		}},
	})
}
