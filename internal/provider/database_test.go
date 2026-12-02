package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func dbConfig(size, sources string) string {
	return `
resource "cloudxino_server" "web" {
  name  = "web"
  image = "debian-13"
  size  = "s-1vcpu-1gb"
}
resource "cloudxino_database" "shop" {
  name            = "shop"
  size            = "` + size + `"
  trusted_sources = ` + sources + `
}
resource "cloudxino_database_user" "report" {
  database_id = cloudxino_database.shop.id
  username    = "report"
  access      = "readonly"
}`
}

func TestDatabase(t *testing.T) {
	f := newFakeAPI(t)
	var id string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:           dbConfig("db-1", `[{ type = "vps", id = cloudxino_server.web.id }]`),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_database.shop", "engine", "mysql"),
					resource.TestCheckResourceAttr("cloudxino_database.shop", "plan", "single"),
					resource.TestCheckResourceAttr("cloudxino_database.shop", "status", "available"),
					resource.TestCheckResourceAttr("cloudxino_database.shop", "host", "10.0.0.9"),
					resource.TestCheckResourceAttrSet("cloudxino_database.shop", "password"),
					resource.TestCheckResourceAttr("cloudxino_database.shop", "trusted_sources.#", "1"),
					resource.TestCheckResourceAttrPair("cloudxino_database.shop", "trusted_sources.0.id", "cloudxino_server.web", "id"),
					resource.TestCheckResourceAttr("cloudxino_database_user.report", "password", "generated"),
					sameAttr("cloudxino_database.shop", "id", &id),
				),
			},
			{
				// resize and drop the trusted source in place
				Config: dbConfig("db-2", `[]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("cloudxino_database.shop", plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_database.shop", "size", "db-2"),
					resource.TestCheckResourceAttr("cloudxino_database.shop", "trusted_sources.#", "0"),
					sameAttr("cloudxino_database.shop", "id", &id),
				),
			},
		},
	})
	if len(f.dbs) != 0 || len(f.dbUsers) != 0 {
		t.Fatalf("left: %v %v", f.dbs, f.dbUsers)
	}
}

func TestBucketAndRegistry(t *testing.T) {
	f := newFakeAPI(t)
	cfg := func(public string) string {
		return `
resource "cloudxino_bucket" "assets" {
  name          = "acme-assets"
  public_access = ` + public + `
}
resource "cloudxino_container_registry" "hub" {
  name = "my-hub"
}`
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:           cfg("false"),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_bucket.assets", "endpoint", "https://s3.example.com/acme-assets"),
					resource.TestCheckResourceAttr("cloudxino_container_registry.hub", "endpoint", "registry.example.com/my-hub"),
					resource.TestCheckResourceAttr("cloudxino_container_registry.hub", "status", "active"),
				),
			},
			{
				Config:           cfg("true"),
				ConfigPlanChecks: noChanges,
				Check:            resource.TestCheckResourceAttr("cloudxino_bucket.assets", "public_access", "true"),
			},
			{ResourceName: "cloudxino_bucket.assets", ImportState: true, ImportStateVerify: true},
			{ResourceName: "cloudxino_container_registry.hub", ImportState: true, ImportStateVerify: true},
		},
	})
	if len(f.buckets) != 0 || len(f.regs) != 0 {
		t.Fatalf("left: %v %v", f.buckets, f.regs)
	}
}
