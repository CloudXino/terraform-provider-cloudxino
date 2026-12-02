package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cloudxino/cloudxino-go"
)

// --- cloudxino_kubernetes_node_pool --------------------------------------------------------------

type nodePoolResource struct{ resourceBase }

type nodePoolTaint struct {
	Key    types.String `tfsdk:"key"`
	Value  types.String `tfsdk:"value"`
	Effect types.String `tfsdk:"effect"`
}

type nodePoolModel struct {
	ID           types.String    `tfsdk:"id"`
	ClusterID    types.String    `tfsdk:"cluster_id"`
	Name         types.String    `tfsdk:"name"`
	NodeSize     types.String    `tfsdk:"node_size"`
	NodeCount    types.Int64     `tfsdk:"node_count"`
	AutoscaleMin types.Int64     `tfsdk:"autoscale_min"`
	AutoscaleMax types.Int64     `tfsdk:"autoscale_max"`
	Labels       types.Map       `tfsdk:"labels"`
	Taints       []nodePoolTaint `tfsdk:"taints"`
	Status       types.String    `tfsdk:"status"`
}

func newNodePoolResource() resource.Resource { return &nodePoolResource{} }

var (
	_ resource.ResourceWithConfigure   = (*nodePoolResource)(nil)
	_ resource.ResourceWithImportState = (*nodePoolResource)(nil)
)

func (r *nodePoolResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_node_pool"
}

func (r *nodePoolResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "An extra node pool in a `cloudxino_kubernetes_cluster`: workers of one size, with optional " +
			"autoscaling, labels and taints. The cluster's own `default` pool is managed by the cluster resource " +
			"(`node_size`, `node_count`), not by this one.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"cluster_id": schema.StringAttribute{Required: true, PlanModifiers: replace},
			"name": schema.StringAttribute{
				Required: true, PlanModifiers: replace,
				Description: "Lowercase letters, digits and `-`; unique in the cluster.",
			},
			"node_size": schema.StringAttribute{Required: true, PlanModifiers: replace, Description: "Worker size slug, e.g. `k8s-2vcpu-4gb`."},
			"node_count": schema.Int64Attribute{
				Optional: true, Computed: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				Description: "Nodes (default 2). Changed in place. With autoscaling this is only the starting count: " +
					"the autoscaler moves it between `autoscale_min` and `autoscale_max`, and Terraform leaves that alone.",
			},
			"autoscale_min": schema.Int64Attribute{Optional: true, Description: "Turn on autoscaling: keep at least this many nodes. Needs `autoscale_max`."},
			"autoscale_max": schema.Int64Attribute{Optional: true, Description: "and at most this many."},
			"labels":        schema.MapAttribute{Optional: true, ElementType: types.StringType, Description: "Kubernetes labels on every node of the pool."},
			"taints": schema.ListNestedAttribute{
				Optional:    true,
				Description: "Taints that keep pods off the pool's nodes unless they tolerate them.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"key":   schema.StringAttribute{Required: true},
					"value": schema.StringAttribute{Optional: true},
					"effect": schema.StringAttribute{
						Required:   true,
						Validators: []validator.String{oneOf("NoSchedule", "PreferNoSchedule", "NoExecute")},
					},
				}},
			},
			"status": schema.StringAttribute{Computed: true},
		},
	}
}

func (m *nodePoolModel) autoscaling(diags *diag.Diagnostics) *cloudxino.NodePoolAutoscaling {
	if m.AutoscaleMin.IsNull() && m.AutoscaleMax.IsNull() {
		return &cloudxino.NodePoolAutoscaling{Enabled: false}
	}
	if m.AutoscaleMin.IsNull() || m.AutoscaleMax.IsNull() || m.AutoscaleMin.ValueInt64() > m.AutoscaleMax.ValueInt64() {
		diags.AddAttributeError(path.Root("autoscale_min"), "Incomplete autoscaling",
			"Give both autoscale_min and autoscale_max, with min no more than max.")
		return nil
	}
	return &cloudxino.NodePoolAutoscaling{Enabled: true, Min: int(m.AutoscaleMin.ValueInt64()), Max: int(m.AutoscaleMax.ValueInt64())}
}

func (m *nodePoolModel) labels(ctx context.Context, diags *diag.Diagnostics) map[string]string {
	out := map[string]string{}
	if !m.Labels.IsNull() && !m.Labels.IsUnknown() {
		diags.Append(m.Labels.ElementsAs(ctx, &out, false)...)
	}
	return out
}

func (m *nodePoolModel) taints() []cloudxino.Taint {
	out := []cloudxino.Taint{}
	for _, t := range m.Taints {
		out = append(out, cloudxino.Taint{Key: t.Key.ValueString(), Value: optString(t.Value), Effect: t.Effect.ValueString()})
	}
	return out
}

