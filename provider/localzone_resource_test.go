package provider_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	frameworkresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gringolito/terraform-provider-unbound/provider"
)

const localZone = "unbound_local_zone.test"

func localZoneConfig(name, zoneType string) string {
	return fmt.Sprintf(`
resource "unbound_local_zone" "test" {
  name = %q
  type = %q
}`, name, zoneType)
}

// sendLocalZone changes the server outside Terraform.
func (s service) sendLocalZone(t *testing.T, method, path string, body any, want int) {
	t.Helper()

	response, err := s.requestAPI(t.Context(), method, "/local-zones"+path, body)
	require.NoError(t, err)

	defer func() { _ = response.Body.Close() }()

	require.Equal(t, want, response.StatusCode, "%s %s", method, path)
}

// hasLocalZone checks that the server has the zone with this type, or that it has no such zone when
// the type is empty.
func (s service) hasLocalZone(t *testing.T, name, zoneType string) resource.TestCheckFunc {
	t.Helper()

	return func(*terraform.State) error {
		response, err := s.requestAPI(t.Context(), http.MethodGet, "/local-zones/"+name, nil)
		if err != nil {
			return err
		}

		defer func() { _ = response.Body.Close() }()

		if zoneType == "" {
			if response.StatusCode != http.StatusNotFound {
				return fmt.Errorf("local zone %s is still there: %s", name, response.Status)
			}

			return nil
		}

		var zone struct{ Name, Type string }
		if err := json.NewDecoder(response.Body).Decode(&zone); err != nil {
			return fmt.Errorf("local zone %s: %s: %w", name, response.Status, err)
		}

		if zone.Name != name || zone.Type != zoneType {
			return fmt.Errorf("local zone %s: the server has %q as %q, not %q", name, zone.Name, zone.Type, zoneType)
		}

		return nil
	}
}

func expectLocalZone(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(localZone, action)}}
}

func localZoneStateHas(name, zoneType string) resource.TestCheckFunc {
	return resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(localZone, "name", name),
		resource.TestCheckResourceAttr(localZone, "type", zoneType),
	)
}

func TestAccLocalZone(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := func(name, zoneType string) string {
		return server.config(localZoneConfig(name, zoneType))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasLocalZone(t, "renamed.example", ""),
		Steps: []resource.TestStep{
			{
				Config:           config("Lifecycle.Example.", "static"),
				ConfigPlanChecks: expectLocalZone(plancheck.ResourceActionCreate),
				Check: resource.ComposeAggregateTestCheckFunc(
					server.hasLocalZone(t, "lifecycle.example", "static"),
					localZoneStateHas("Lifecycle.Example.", "static"),
				),
			},
			{
				Config:           config("Lifecycle.Example.", "always_nxdomain"),
				ConfigPlanChecks: expectLocalZone(plancheck.ResourceActionUpdate),
				Check: resource.ComposeAggregateTestCheckFunc(
					server.hasLocalZone(t, "lifecycle.example", "always_nxdomain"),
					localZoneStateHas("Lifecycle.Example.", "always_nxdomain"),
				),
			},
			{
				Config:           config("lifecycle.example", "always_nxdomain"),
				ConfigPlanChecks: expectLocalZone(plancheck.ResourceActionNoop),
			},
			{
				Config:           config("renamed.example", "always_nxdomain"),
				ConfigPlanChecks: expectLocalZone(plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					server.hasLocalZone(t, "lifecycle.example", ""),
					server.hasLocalZone(t, "renamed.example", "always_nxdomain"),
				),
			},
		},
	})
}

func TestAccLocalZoneImport(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := server.config(localZoneConfig("Import.Example.", "transparent"))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasLocalZone(t, "import.example", ""),
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					server.sendLocalZone(t, http.MethodPost, "",
						map[string]any{"name": "import.example", "type": "transparent"}, http.StatusCreated)
				},
				Config:             config,
				ResourceName:       localZone,
				ImportState:        true,
				ImportStateId:      "import.example",
				ImportStatePersist: true,
			},
			{
				Config:           config,
				ConfigPlanChecks: expectLocalZone(plancheck.ResourceActionNoop),
				Check:            server.hasLocalZone(t, "import.example", "transparent"),
			},
			{
				ResourceName:  localZone,
				ImportState:   true,
				ImportStateId: "Import.Example.",
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					want := map[string]string{"%": "2", "name": "Import.Example.", "type": "transparent"}
					if len(states) != 1 || !maps.Equal(states[0].Attributes, want) {
						return fmt.Errorf("imported %v, not %v", states, want)
					}

					return nil
				},
			},
			{
				ResourceName:  localZone,
				ImportState:   true,
				ImportStateId: "../server-options",
				ExpectError:   regexp.MustCompile(`Invalid local zone name`),
			},
		},
	})
}

