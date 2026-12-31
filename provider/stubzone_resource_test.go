package provider_test

import (
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const stubZone = "unbound_stub_zone.test"

func expect(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(stubZone, action)}}
}

func stateHas(name string, addresses ...string) resource.TestCheckFunc {
	checks := make([]resource.TestCheckFunc, 0, 2+len(addresses))

	checks = append(checks,
		resource.TestCheckResourceAttr(stubZone, "name", name),
		resource.TestCheckResourceAttr(stubZone, "addresses.#", strconv.Itoa(len(addresses))),
	)
	for i, address := range addresses {
		checks = append(checks, resource.TestCheckResourceAttr(stubZone, "addresses."+strconv.Itoa(i), address))
	}

	return resource.ComposeAggregateTestCheckFunc(checks...)
}

func TestAccStubZone(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := func(name string, addresses ...string) string {
		return server.config(stubZoneConfig(name, addresses...))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasStubZone(t, "renamed.example"),
		Steps: []resource.TestStep{
			{
				// The API's address pattern refuses "::2:3:4:5:6:7:8", so the provider sends it in another form.
				Config:           config("Lifecycle.Example.", "192.0.2.53", "2001:DB8:0:0::53", "::2:3:4:5:6:7:8"),
				ConfigPlanChecks: expect(plancheck.ResourceActionCreate),
				Check: resource.ComposeAggregateTestCheckFunc(
					server.hasStubZone(t, "lifecycle.example", "192.0.2.53", "2001:db8::53", "0:2:3:4:5:6:7:8"),
					stateHas("Lifecycle.Example.", "192.0.2.53", "2001:DB8:0:0::53", "::2:3:4:5:6:7:8"),
				),
			},
			{
				Config:           config("Lifecycle.Example.", "192.0.2.54", "192.0.2.55"),
				ConfigPlanChecks: expect(plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					server.hasStubZone(t, "lifecycle.example", "192.0.2.54", "192.0.2.55"),
					stateHas("Lifecycle.Example.", "192.0.2.54", "192.0.2.55"),
				),
			},
			// Unbound gets the servers in the order they are listed, so reordering them is a change.
			{
				Config:           config("Lifecycle.Example.", "192.0.2.55", "192.0.2.54"),
				ConfigPlanChecks: expect(plancheck.ResourceActionUpdate),
				Check:            server.hasStubZone(t, "lifecycle.example", "192.0.2.55", "192.0.2.54"),
			},
			{
				Config:           config("Lifecycle.Example.", "192.0.2.54"),
				ConfigPlanChecks: expect(plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					server.hasStubZone(t, "lifecycle.example", "192.0.2.54"),
					stateHas("Lifecycle.Example.", "192.0.2.54"),
				),
			},
			{
				Config:           config("lifecycle.example", "192.0.2.54"),
				ConfigPlanChecks: expect(plancheck.ResourceActionNoop),
			},
			{
				Config:           config("renamed.example", "192.0.2.54"),
				ConfigPlanChecks: expect(plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					server.hasStubZone(t, "lifecycle.example"),
					server.hasStubZone(t, "renamed.example", "192.0.2.54"),
				),
			},
		},
	})
}

func TestAccStubZoneImport(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := server.config(stubZoneConfig("Import.Example.", "2001:DB8:0::53", "192.0.2.53"))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasStubZone(t, "import.example"),
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					server.send(t, http.MethodPost, "", map[string]any{
						"name":      "import.example",
						"addresses": []string{"2001:db8::53", "192.0.2.53"},
					}, http.StatusCreated)
				},
				Config:             config,
				ResourceName:       stubZone,
				ImportState:        true,
				ImportStateId:      "import.example",
				ImportStatePersist: true,
			},
			{
				Config:           config,
				ConfigPlanChecks: expect(plancheck.ResourceActionNoop),
				Check:            server.hasStubZone(t, "import.example", "2001:db8::53", "192.0.2.53"),
			},
			{
				ResourceName:  stubZone,
				ImportState:   true,
				ImportStateId: "Import.Example.",
				// Without a previous state, the addresses are the server's. The name is the ID.
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					want := map[string]string{
						"%": "2", "name": "Import.Example.", "addresses.#": "2",
						"addresses.0": "2001:db8::53", "addresses.1": "192.0.2.53",
					}
					if len(states) != 1 || !maps.Equal(states[0].Attributes, want) {
						return fmt.Errorf("imported %v, not %v", states, want)
					}

					return nil
				},
			},
			{
				ResourceName:  stubZone,
				ImportState:   true,
				ImportStateId: "../server-options",
				ExpectError:   regexp.MustCompile(`Invalid stub zone name`),
			},
		},
	})
}

