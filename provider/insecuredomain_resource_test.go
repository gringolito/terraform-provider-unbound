package provider_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const insecureDomain = "unbound_insecure_domain.test"

func insecureDomainConfig(name string) string {
	return fmt.Sprintf(`
resource "unbound_insecure_domain" "test" {
  name = %q
}`, name)
}

func expectInsecureDomain(action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(insecureDomain, action)},
	}
}

func (s service) sendInsecureDomain(t *testing.T, method, path string, body any, want int) {
	t.Helper()

	response, err := s.requestAPI(t.Context(), method, "/insecure-domains"+path, body)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != want {
		t.Fatalf("%s %s: %s", method, path, response.Status)
	}
}

// hasInsecureDomain checks that the server has the domain under this name, or that it doesn't.
func (s service) hasInsecureDomain(t *testing.T, name string, present bool) resource.TestCheckFunc {
	t.Helper()

	return func(*terraform.State) error {
		response, err := s.requestAPI(t.Context(), http.MethodGet, "/insecure-domains/"+name, nil)
		if err != nil {
			return err
		}

		defer func() { _ = response.Body.Close() }()

		if !present {
			if response.StatusCode != http.StatusNotFound {
				return fmt.Errorf("insecure domain %s is still there: %s", name, response.Status)
			}

			return nil
		}

		var domain struct{ Name string }
		if err := json.NewDecoder(response.Body).Decode(&domain); err != nil {
			return fmt.Errorf("insecure domain %s: %s: %w", name, response.Status, err)
		}

		if domain.Name != name {
			return fmt.Errorf("insecure domain %s: %s with name %q", name, response.Status, domain.Name)
		}

		return nil
	}
}

func TestAccInsecureDomain(t *testing.T) {
	t.Parallel()

	server := newService(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasInsecureDomain(t, "renamed.insecure.example", false),
		Steps: []resource.TestStep{
			{
				Config:           server.config(insecureDomainConfig("Lifecycle.Insecure.Example.")),
				ConfigPlanChecks: expectInsecureDomain(plancheck.ResourceActionCreate),
				Check: resource.ComposeAggregateTestCheckFunc(
					server.hasInsecureDomain(t, "lifecycle.insecure.example", true),
					resource.TestCheckResourceAttr(insecureDomain, "name", "Lifecycle.Insecure.Example."),
				),
			},
			{
				Config:           server.config(insecureDomainConfig("lifecycle.insecure.example")),
				ConfigPlanChecks: expectInsecureDomain(plancheck.ResourceActionNoop),
			},
			{
				Config:           server.config(insecureDomainConfig("renamed.insecure.example")),
				ConfigPlanChecks: expectInsecureDomain(plancheck.ResourceActionReplace),
				Check: resource.ComposeAggregateTestCheckFunc(
					server.hasInsecureDomain(t, "lifecycle.insecure.example", false),
					server.hasInsecureDomain(t, "renamed.insecure.example", true),
				),
			},
		},
	})
}

func TestAccInsecureDomainImport(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := server.config(insecureDomainConfig("Import.Insecure.Example."))

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasInsecureDomain(t, "import.insecure.example", false),
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					server.sendInsecureDomain(t, http.MethodPost, "",
						map[string]any{"name": "import.insecure.example"}, http.StatusCreated)
				},
				Config:             config,
				ResourceName:       insecureDomain,
				ImportState:        true,
				ImportStateId:      "import.insecure.example",
				ImportStatePersist: true,
			},
			{
				Config:           config,
				ConfigPlanChecks: expectInsecureDomain(plancheck.ResourceActionNoop),
				Check:            server.hasInsecureDomain(t, "import.insecure.example", true),
			},
			{
				ResourceName:  insecureDomain,
				ImportState:   true,
				ImportStateId: "Import.Insecure.Example.",
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					want := map[string]string{"%": "1", "name": "Import.Insecure.Example."}
					if len(states) != 1 || !maps.Equal(states[0].Attributes, want) {
						return fmt.Errorf("imported %v, not %v", states, want)
					}

					return nil
				},
			},
			{
				ResourceName:  insecureDomain,
				ImportState:   true,
				ImportStateId: "../server-options",
				ExpectError:   regexp.MustCompile(`Invalid insecure domain name`),
			},
		},
	})
}

func TestAccInsecureDomainDeletedOutsideTerraform(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := server.config(insecureDomainConfig("drift.insecure.example"))
	created := server.hasInsecureDomain(t, "drift.insecure.example", true)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasInsecureDomain(t, "drift.insecure.example", false),
		Steps: []resource.TestStep{
			{Config: config, Check: created},
			{
				PreConfig: func() {
					server.sendInsecureDomain(t, http.MethodDelete, "/drift.insecure.example", nil, http.StatusNoContent)
				},
				Config:           config,
				ConfigPlanChecks: expectInsecureDomain(plancheck.ResourceActionCreate),
				Check:            created,
			},
		},
	})
}

func TestAccInsecureDomainAlreadyExists(t *testing.T) {
	t.Parallel()

	server := newService(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		Steps: []resource.TestStep{{
			PreConfig: func() {
				server.sendInsecureDomain(t, http.MethodPost, "",
					map[string]any{"name": "taken.insecure.example"}, http.StatusCreated)
			},
			Config: server.config(insecureDomainConfig("taken.insecure.example")),
			// Terraform wraps the detail, which may break the message between any two words.
			ExpectError: regexp.MustCompile(`(?s)Insecure domain taken\.insecure\.example not created.*` +
				`name\s+= "taken\.insecure\.example".*The\s+entry\s+is\s+already\s+declared\.`),
		}},
		CheckDestroy: server.hasInsecureDomain(t, "taken.insecure.example", true),
	})
}

func TestAccInsecureDomainRefusedWhenPlanning(t *testing.T) {
	t.Parallel()

	server := newService(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		Steps: []resource.TestStep{{
			Config:      server.config(insecureDomainConfig(".")),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`Invalid domain name`),
		}},
	})
}

// A failed request must leave the state saying what the server has.
func TestAccInsecureDomainServiceFailures(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := server.config(insecureDomainConfig("failure.insecure.example"))
	wrongToken := server
	wrongToken.token = "wrong-token"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasInsecureDomain(t, "failure.insecure.example", false),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { server.failChanges(true) },
				Config:      config,
				ExpectError: regexp.MustCompile(`Insecure domain failure\.insecure\.example not created`),
			},
			{
				PreConfig:        func() { server.failChanges(false) },
				Config:           config,
				ConfigPlanChecks: expectInsecureDomain(plancheck.ResourceActionCreate),
			},
			{
				Config:      wrongToken.config(insecureDomainConfig("failure.insecure.example")),
				ExpectError: regexp.MustCompile(`Insecure domain failure\.insecure\.example not read`),
			},
			{
				PreConfig:   func() { server.failChanges(true) },
				Config:      config,
				Destroy:     true,
				ExpectError: regexp.MustCompile(`Insecure domain failure\.insecure\.example not deleted`),
			},
			{
				PreConfig:        func() { server.failChanges(false) },
				Config:           config,
				ConfigPlanChecks: expectInsecureDomain(plancheck.ResourceActionNoop),
				Check:            server.hasInsecureDomain(t, "failure.insecure.example", true),
			},
		},
	})
}
