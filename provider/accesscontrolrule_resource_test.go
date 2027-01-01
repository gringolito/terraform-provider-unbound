package provider_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"regexp"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gringolito/terraform-provider-unbound/provider"
)

const accessControlRule = "unbound_access_control_rule.test"

func ruleConfig(network, action string) string {
	return fmt.Sprintf(`
resource "unbound_access_control_rule" "test" {
  network = %q
  action  = %q
}`, network, action)
}

func expectRule(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(accessControlRule, action)},
	}
}

func ruleStateHas(network, action string) resource.TestCheckFunc {
	return resource.ComposeAggregateTestCheckFunc(
		resource.TestCheckResourceAttr(accessControlRule, "network", network),
		resource.TestCheckResourceAttr(accessControlRule, "action", action),
	)
}

func (s service) sendRule(t *testing.T, method, path string, body any, want int) {
	t.Helper()

	response, err := s.requestAPI(t.Context(), method, "/access-control-rules"+path, body)
	require.NoError(t, err)

	defer func() { _ = response.Body.Close() }()

	require.Equal(t, want, response.StatusCode, "%s %s", method, path)
}

// hasRule checks that the server has this action for the network, or no rule for it when the action
// is empty. The network is written as the server writes it.
func (s service) hasRule(t *testing.T, network, action string) resource.TestCheckFunc {
	t.Helper()

	return func(*terraform.State) error {
		response, err := s.requestAPI(t.Context(), http.MethodGet, "/access-control-rules/"+network, nil)
		if err != nil {
			return err
		}

		defer func() { _ = response.Body.Close() }()

		if action == "" {
			if response.StatusCode != http.StatusNotFound {
				return fmt.Errorf("rule for %s is still there: %s", network, response.Status)
			}

			return nil
		}

		var rule struct{ Network, Action string }
		if err := json.NewDecoder(response.Body).Decode(&rule); err != nil {
			return fmt.Errorf("rule for %s: %s: %w", network, response.Status, err)
		}

		if rule.Network != network || rule.Action != action {
			return fmt.Errorf("rule for %s: the server has %q with %q, not %q", network, rule.Network, rule.Action, action)
		}

		return nil
	}
}

func TestAccAccessControlRule(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		written          string
		canonical        string
		respelled        string
		other            string
		otherOnTheServer string
	}{
		{
			name: "IPv4 network with host bits", written: "10.1.2.3/8", canonical: "10.0.0.0/8",
			respelled: "10.0.0.0/8", other: "10.0.0.0/16", otherOnTheServer: "10.0.0.0/16",
		},
		{
			name: "IPv4 host without a prefix length", written: "192.0.2.1", canonical: "192.0.2.1/32",
			respelled: "192.0.2.1/32", other: "192.0.2.2", otherOnTheServer: "192.0.2.2/32",
		},
		{
			name: "IPv6 network not in its shortest form", written: "2001:DB8:0:0::1/32", canonical: "2001:db8::/32",
			respelled: "2001:db8::/32", other: "2001:db8::/48", otherOnTheServer: "2001:db8::/48",
		},
		{
			name: "IPv6 host without a prefix length", written: "2001:DB8::1", canonical: "2001:db8::1/128",
			respelled: "2001:db8:0::1/128", other: "::/0", otherOnTheServer: "::/0",
		},
		{
			// The API's network pattern refuses "::2:3:4:5:6:7:8", so the provider sends it in another form.
			name: "IPv6 spelling the API refuses", written: "::2:3:4:5:6:7:8", canonical: "0:2:3:4:5:6:7:8/128",
			respelled: "0:2:3:4:5:6:7:8", other: "::ffff:192.0.2.9/120", otherOnTheServer: "::ffff:192.0.2.0/120",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := newService(t)
			config := func(network, action string) string { return server.config(ruleConfig(network, action)) }

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories,
				CheckDestroy:             server.hasRule(t, test.otherOnTheServer, ""),
				Steps: []resource.TestStep{
					{
						Config:           config(test.written, "allow"),
						ConfigPlanChecks: expectRule(plancheck.ResourceActionCreate),
						Check: resource.ComposeAggregateTestCheckFunc(
							server.hasRule(t, test.canonical, "allow"),
							ruleStateHas(test.written, "allow"),
						),
					},
					{
						Config:           config(test.written, "refuse_non_local"),
						ConfigPlanChecks: expectRule(plancheck.ResourceActionUpdate),
						Check: resource.ComposeAggregateTestCheckFunc(
							server.hasRule(t, test.canonical, "refuse_non_local"),
							ruleStateHas(test.written, "refuse_non_local"),
						),
					},
					{
						Config:           config(test.respelled, "refuse_non_local"),
						ConfigPlanChecks: expectRule(plancheck.ResourceActionNoop),
					},
					{
						Config:           config(test.other, "deny"),
						ConfigPlanChecks: expectRule(plancheck.ResourceActionReplace),
						Check: resource.ComposeAggregateTestCheckFunc(
							server.hasRule(t, test.canonical, ""),
							server.hasRule(t, test.otherOnTheServer, "deny"),
						),
					},
				},
			})
		})
	}
}

