package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func volumeConfig(server string) string {
	return twoServers("debian-13") + `
resource "cloudxino_volume" "data" {
  name      = "data"
  size_gb   = 50
  server_id = ` + server + `
}
data "cloudxino_volume" "data" {
  name       = cloudxino_volume.data.name
  depends_on = [cloudxino_volume.data]
}`
}

func TestVolumeAttachMoveDetach(t *testing.T) {
	f := newFakeAPI(t)
	var volID string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:           volumeConfig("cloudxino_server.a.id"),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_volume.data", "size_gb", "50"),
					resource.TestCheckResourceAttr("cloudxino_volume.data", "status", "bound"),
					resource.TestCheckResourceAttr("cloudxino_volume.data", "region", "dhaka-1"),
					resource.TestCheckResourceAttrPair("cloudxino_volume.data", "server_id", "cloudxino_server.a", "id"),
					resource.TestCheckResourceAttrSet("cloudxino_volume.data", "device"),
					resource.TestCheckResourceAttrPair("data.cloudxino_volume.data", "id", "cloudxino_volume.data", "id"),
					sameAttr("cloudxino_volume.data", "id", &volID),
				),
			},
			{
				Config: volumeConfig("cloudxino_server.b.id"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("cloudxino_volume.data", plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair("cloudxino_volume.data", "server_id", "cloudxino_server.b", "id"),
					sameAttr("cloudxino_volume.data", "id", &volID),
				),
			},
			{
				Config:           volumeConfig("null"),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("cloudxino_volume.data", "server_id"),
					resource.TestCheckResourceAttr("cloudxino_volume.data", "status", "available"),
					sameAttr("cloudxino_volume.data", "id", &volID),
				),
			},
			{
				// attached again, then destroyed while attached: detached first
				Config: volumeConfig("cloudxino_server.a.id"),
			},
		},
	})
	if len(f.vols) != 0 {
		t.Fatalf("volumes left: %v", f.vols)
	}
}

func TestServerDailyBackups(t *testing.T) {
	newFakeAPI(t)
	cfg := func(extra string) string {
		return `
resource "cloudxino_server" "web" {
  name  = "web"
  image = "debian-13"
  size  = "s-1vcpu-1gb"
` + extra + `
}`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:           cfg(`  daily_backups = true`),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_server.web", "daily_backups", "true"),
					resource.TestCheckResourceAttr("cloudxino_server.web", "backup_keep_days", "7"),
				),
			},
			{
				Config:           cfg(`  daily_backups    = true` + "\n" + `  backup_keep_days = 14`),
				ConfigPlanChecks: noChanges,
				Check:            resource.TestCheckResourceAttr("cloudxino_server.web", "backup_keep_days", "14"),
			},
			{
				Config:           cfg(`  daily_backups = false`),
				ConfigPlanChecks: noChanges,
				Check:            resource.TestCheckResourceAttr("cloudxino_server.web", "daily_backups", "false"),
			},
			{
				// left out: no longer managed, nothing planned
				Config:           cfg(""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
		},
	})
}
