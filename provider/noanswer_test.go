package provider_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// The service makes the change, and the provider doesn't hear back.
func TestAccStubZoneLostAnswer(t *testing.T) {
	t.Parallel()

	server := newService(t)
	config := func(address string) string {
		return server.config(stubZoneConfig("lost.example", address))
	}
	mayBeMade := regexp.MustCompile(`may\s+still\s+have\s+been\s+made`)
	lose := func() { server.loseAnswers(true) }
	answer := func() { server.loseAnswers(false) }

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy:             server.hasStubZone(t, "lost.example"),
		Steps: []resource.TestStep{
			{
				PreConfig: lose, Config: config("192.0.2.53"),
				ExpectError: regexp.MustCompile(`If\s+the\s+entry\s+was\s+created,\s+import\s+it`),
			},
			{
				PreConfig: answer, Config: config("192.0.2.53"),
				ResourceName: stubZone, ImportState: true, ImportStateId: "lost.example", ImportStatePersist: true,
			},
			{Config: config("192.0.2.53"), ConfigPlanChecks: expect(plancheck.ResourceActionNoop)},
			{PreConfig: lose, Config: config("192.0.2.54"), ExpectError: mayBeMade},
			{
				PreConfig: answer, Config: config("192.0.2.54"),
				ConfigPlanChecks: expect(plancheck.ResourceActionNoop),
				Check:            server.hasStubZone(t, "lost.example", "192.0.2.54"),
			},
			{PreConfig: lose, Config: config("192.0.2.54"), Destroy: true, ExpectError: mayBeMade},
			{
				PreConfig: answer, Config: config("192.0.2.54"),
				PlanOnly: true, ExpectNonEmptyPlan: true,
			},
		},
	})
}