func TestAccAccessControlRuleImport(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		onServer   string
		importedAs string
		configured string
	}{
		{name: "IPv4", onServer: "172.16.0.0/12", importedAs: "172.16.0.0/12", configured: "172.20.0.1/12"},
		{name: "IPv4 host", onServer: "192.0.2.7/32", importedAs: "192.0.2.7", configured: "192.0.2.7/32"},
		{name: "IPv6", onServer: "fd00::/8", importedAs: "FD00:0::1/8", configured: "fd00::/8"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := newService(t)
			config := server.config(ruleConfig(test.configured, "allow_snoop"))

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories,
				CheckDestroy:             server.hasRule(t, test.onServer, ""),
				Steps: []resource.TestStep{
					{
						PreConfig: func() {
							server.sendRule(t, http.MethodPost, "",
								map[string]any{"network": test.onServer, "action": "allow_snoop"}, http.StatusCreated)
						},
						Config:             config,
						ResourceName:       accessControlRule,
						ImportState:        true,
						ImportStateId:      test.importedAs,
						ImportStatePersist: true,
					},
					{
						Config:           config,
						ConfigPlanChecks: expectRule(plancheck.ResourceActionNoop),
						Check:            server.hasRule(t, test.onServer, "allow_snoop"),
					},
					{
						ResourceName:  accessControlRule,
						ImportState:   true,
						ImportStateId: test.importedAs,
						ImportStateCheck: func(states []*terraform.InstanceState) error {
							want := map[string]string{"%": "2", "network": test.importedAs, "action": "allow_snoop"}
							if len(states) != 1 || !maps.Equal(states[0].Attributes, want) {
								return fmt.Errorf("imported %v, not %v", states, want)
							}

							return nil
						},
					},
					{
						ResourceName:  accessControlRule,
						ImportState:   true,
						ImportStateId: "../server-options",
						ExpectError:   regexp.MustCompile(`Invalid network`),
					},
				},
			})
		})
	}
}

func TestAccAccessControlRuleChangedOutsideTerraform(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		network string
	}{
		{name: "IPv4", network: "198.51.100.0/24"},
		{name: "IPv6", network: "2001:db8:1::/64"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			server := newService(t)
			config := server.config(ruleConfig(test.network, "allow"))
			created := resource.ComposeAggregateTestCheckFunc(
				server.hasRule(t, test.network, "allow"),
				ruleStateHas(test.network, "allow"),
			)

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories,
				CheckDestroy:             server.hasRule(t, test.network, ""),
				Steps: []resource.TestStep{
					{Config: config, Check: created},
					{
						PreConfig: func() {
							server.sendRule(t, http.MethodPut, "/"+test.network,
								map[string]any{"action": "deny"}, http.StatusOK)
						},
						Config:           config,
						ConfigPlanChecks: expectRule(plancheck.ResourceActionUpdate),
						Check:            created,
					},
					{
						PreConfig: func() {
							server.sendRule(t, http.MethodDelete, "/"+test.network, nil, http.StatusNoContent)
						},
						Config:           config,
						ConfigPlanChecks: expectRule(plancheck.ResourceActionCreate),
						Check:            created,
					},
				},
			})
		})
	}
}

func TestAccAccessControlRuleAlreadyExists(t *testing.T) {
	t.Parallel()

	server := newService(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		Steps: []resource.TestStep{{
			PreConfig: func() {
				server.sendRule(t, http.MethodPost, "",
					map[string]any{"network": "203.0.113.0/24", "action": "deny"}, http.StatusCreated)
			},
			Config: server.config(ruleConfig("203.0.113.9/24", "allow")),
			ExpectError: regexp.MustCompile(
				`(?s)Access control rule 203\.0\.113\.0/24 not created.*network\s+= "203\.0\.113\.9/24".*already\s+declared\.`),
		}},
		CheckDestroy: server.hasRule(t, "203.0.113.0/24", "deny"),
	})
}