func TestAccStubZoneChangedOutsideTerraform(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := server.config(stubZoneConfig("drift.example", "192.0.2.53"))
	created := resource.ComposeAggregateTestCheckFunc(
		server.hasStubZone(t, "drift.example", "192.0.2.53"),
		stateHas("drift.example", "192.0.2.53"),
	)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasStubZone(t, "drift.example"),
		Steps: []resource.TestStep{
			{Config: config, Check: created},
			{
				PreConfig: func() {
					server.send(t, http.MethodPut, "/drift.example",
						map[string]any{"addresses": []string{"192.0.2.53", "192.0.2.99"}}, http.StatusOK)
				},
				Config:           config,
				ConfigPlanChecks: expect(plancheck.ResourceActionUpdate),
				Check:            created,
			},
			{
				PreConfig: func() {
					server.send(t, http.MethodDelete, "/drift.example", nil, http.StatusNoContent)
				},
				Config:           config,
				ConfigPlanChecks: expect(plancheck.ResourceActionCreate),
				Check:            created,
			},
		},
	})
}

func TestAccStubZoneAlreadyExists(t *testing.T) {
	t.Parallel()

	server := newService(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		Steps: []resource.TestStep{{
			PreConfig: func() {
				server.send(t, http.MethodPost, "",
					map[string]any{"name": "taken.example", "addresses": []string{"192.0.2.1"}}, http.StatusCreated)
			},
			Config: server.config(stubZoneConfig("taken.example", "192.0.2.53")),
			ExpectError: regexp.MustCompile(
				`(?s)Stub zone taken\.example not created.*name\s+= "taken\.example".*The entry is already declared\.`),
		}},
		CheckDestroy: server.hasStubZone(t, "taken.example", "192.0.2.1"),
	})
}

func TestAccStubZoneRefusedWhenPlanning(t *testing.T) {
	t.Parallel()

	server := newService(t)

	tests := []struct {
		name   string
		config string
		error  string
	}{
		{name: "no addresses argument", config: `resource "unbound_stub_zone" "test" { name = "a.example" }`, error: `"addresses" is required`},
		{name: "no address", config: stubZoneConfig("a.example", []string{}...), error: `at least one server address`},
		{name: "host name", config: stubZoneConfig("a.example", "ns1.example"), error: `Invalid server address`},
		{name: "address with a port", config: stubZoneConfig("a.example", "192.0.2.53:53"), error: `Invalid server address`},
		{name: "zone identifier", config: stubZoneConfig("a.example", "fe80::1%eth0"), error: `Invalid server address`},
		{name: "null address", config: `resource "unbound_stub_zone" "test" {
  name      = "a.example"
  addresses = [null]
}`, error: `Invalid server address`},
		{name: "repeated address", config: stubZoneConfig("a.example", "2001:db8::53", "2001:DB8:0::53"), error: `Repeated server address`},
		{name: "root zone", config: stubZoneConfig(".", "192.0.2.53"), error: `Invalid domain name`},
		{name: "slash", config: stubZoneConfig("a/b.example", "192.0.2.53"), error: `Invalid domain name`},
		{name: "leading hyphen", config: stubZoneConfig("-a.example", "192.0.2.53"), error: `Invalid domain name`},
		{name: "empty label", config: stubZoneConfig("a..example", "192.0.2.53"), error: `Invalid domain name`},
		{name: "name too long", config: stubZoneConfig(strings.Repeat("a.", 127)+"a", "192.0.2.53"), error: `Invalid domain name`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories,
				Steps: []resource.TestStep{{
					Config:      server.config(test.config),
					PlanOnly:    true,
					ExpectError: regexp.MustCompile(test.error),
				}},
			})
		})
	}
}
