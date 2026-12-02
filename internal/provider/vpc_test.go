package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func vpcConfig(name, serverVPC, extra string) string {
	return `
resource "cloudxino_vpc" "a" {
  name     = "` + name + `"
  ip_range = "10.20.0.0/24"
` + extra + `
}
resource "cloudxino_vpc" "b" {
  name = "b"
}
resource "cloudxino_server" "web" {
  name   = "web"
  image  = "debian-13"
  size   = "s-1vcpu-1gb"
  vpc_id = ` + serverVPC + `
}
data "cloudxino_vpc" "a" {
  name       = cloudxino_vpc.a.name
  depends_on = [cloudxino_server.web]
}`
}

func TestVPCLifecycle(t *testing.T) {
	f := newFakeAPI(t)
	var srvID string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config:           vpcConfig("a", "cloudxino_vpc.a.id", ""),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_vpc.a", "region", "dhaka-1"),
					resource.TestCheckResourceAttr("cloudxino_vpc.a", "ip_range", "10.20.0.0/24"),
					resource.TestCheckResourceAttr("cloudxino_vpc.a", "firewall_allow", "true"),
					resource.TestCheckResourceAttr("cloudxino_vpc.b", "ip_range", "10.10.0.0/20"),
					resource.TestCheckResourceAttrPair("cloudxino_server.web", "vpc_id", "cloudxino_vpc.a", "id"),
					resource.TestCheckResourceAttrSet("cloudxino_server.web", "vpc_ip"),
					resource.TestCheckResourceAttr("data.cloudxino_vpc.a", "members.#", "1"),
					resource.TestCheckResourceAttrPair("data.cloudxino_vpc.a", "members.0.private_ip", "cloudxino_server.web", "vpc_ip"),
					sameAttr("cloudxino_server.web", "id", &srvID),
				),
			},
			{
				// rename, firewall_allow and description in place; the server moves to b without being replaced
				Config: vpcConfig("renamed", "cloudxino_vpc.b.id", `  firewall_allow = false
  description    = "db"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("cloudxino_vpc.a", plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction("cloudxino_server.web", plancheck.ResourceActionUpdate),
					},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_vpc.a", "name", "renamed"),
					resource.TestCheckResourceAttr("cloudxino_vpc.a", "firewall_allow", "false"),
					resource.TestCheckResourceAttr("cloudxino_vpc.a", "description", "db"),
					resource.TestCheckResourceAttrPair("cloudxino_server.web", "vpc_id", "cloudxino_vpc.b", "id"),
					resource.TestCheckResourceAttr("data.cloudxino_vpc.a", "members.#", "0"),
					sameAttr("cloudxino_server.web", "id", &srvID),
				),
			},
			{
				// leave the VPC; the description is cleared
				Config:           vpcConfig("renamed", "null", ""),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckNoResourceAttr("cloudxino_server.web", "vpc_id"),
					resource.TestCheckResourceAttr("cloudxino_server.web", "vpc_ip", ""),
					resource.TestCheckNoResourceAttr("cloudxino_vpc.a", "description"),
					resource.TestCheckResourceAttr("cloudxino_vpc.a", "firewall_allow", "true"),
					sameAttr("cloudxino_server.web", "id", &srvID),
				),
			},
			{
				ResourceName:      "cloudxino_vpc.b",
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
	if len(f.vpcs) != 0 {
		t.Fatalf("VPCs left: %v", f.vpcs)
	}
}