// fill copies what the API says. node_count only follows the API while autoscaling is off.
func (m *nodePoolModel) fill(p *cloudxino.NodePool) {
	m.ID = types.StringValue(p.Id)
	m.ClusterID = types.StringValue(p.ClusterId)
	m.Name = types.StringValue(p.Name)
	if p.SizeSlug != nil {
		m.NodeSize = types.StringValue(*p.SizeSlug)
	}
	if !p.AutoScaling || m.NodeCount.IsNull() || m.NodeCount.IsUnknown() {
		m.NodeCount = types.Int64Value(int64(p.Count))
	}
	if p.AutoScaling {
		m.AutoscaleMin, m.AutoscaleMax = types.Int64Value(int64(p.MinCount)), types.Int64Value(int64(p.MaxCount))
	} else {
		m.AutoscaleMin, m.AutoscaleMax = types.Int64Null(), types.Int64Null()
	}
	if len(p.Labels) == 0 && m.Labels.IsNull() {
		// keep null: no labels in the config and none on the pool
	} else {
		elems := map[string]types.String{}
		for k, v := range p.Labels {
			elems[k] = types.StringValue(v)
		}
		m.Labels, _ = types.MapValueFrom(context.Background(), types.StringType, elems)
	}
	if len(p.Taints) == 0 && m.Taints == nil {
		// keep null
	} else {
		m.Taints = []nodePoolTaint{}
		for _, t := range p.Taints {
			m.Taints = append(m.Taints, nodePoolTaint{Key: types.StringValue(t.Key), Value: strValue(t.Value), Effect: types.StringValue(t.Effect)})
		}
	}
	m.Status = types.StringValue(p.Status)
}

func (r *nodePoolResource) find(ctx context.Context, clusterID, poolID string) (*cloudxino.NodePool, error) {
	pools, err := r.client.Clusters.ListNodePools(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	for i := range pools {
		if pools[i].Id == poolID {
			return &pools[i], nil
		}
	}
	return nil, nil
}

// settle waits for the cluster to finish the change, then reads the pool back into m.
func (r *nodePoolResource) settle(ctx context.Context, m *nodePoolModel, action string, diags *diag.Diagnostics) {
	clusterID := m.ClusterID.ValueString()
	if _, err := r.client.Clusters.WaitActive(ctx, clusterID, &cloudxino.WaitOptions{Interval: clusterWaitInterval, Timeout: clusterUpdateTimeout}); err != nil {
		apiError(diags, action, err)
		return
	}
	p, err := r.find(ctx, clusterID, m.ID.ValueString())
	if err != nil {
		apiError(diags, action, err)
		return
	}
	if p != nil {
		m.fill(p)
	}
}

func (r *nodePoolResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan nodePoolModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	auto := plan.autoscaling(&resp.Diagnostics)
	labels := plan.labels(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	create := cloudxino.CreateNodePoolRequest{
		Name: plan.Name.ValueString(), NodeSize: plan.NodeSize.ValueString(), Count: optInt(plan.NodeCount),
		Labels: labels, Taints: plan.taints(),
	}
	if auto.Enabled {
		create.Autoscaling = auto
	}
	p, err := r.client.Clusters.CreateNodePool(ctx, plan.ClusterID.ValueString(), create)
	if err != nil {
		apiError(&resp.Diagnostics, "create the node pool", err)
		return
	}
	plan.fill(p)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	r.settle(ctx, &plan, "create the node pool", &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *nodePoolResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state nodePoolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.find(ctx, state.ClusterID.ValueString(), state.ID.ValueString())
	if cloudxino.IsNotFound(err) || (err == nil && p == nil) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read the node pool", err)
		return
	}
	state.fill(p)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *nodePoolResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state nodePoolModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	auto := plan.autoscaling(&resp.Diagnostics)
	labels := plan.labels(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	taints := plan.taints()
	update := cloudxino.UpdateNodePoolRequest{Labels: &labels, Taints: &taints, Autoscaling: auto}
	if !auto.Enabled {
		update.Count = optInt(plan.NodeCount)
	}
	if _, err := r.client.Clusters.UpdateNodePool(ctx, state.ClusterID.ValueString(), state.ID.ValueString(), update); err != nil {
		apiError(&resp.Diagnostics, "update the node pool", err)
		return
	}
	plan.ID = state.ID
	r.settle(ctx, &plan, "update the node pool", &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *nodePoolResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state nodePoolModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	clusterID := state.ClusterID.ValueString()
	if err := r.client.Clusters.DeleteNodePool(ctx, clusterID, state.ID.ValueString()); err != nil {
		if !cloudxino.IsNotFound(err) {
			apiError(&resp.Diagnostics, "delete the node pool", err)
		}
		return
	}
	if _, err := r.client.Clusters.WaitActive(ctx, clusterID, &cloudxino.WaitOptions{Interval: clusterWaitInterval, Timeout: clusterDeleteTimeout}); err != nil && !cloudxino.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete the node pool", err)
	}
}

// ImportState takes "CLUSTER_ID/POOL_ID".
func (r *nodePoolResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	cluster, pool, ok := strings.Cut(req.ID, "/")
	if !ok || cluster == "" || pool == "" {
		resp.Diagnostics.AddError("Bad import ID", "Use CLUSTER_ID/POOL_ID.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("cluster_id"), cluster)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), pool)...)
}
