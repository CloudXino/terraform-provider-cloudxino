package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cloudxino/cloudxino-go"
)

// --- cloudxino_bucket ----------------------------------------------------------------------------

type bucketResource struct{ resourceBase }

type bucketModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Region       types.String `tfsdk:"region"`
	ProjectID    types.String `tfsdk:"project_id"`
	PublicAccess types.Bool   `tfsdk:"public_access"`
	Endpoint     types.String `tfsdk:"endpoint"`
}

func newBucketResource() resource.Resource { return &bucketResource{} }

var (
	_ resource.ResourceWithConfigure   = (*bucketResource)(nil)
	_ resource.ResourceWithImportState = (*bucketResource)(nil)
)

func (r *bucketResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_bucket"
}

func (r *bucketResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	keepReplace := []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "An object storage (CS3) bucket, S3-compatible. Destroying it deletes every object in it. " +
			"Use it as a Terraform S3 backend, or from apps with the account's S3 keys.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"name":       schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}, Description: "Must be free across the platform."},
			"region":     schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keepReplace, Description: "Left out = the default region."},
			"project_id": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keepReplace, Description: "Left out = the team's default project."},
			"public_access": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "Anyone may read every object (default `false`). Changed in place.",
			},
			"endpoint": schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "The bucket's URL."},
		},
	}
}

func (m *bucketModel) fill(b *cloudxino.Bucket) {
	m.ID = types.StringValue(b.Id)
	m.Name = types.StringValue(b.Name)
	m.Region = types.StringValue(b.Region)
	m.ProjectID = types.StringValue(b.ProjectId)
	m.PublicAccess = types.BoolValue(b.PublicAccess)
	m.Endpoint = strValueOrEmpty(b.Endpoint)
}

func (r *bucketResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan bucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	public := plan.PublicAccess.ValueBool()
	b, err := r.client.Buckets.Create(ctx, cloudxino.CreateS3Request{
		Name: plan.Name.ValueString(), Region: optString(plan.Region), ProjectId: optString(plan.ProjectID), PublicAccess: &public,
	})
	if err != nil {
		apiError(&resp.Diagnostics, "create the bucket", err)
		return
	}
	plan.fill(b)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *bucketResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state bucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b, err := r.client.Buckets.Get(ctx, state.ID.ValueString())
	if cloudxino.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read the bucket", err)
		return
	}
	state.fill(b)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *bucketResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state bucketModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b, err := r.client.Buckets.SetPublic(ctx, state.ID.ValueString(), plan.PublicAccess.ValueBool())
	if err != nil {
		apiError(&resp.Diagnostics, "change the bucket's access", err)
		return
	}
	plan.fill(b)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *bucketResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state bucketModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Buckets.Delete(ctx, state.ID.ValueString()); err != nil && !cloudxino.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete the bucket", err)
	}
}

func (r *bucketResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// --- cloudxino_container_registry ----------------------------------------------------------------

type registryResource struct{ resourceBase }

type registryModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Region    types.String `tfsdk:"region"`
	ProjectID types.String `tfsdk:"project_id"`
	Endpoint  types.String `tfsdk:"endpoint"`
	Status    types.String `tfsdk:"status"`
}

func newRegistryResource() resource.Resource { return &registryResource{} }

var (
	_ resource.ResourceWithConfigure   = (*registryResource)(nil)
	_ resource.ResourceWithImportState = (*registryResource)(nil)
)

func (r *registryResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_container_registry"
}

func (r *registryResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	keepReplace := []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A Container Hub registry: a private image registry. Destroying it deletes every image in it. " +
			"Give its `id` to a `cloudxino_container_host`'s `registry_ids` to pull private images.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"name":       schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"region":     schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keepReplace, Description: "Left out = the default region."},
			"project_id": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keepReplace, Description: "Left out = the team's default project."},
			"endpoint":   schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "Image prefix: push and pull `<endpoint>/<image>:<tag>`."},
			"status":     schema.StringAttribute{Computed: true},
		},
	}
}

func (m *registryModel) fill(g *cloudxino.ContainerRegistry) {
	m.ID = types.StringValue(g.Id)
	m.Name = types.StringValue(g.Name)
	m.Region = types.StringValue(g.Region)
	m.ProjectID = strValueOrEmpty(g.ProjectId)
	m.Endpoint = types.StringValue(g.Endpoint)
	m.Status = types.StringValue(g.Status)
}

func (r *registryResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan registryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := r.client.Registries.Create(ctx, cloudxino.CreateRegistryRequest{
		Name: plan.Name.ValueString(), Region: optString(plan.Region), ProjectId: optString(plan.ProjectID),
	})
	if err != nil {
		apiError(&resp.Diagnostics, "create the registry", err)
		return
	}
	plan.fill(g)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if g, err = r.client.Registries.WaitActive(ctx, g.Id, &cloudxino.WaitOptions{Interval: waitInterval, Timeout: volumeTimeout}); err != nil {
		apiError(&resp.Diagnostics, "create the registry", err)
		return
	}
	plan.fill(g)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *registryResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state registryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	g, err := r.client.Registries.Get(ctx, state.ID.ValueString())
	if cloudxino.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read the registry", err)
		return
	}
	state.fill(g)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *registryResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan registryModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *registryResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state registryModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Registries.Delete(ctx, state.ID.ValueString()); err != nil && !cloudxino.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete the registry", err)
	}
}

func (r *registryResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
