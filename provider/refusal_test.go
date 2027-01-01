package provider_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccStubZoneRejectedByUnbound(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := func(address string) string {
		return server.config(stubZoneConfig("rejected.example", address))
	}
	// Longer than the width Terraform wraps a diagnostic to, to check that it arrives as one line.
	const output = `/etc/unbound/unbound-manager.d/stub-zones.conf:3: error: stub-zone "rejected.example" ` +
		`has a server that Unbound can't use`

	// The spaces are literal, so that a wrapped line doesn't match.
	reason := regexp.MustCompile(`Unbound's\s+message:\s+` + regexp.QuoteMeta(output))
	reject := func() { server.rejectChanges([]string{output}) }
	accept := func() { server.rejectChanges(nil) }
	unchanged := server.hasStubZone(t, "rejected.example", "192.0.2.53")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasStubZone(t, "rejected.example"),
		Steps: []resource.TestStep{
			{PreConfig: reject, Config: config("192.0.2.53"), ExpectError: reason},
			{
				PreConfig:        accept,
				Config:           config("192.0.2.53"),
				ConfigPlanChecks: expect(plancheck.ResourceActionCreate),
				Check:            unchanged,
			},
			{PreConfig: reject, Config: config("192.0.2.54"), ExpectError: reason},
			{Config: config("192.0.2.53"), Destroy: true, ExpectError: reason},
			{
				PreConfig: func() {
					if err := unchanged(nil); err != nil {
						t.Error(err)
					}

					accept()
				},
				Config:           config("192.0.2.53"),
				ConfigPlanChecks: expect(plancheck.ResourceActionNoop),
			},
		},
	})
}

// The acceptance steps above refresh before planning, which would repair a state that a refused
// change had got wrong, so this reads the state file.
func TestAccRefusedChangeKeepsState(t *testing.T) {
	t.Parallel()

	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests run when TF_ACC is set")
	}

	server := newService(t)
	config := func(address string) string {
		return server.cliConfig(stubZoneConfig("state.example", address))
	}
	w := newWorkspace(t, buildProvider(t), config("192.0.2.53"), "UNBOUND_TOKEN="+server.token)
	apply := func(address string) error {
		t.Helper()

		require.NoError(t, os.WriteFile(filepath.Join(w.dir, "main.tf"), []byte(config(address)), 0o600))
		_, err := w.terraform(t, "apply", "-auto-approve")

		return err
	}

	server.rejectChanges([]string{"error: refused"})
	require.Error(t, apply("192.0.2.53"))
	assert.NotContains(t, w.read(t, "terraform.tfstate"), "state.example", "after a refused create")

	server.rejectChanges(nil)
	require.NoError(t, apply("192.0.2.53"))

	server.rejectChanges([]string{"error: refused"})
	require.Error(t, apply("192.0.2.54"))

	state := w.read(t, "terraform.tfstate")
	assert.Contains(t, state, "192.0.2.53", "after a refused update")
	assert.NotContains(t, state, "192.0.2.54", "after a refused update")
}

func TestAccStubZoneDeclaredElsewhere(t *testing.T) {
	t.Parallel()

	server := newService(t)
	server.declareStubZone("elsewhere.example", "/etc/unbound/unbound.conf.d/corp.conf")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasStubZone(t, "elsewhere.example"),
		Steps: []resource.TestStep{{
			Config:      server.config(stubZoneConfig("elsewhere.example", "192.0.2.53")),
			ExpectError: regexp.MustCompile(`File:\s+/etc/unbound/unbound\.conf\.d/corp\.conf`),
		}},
	})
}

func TestAccStubZoneReadOnlyToken(t *testing.T) {
	t.Parallel()

	server := newService(t)
	reader := server
	reader.token = server.readOnlyToken
	config := func(s service, address string) string {
		return s.config(stubZoneConfig("readonly.example", address))
	}
	missingScope := regexp.MustCompile(`Missing\s+scope:\s+unbound:write`)
	unchanged := server.hasStubZone(t, "readonly.example", "192.0.2.53")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasStubZone(t, "readonly.example"),
		Steps: []resource.TestStep{
			{Config: config(reader, "192.0.2.53"), PlanOnly: true, ExpectNonEmptyPlan: true},
			{Config: config(reader, "192.0.2.53"), ExpectError: missingScope},
			{Config: config(server, "192.0.2.53"), Check: unchanged},
			{Config: config(reader, "192.0.2.53"), PlanOnly: true},
			{Config: config(reader, "192.0.2.54"), PlanOnly: true, ExpectNonEmptyPlan: true},
			{Config: config(reader, "192.0.2.54"), ExpectError: missingScope},
			{Config: config(reader, "192.0.2.53"), Destroy: true, ExpectError: missingScope},
			{Config: config(server, "192.0.2.53"), ConfigPlanChecks: expect(plancheck.ResourceActionNoop)},
		},
	})
}