func TestAccLocalZoneChangedOutsideTerraform(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := server.config(localZoneConfig("drift.example", "static"))
	created := resource.ComposeAggregateTestCheckFunc(
		server.hasLocalZone(t, "drift.example", "static"),
		localZoneStateHas("drift.example", "static"),
	)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasLocalZone(t, "drift.example", ""),
		Steps: []resource.TestStep{
			{Config: config, Check: created},
			{
				PreConfig: func() {
					server.sendLocalZone(t, http.MethodPut, "/drift.example",
						map[string]any{"type": "deny"}, http.StatusOK)
				},
				Config:           config,
				ConfigPlanChecks: expectLocalZone(plancheck.ResourceActionUpdate),
				Check:            created,
			},
			{
				PreConfig: func() {
					server.sendLocalZone(t, http.MethodDelete, "/drift.example", nil, http.StatusNoContent)
				},
				Config:           config,
				ConfigPlanChecks: expectLocalZone(plancheck.ResourceActionCreate),
				Check:            created,
			},
		},
	})
}

func TestAccLocalZoneAlreadyExists(t *testing.T) {
	t.Parallel()

	server := newService(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		Steps: []resource.TestStep{{
			PreConfig: func() {
				server.sendLocalZone(t, http.MethodPost, "",
					map[string]any{"name": "taken.example", "type": "deny"}, http.StatusCreated)
			},
			Config: server.config(localZoneConfig("taken.example", "static")),
			ExpectError: regexp.MustCompile(
				`(?s)Local zone taken\.example not created.*name\s+= "taken\.example".*The\s+entry\s+is\s+already\s+declared\.`),
		}},
		CheckDestroy: server.hasLocalZone(t, "taken.example", "deny"),
	})
}

// A failed request must leave the state saying what the server has.
func TestAccLocalZoneServiceFailures(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := func(zoneType string) string {
		return server.config(localZoneConfig("failure.example", zoneType))
	}
	wrongToken := server
	wrongToken.token = "wrong-token"
	unchanged := server.hasLocalZone(t, "failure.example", "static")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasLocalZone(t, "failure.example", ""),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { server.failChanges(true) },
				Config:      config("static"),
				ExpectError: regexp.MustCompile(`Local zone failure\.example not created`),
			},
			{
				PreConfig: func() { server.failChanges(false) },
				Config:    config("static"),
				Check:     unchanged,
			},
			{
				Config:      wrongToken.config(localZoneConfig("failure.example", "static")),
				ExpectError: regexp.MustCompile(`Local zone failure\.example not read`),
			},
			{Config: config("static"), ConfigPlanChecks: expectLocalZone(plancheck.ResourceActionNoop)},
			{
				PreConfig:   func() { server.failChanges(true) },
				Config:      config("deny"),
				ExpectError: regexp.MustCompile(`Local zone failure\.example not updated`),
			},
			{
				Config:      config("static"),
				Destroy:     true,
				ExpectError: regexp.MustCompile(`Local zone failure\.example not deleted`),
			},
			{
				PreConfig: func() {
					if err := unchanged(nil); err != nil {
						t.Error(err)
					}

					server.failChanges(false)
				},
				Config:           config("deny"),
				ConfigPlanChecks: expectLocalZone(plancheck.ResourceActionUpdate),
				Check:            server.hasLocalZone(t, "failure.example", "deny"),
			},
		},
	})
}

