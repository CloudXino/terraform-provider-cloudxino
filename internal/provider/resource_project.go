package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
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