func TestAccAccessControlRuleRefusedWhenPlanning(t *testing.T) {
	t.Parallel()

	server := newService(t)

	tests := []struct {
		name   string
		config string
		error  string
	}{
		{name: "no network", config: `resource "unbound_access_control_rule" "test" { action = "allow" }`, error: `"network" is required`},
		{name: "no action", config: `resource "unbound_access_control_rule" "test" { network = "10.0.0.0/8" }`, error: `"action" is required`},
		{name: "empty network", config: ruleConfig("", "allow"), error: `Invalid network`},
		{name: "host name", config: ruleConfig("resolver.example/24", "allow"), error: `Invalid network`},
		{name: "address with a port", config: ruleConfig("192.0.2.1:53", "allow"), error: `Invalid network`},
		{name: "IPv4 prefix too long", config: ruleConfig("10.0.0.0/33", "allow"), error: `Invalid network`},
		{name: "IPv6 prefix too long", config: ruleConfig("2001:db8::/129", "allow"), error: `Invalid network`},
		{name: "prefix with a leading zero", config: ruleConfig("10.0.0.0/08", "allow"), error: `Invalid network`},
		{name: "no prefix after the slash", config: ruleConfig("10.0.0.0/", "allow"), error: `Invalid network`},
		{name: "netmask", config: ruleConfig("10.0.0.0/255.0.0.0", "allow"), error: `Invalid network`},
		{name: "zone identifier", config: ruleConfig("fe80::1%eth0", "allow"), error: `Invalid network`},
		{name: "zone identifier with a prefix", config: ruleConfig("fe80::%eth0/64", "allow"), error: `Invalid network`},
		{name: "unknown action", config: ruleConfig("10.0.0.0/8", "accept"), error: `Invalid action`},
		{name: "action in capitals", config: ruleConfig("10.0.0.0/8", "Allow"), error: `Invalid action`},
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

// A failed request must leave the state saying what the server has.
func TestAccAccessControlRuleServiceFailures(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := func(action string) string { return server.config(ruleConfig("192.168.5.0/24", action)) }
	wrongToken := server
	wrongToken.token = "wrong-token"
	unchanged := server.hasRule(t, "192.168.5.0/24", "allow")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasRule(t, "192.168.5.0/24", ""),
		Steps: []resource.TestStep{
			{Config: config("allow"), Check: unchanged},
			{
				Config:      wrongToken.config(ruleConfig("192.168.5.0/24", "allow")),
				ExpectError: regexp.MustCompile(`Access\s+control\s+rule\s+192\.168\.5\.0/24\s+not\s+read`),
			},
			{Config: config("allow"), ConfigPlanChecks: expectRule(plancheck.ResourceActionNoop)},
			{
				PreConfig:   func() { server.failChanges(true) },
				Config:      config("deny"),
				ExpectError: regexp.MustCompile(`Access\s+control\s+rule\s+192\.168\.5\.0/24\s+not\s+updated`),
			},
			{
				Config:      config("allow"),
				Destroy:     true,
				ExpectError: regexp.MustCompile(`Access\s+control\s+rule\s+192\.168\.5\.0/24\s+not\s+deleted`),
			},
			{
				PreConfig: func() {
					if err := unchanged(nil); err != nil {
						t.Error(err)
					}

					server.failChanges(false)
				},
				Config:           config("deny"),
				ConfigPlanChecks: expectRule(plancheck.ResourceActionUpdate),
				Check:            server.hasRule(t, "192.168.5.0/24", "deny"),
			},
		},
	})
}

// A network that is only known after apply must pass validation and planning.
func TestAccAccessControlRuleUnknownValues(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := func(network string) string {
		return server.config(fmt.Sprintf(`
resource "terraform_data" "rule" {
  input = { network = %q, action = "allow" }
}

resource "unbound_access_control_rule" "test" {
  network = terraform_data.rule.output.network
  action  = terraform_data.rule.output.action
}`, network))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasRule(t, "192.168.1.0/24", ""),
		Steps: []resource.TestStep{
			{Config: config("192.168.0.0/24"), Check: server.hasRule(t, "192.168.0.0/24", "allow")},
			{
				Config: config("192.168.1.0/24"),
				Check: resource.ComposeAggregateTestCheckFunc(
					server.hasRule(t, "192.168.0.0/24", ""),
					server.hasRule(t, "192.168.1.0/24", "allow"),
				),
			},
		},
	})
}

func TestAccessControlActionsMatchTheSpecification(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile("../testserver/openapi.yaml")
	require.NoError(t, err)

	document, err := openapi3.NewLoader().LoadFromData(data)
	require.NoError(t, err)

	enum := document.Components.Schemas["AccessControlAction"].Value.Enum
	specified := make([]string, 0, len(enum))

	for _, value := range enum {
		action, ok := value.(string)
		require.True(t, ok)

		specified = append(specified, action)
	}

	assert.ElementsMatch(t, specified, provider.AccessControlActions)
}