// A type that another resource computes is unknown while planning.
func TestAccLocalZoneUnknownType(t *testing.T) {
	t.Parallel()

	server := newService(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasLocalZone(t, "unknown.example", ""),
		Steps: []resource.TestStep{{
			Config: server.config(`
resource "terraform_data" "type" {
  input = "refuse"
}

resource "unbound_local_zone" "test" {
  name = "unknown.example"
  type = terraform_data.type.output
}`),
			Check: server.hasLocalZone(t, "unknown.example", "refuse"),
		}},
	})
}

func TestAccLocalZoneRefusedWhenPlanning(t *testing.T) {
	t.Parallel()

	server := newService(t)

	tests := []struct {
		name   string
		config string
		error  string
	}{
		{name: "no type", config: `resource "unbound_local_zone" "test" { name = "a.example" }`, error: `"type" is required`},
		{name: "unknown type", config: localZoneConfig("a.example", "forward"), error: `(?s)Invalid local zone type.*static`},
		{name: "type in capitals", config: localZoneConfig("a.example", "Static"), error: `Invalid local zone type`},
		{name: "root zone", config: localZoneConfig(".", "static"), error: `Invalid domain name`},
		{name: "name too long", config: localZoneConfig(strings.Repeat("a.", 127)+"a", "static"), error: `Invalid domain name`},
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

// localZoneTypeValidators returns what checks the "type" argument of unbound_local_zone.
func localZoneTypeValidators(t *testing.T) []validator.String {
	t.Helper()

	for _, newResource := range provider.New("test")().Resources(t.Context()) {
		candidate := newResource()

		var metadata frameworkresource.MetadataResponse

		candidate.Metadata(t.Context(), frameworkresource.MetadataRequest{ProviderTypeName: "unbound"}, &metadata)

		if metadata.TypeName != "unbound_local_zone" {
			continue
		}

		var response frameworkresource.SchemaResponse

		candidate.Schema(t.Context(), frameworkresource.SchemaRequest{}, &response)

		attribute, ok := response.Schema.Attributes["type"].(schema.StringAttribute)
		require.True(t, ok)

		return attribute.Validators
	}

	t.Fatal("the provider has no unbound_local_zone resource")

	return nil
}

func TestLocalZoneTypesFollowSpecification(t *testing.T) {
	t.Parallel()

	document, err := openapi3.NewLoader().LoadFromFile("../testserver/openapi.yaml")
	require.NoError(t, err)

	enum := document.Components.Schemas["LocalZoneType"].Value.Enum
	specified := make([]string, 0, len(enum))

	for _, value := range enum {
		zoneType, ok := value.(string)
		require.True(t, ok)

		specified = append(specified, zoneType)
	}

	require.NotEmpty(t, specified)

	validators := localZoneTypeValidators(t)
	check := func(zoneType string) validator.StringResponse {
		var response validator.StringResponse

		for _, v := range validators {
			v.ValidateString(t.Context(), validator.StringRequest{ConfigValue: types.StringValue(zoneType)}, &response)
		}

		return response
	}

	for _, zoneType := range specified {
		assert.Empty(t, check(zoneType).Diagnostics, zoneType)
	}

	refused := check("not_a_type")
	require.Len(t, refused.Diagnostics, 1)

	_, list, found := strings.Cut(refused.Diagnostics[0].Detail(), "Use one of: ")
	require.True(t, found)
	assert.ElementsMatch(t, specified, strings.Split(strings.TrimSuffix(list, "."), ", "))
}

// The documented pair, applied as written: a local zone and a stub zone with the same name.
func TestAccLocalZoneExample(t *testing.T) {
	t.Parallel()

	example, err := os.ReadFile("../examples/resources/unbound_local_zone/resource.tf")
	require.NoError(t, err)

	server := newService(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			server.hasLocalZone(t, "ads.example.net", ""),
			server.hasLocalZone(t, "168.192.in-addr.arpa", ""),
			server.hasStubZone(t, "168.192.in-addr.arpa"),
		),
		Steps: []resource.TestStep{{
			Config: server.config(string(example)),
			Check: resource.ComposeAggregateTestCheckFunc(
				server.hasLocalZone(t, "ads.example.net", "always_nxdomain"),
				server.hasLocalZone(t, "168.192.in-addr.arpa", "nodefault"),
				server.hasStubZone(t, "168.192.in-addr.arpa", "192.0.2.53"),
			),
		}},
	})
}
