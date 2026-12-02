package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cloudxino/cloudxino-go"
)

// --- cloudxino_project ---------------------------------------------------------------------------

type projectResource struct{ resourceBase }

type projectResModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	IsDefault   types.Bool   `tfsdk:"is_default"`
}

func newProjectResource() resource.Resource { return &projectResource{} }

var (
	_ resource.ResourceWithConfigure   = (*projectResource)(nil)
	_ resource.ResourceWithImportState = (*projectResource)(nil)
)

func (r *projectResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project"
}

func (r *projectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A project: a group of the team's resources. Give its `id` to other resources' `project_id`. " +
			"The default project cannot be renamed or destroyed; make another project the default first.",
		Attributes: map[string]schema.Attribute{
			"id":          schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name":        schema.StringAttribute{Required: true},
			"description": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("")},
			"is_default": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "Make this the team's default project: resources made without a project go there. " +
					"Setting it takes the default from the project that had it. To take it away, set it on another project.",
			},
		},
	}
}

func (m *projectResModel) fill(p *cloudxino.Project) {
	m.ID = types.StringValue(p.Id)
	m.Name = strValueOrEmpty(p.Name)
	m.Description = strValueOrEmpty(p.Description)
	m.IsDefault = types.BoolValue(p.IsDefault != nil && *p.IsDefault)
}

func (r *projectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectResModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.Projects.Create(ctx, cloudxino.CreateProjectRequest{Name: plan.Name.ValueString(), Description: optString(plan.Description)})
	if err != nil {
		apiError(&resp.Diagnostics, "create the project", err)
		return
	}
	if plan.IsDefault.ValueBool() {
		if p, err = r.client.Projects.SetDefault(ctx, p.Id); err != nil {
			apiError(&resp.Diagnostics, "make the project the default", err)
		}
	}
	plan.fill(p)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *projectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectResModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.Projects.Get(ctx, state.ID.ValueString())
	if cloudxino.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read the project", err)
		return
	}
	state.fill(p)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state projectResModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	if state.IsDefault.ValueBool() && !plan.IsDefault.ValueBool() {
		resp.Diagnostics.AddAttributeError(path.Root("is_default"), "Cannot unset the default project",
			"A team always has a default project. Set `is_default = true` on another project instead.")
		return
	}
	var p *cloudxino.Project
	var err error
	if !plan.Name.Equal(state.Name) || !plan.Description.Equal(state.Description) {
		// the API refuses to edit the default project, so rename first and move the default after
		name, desc := plan.Name.ValueString(), plan.Description.ValueString()
		if p, err = r.client.Projects.Update(ctx, id, cloudxino.UpdateProjectRequest{Name: &name, Description: &desc}); err != nil {
			apiError(&resp.Diagnostics, "update the project", err)
			return
		}
	}
	if plan.IsDefault.ValueBool() && !state.IsDefault.ValueBool() {
		if p, err = r.client.Projects.SetDefault(ctx, id); err != nil {
			apiError(&resp.Diagnostics, "make the project the default", err)
			return
		}
	}
	if p == nil {
		if p, err = r.client.Projects.Get(ctx, id); err != nil {
			apiError(&resp.Diagnostics, "read the project", err)
			return
		}
	}
	plan.fill(p)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *projectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectResModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Projects.Delete(ctx, state.ID.ValueString()); err != nil && !cloudxino.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete the project", err)
	}
}

func (r *projectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// --- cloudxino_api_key ---------------------------------------------------------------------------

type apiKeyResource struct{ resourceBase }

type apiKeyModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Role          types.String `tfsdk:"role"`
	ExpiresInDays types.Int64  `tfsdk:"expires_in_days"`
	Key           types.String `tfsdk:"key"`
	KeyPrefix     types.String `tfsdk:"key_prefix"`
	ExpiresAt     types.String `tfsdk:"expires_at"`
}

func newAPIKeyResource() resource.Resource { return &apiKeyResource{} }

var _ resource.ResourceWithConfigure = (*apiKeyResource)(nil)

func (r *apiKeyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_key"
}

func (r *apiKeyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "An API key for the team, acting as the member whose key the provider uses, limited by `role`. " +
			"The secret is kept in state (sensitive): protect the state. Every change replaces the key; " +
			"`terraform apply -replace` rotates it. Keys cannot be imported, since the secret is shown only once.",
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"name": schema.StringAttribute{Required: true, PlanModifiers: replace},
			"role": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("viewer"), PlanModifiers: replace,
				Validators:  []validator.String{oneOf("admin", "developer", "billing", "viewer")},
				Description: "`admin`, `developer`, `billing` or `viewer` (read-only, the default); never more than the provider key's own role.",
			},
			"expires_in_days": schema.Int64Attribute{
				Optional: true, Computed: true, Default: int64default.StaticInt64(0),
				PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Description:   "0 (never, the default), 30, 90 or 365.",
			},
			"key":        schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: keep, Description: "The secret."},
			"key_prefix": schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"expires_at": schema.StringAttribute{Computed: true, PlanModifiers: keep},
		},
	}
}

func (r *apiKeyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan apiKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	k, err := r.client.APIKeys.Create(ctx, cloudxino.CreateAPIKeyRequest{
		Name: plan.Name.ValueString(), Role: plan.Role.ValueString(), ExpiresInDays: int(plan.ExpiresInDays.ValueInt64()),
	})
	if err != nil {
		apiError(&resp.Diagnostics, "create the API key", err)
		return
	}
	plan.ID = types.StringValue(k.Id)
	plan.Key = types.StringValue(k.Key)
	plan.KeyPrefix = types.StringValue(k.KeyPrefix)
	plan.ExpiresAt = strValueOrEmpty(k.ExpiresAt)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *apiKeyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state apiKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	k, err := r.client.APIKeys.Get(ctx, state.ID.ValueString())
	if cloudxino.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read the API key", err)
		return
	}
	state.Name = types.StringValue(k.Name)
	state.Role = types.StringValue(k.Role)
	state.KeyPrefix = types.StringValue(k.KeyPrefix)
	state.ExpiresAt = strValueOrEmpty(k.ExpiresAt)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *apiKeyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan apiKeyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *apiKeyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state apiKeyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.APIKeys.Delete(ctx, state.ID.ValueString()); err != nil && !cloudxino.IsNotFound(err) {
		apiError(&resp.Diagnostics, "revoke the API key", err)
	}
}
