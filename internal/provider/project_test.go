package provider

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func TestProject(t *testing.T) {
	f := newFakeAPI(t)
	cfg := func(name string, isDefault string) string {
		return `
resource "cloudxino_project" "staging" {
  name        = "` + name + `"
  description = "test servers"
  is_default  = ` + isDefault + `
}`
	}
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:           cfg("Staging", "false"),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_project.staging", "is_default", "false"),
					resource.TestCheckResourceAttr("cloudxino_project.staging", "description", "test servers"),
					sameAttr("cloudxino_project.staging", "id", &id),
				),
			},
			{
				// rename, then take the default
				Config: cfg("QA", "true"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("cloudxino_project.staging", plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_project.staging", "name", "QA"),
					resource.TestCheckResourceAttr("cloudxino_project.staging", "is_default", "true"),
					sameAttr("cloudxino_project.staging", "id", &id),
				),
			},
			{
				Config:      cfg("QA", "false"),
				ExpectError: regexp.MustCompile("Cannot unset the default project"),
			},
			{ResourceName: "cloudxino_project.staging", ImportState: true, ImportStateVerify: true},
			{
				// hand the default back (as another project taking it would) so this one can be destroyed
				PreConfig: func() {
					f.mu.Lock()
					defer f.mu.Unlock()
					for _, p := range f.projects {
						p["is_default"] = p["id"] == "p1"
					}
				},
				Config:           cfg("QA", "false"),
				ConfigPlanChecks: noChanges,
			},
		},
	})
	if len(f.projects) != 2 {
		t.Fatalf("left: %v", f.projects)
	}
}
