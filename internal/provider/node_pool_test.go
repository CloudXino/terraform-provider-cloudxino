package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func poolConfig(pool string) string {
	return `
resource "cloudxino_kubernetes_cluster" "k" {
  name       = "prod"
  node_size  = "k8s-2vcpu-4gb"
  node_count = 2
}
resource "cloudxino_kubernetes_node_pool" "batch" {
  cluster_id = cloudxino_kubernetes_cluster.k.id
  name       = "batch"
  node_size  = "k8s-4vcpu-8gb"
` + pool + `
}`
}

func TestKubernetesNodePool(t *testing.T) {
	f := newFakeAPI(t)
	var id string
	update := resource.ConfigPlanChecks{
		PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("cloudxino_kubernetes_node_pool.batch", plancheck.ResourceActionUpdate)},
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: poolConfig(`
  node_count = 1
  labels     = { workload = "batch" }
  taints     = [{ key = "dedicated", value = "batch", effect = "NoSchedule" }]`),
				ConfigPlanChecks: noChanges,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_kubernetes_node_pool.batch", "status", "active"),
					resource.TestCheckResourceAttr("cloudxino_kubernetes_node_pool.batch", "node_count", "1"),
					resource.TestCheckResourceAttr("cloudxino_kubernetes_node_pool.batch", "labels.workload", "batch"),
					resource.TestCheckResourceAttr("cloudxino_kubernetes_node_pool.batch", "taints.0.effect", "NoSchedule"),
					sameAttr("cloudxino_kubernetes_node_pool.batch", "id", &id),
				),
			},
			{
				// scale in place, drop the taint
				Config: poolConfig(`
  node_count = 3
  labels     = { workload = "batch" }`),
				ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_kubernetes_node_pool.batch", "node_count", "3"),
					resource.TestCheckNoResourceAttr("cloudxino_kubernetes_node_pool.batch", "taints"),
					sameAttr("cloudxino_kubernetes_node_pool.batch", "id", &id),
				),
			},
			{
				// autoscale; the autoscaler then moves the count and Terraform leaves it alone
				Config: poolConfig(`
  node_count    = 3
  autoscale_min = 2
  autoscale_max = 6`),
				ConfigPlanChecks: update,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("cloudxino_kubernetes_node_pool.batch", "autoscale_max", "6"),
					func(*terraform.State) error {
						f.mu.Lock()
						defer f.mu.Unlock()
						f.pools[id]["count"] = 5.0
						return nil
					},
				),
			},
			{
				Config: poolConfig(`
  node_count    = 3
  autoscale_min = 2
  autoscale_max = 6`),
				ConfigPlanChecks: noChanges,
			},
			{
				ResourceName: "cloudxino_kubernetes_node_pool.batch", ImportState: true, ImportStateVerify: true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources["cloudxino_kubernetes_node_pool.batch"].Primary.Attributes["cluster_id"] + "/" + id, nil
				},
				ImportStateVerifyIgnore: []string{"node_count"},
			},
		},
	})
	if len(f.pools) != 0 {
		t.Fatalf("pools left: %v", f.pools)
	}
}
