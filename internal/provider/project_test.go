package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func TestProjectAndAPIKey(t *testing.T) {
	f := newFakeAPI(t)
	cfg := func(name string, isDefault bool, expires string) string {
		d := "false"
		if isDefault {
			d = "true"
		}
		return `
resource "cloudxino_project" "staging" {
  name        = "` + name + `"
  description = "test servers"
  is_default  = ` + d + `
}
resource "cloudxino_api_key" "ci" {
  name            = "ci"
  role            = "developer"
  expires_in_days = ` + expires + `
}`
	}
	var keyID string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:           cfg("Staging", false, "0"),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_project.staging", "is_default", "false"),
					resource.TestCheckResourceAttrSet("cloudxino_api_key.ci", "key"),
					resource.TestCheckResourceAttr("cloudxino_api_key.ci", "expires_at", ""),
					sameAttr("cloudxino_api_key.ci", "id", &keyID),
				),
			},
			{
				// rename, then take the default
				Config: cfg("QA", true, "0"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("cloudxino_project.staging", plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_project.staging", "name", "QA"),
					resource.TestCheckResourceAttr("cloudxino_project.staging", "is_default", "true"),
				),
			},
			{
				Config:      cfg("QA", false, "0"),
				ExpectError: regexp.MustCompile("Cannot unset the default project"),
			},
			{
				// a new expiry replaces the key
				Config: cfg("QA", true, "90"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("cloudxino_api_key.ci", plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.TestCheckResourceAttr("cloudxino_api_key.ci", "expires_at", "2027-03-02T00:00:00+00:00"),
			},
			{
				// hand the default back so the project can be destroyed
				PreConfig: func() {
					f.mu.Lock()
					defer f.mu.Unlock()
					for _, p := range f.projects {
						p["is_default"] = p["id"] == "p1"
					}
				},
				Config:           cfg("QA", false, "90"),
				ConfigPlanChecks: noChanges,
			},
		},
	})
	if len(f.apikeys) != 0 || len(f.projects) != 2 {
		t.Fatalf("left: %v %v", f.apikeys, f.projects)
	}
}
