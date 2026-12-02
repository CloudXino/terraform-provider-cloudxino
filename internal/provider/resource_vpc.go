package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cloudxino/cloudxino-go"
)

// --- cloudxino_vpc -------------------------------------------------------------------------------

type vpcResource struct{ resourceBase }

type vpcModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	Region        types.String `tfsdk:"region"`
	IPRange       types.String `tfsdk:"ip_range"`
	ProjectID     types.String `tfsdk:"project_id"`
	FirewallAllow types.Bool   `tfsdk:"firewall_allow"`
	Status        types.String `tfsdk:"status"`
}

func newVPCResource() resource.Resource { return &vpcResource{} }

var (
	_ resource.ResourceWithConfigure   = (*vpcResource)(nil)
	_ resource.ResourceWithImportState = (*vpcResource)(nil)
)

func (r *vpcResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vpc"
}

func (r *vpcResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	keepReplace := []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A VPC: a free private network that joins CC2 servers in one region. Put a server in it with " +
			"`vpc_id` on `cloudxino_server` (or `cloudxino_kubernetes_cluster`). A VPC can only be destroyed once " +
			"no server is in it, so Terraform destroys the servers first when they reference it.",
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"name": schema.StringAttribute{Required: true, Description: "Name."},
			"description": schema.StringAttribute{
				Optional: true, Description: "Description.",
			},
			"region": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: keepReplace,
				Description: "Region ID; left out = the default region. Changing it replaces the VPC.",
			},
			"ip_range": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: keepReplace,
				Description: "Private range in CIDR notation, e.g. `10.20.0.0/20`; left out = a free /20. Changing it replaces the VPC.",
			},
			"project_id": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: keepReplace,
				Description: "Left out = the team's default project.",
			},
			"firewall_allow": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Whether member servers' Cloud Firewalls let all traffic from the VPC in (default `true`).",
			},
			"status": schema.StringAttribute{Computed: true, PlanModifiers: keep},
		},
	}
}

func (m *vpcModel) fill(v *cloudxino.VPC) {
	m.ID = types.StringValue(v.Id)
	m.Name = types.StringValue(v.Name)
	if v.Description != nil || !m.Description.IsNull() {
		m.Description = strValueOrEmpty(v.Description)
	}
	m.Region = types.StringValue(v.Region)
	m.IPRange = types.StringValue(v.IpRange)
	m.ProjectID = strValueOrEmpty(v.ProjectId)
	m.FirewallAllow = types.BoolValue(v.FirewallAllow)
	m.Status = types.StringValue(v.Status)
}

func (r *vpcResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan vpcModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v, err := r.client.VPCs.Create(ctx, cloudxino.CreateVPCRequest{
		Name:        plan.Name.ValueString(),
		Description: optString(plan.Description),
		Region:      optString(plan.Region),
		IpRange:     optString(plan.IPRange),
		ProjectId:   optString(plan.ProjectID),
	})
	if err != nil {
		apiError(&resp.Diagnostics, "create the VPC", err)
		return
	}
	if !plan.FirewallAllow.IsUnknown() && plan.FirewallAllow.ValueBool() != v.FirewallAllow {
		allow := plan.FirewallAllow.ValueBool()
		if v, err = r.client.VPCs.Update(ctx, v.Id, cloudxino.UpdateVPCRequest{FirewallAllow: &allow}); err != nil {
			apiError(&resp.Diagnostics, "set firewall_allow on the VPC", err)
			return
		}
	}
	plan.fill(v)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *vpcResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state vpcModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v, err := r.client.VPCs.Get(ctx, state.ID.ValueString())
	if cloudxino.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read the VPC", err)
		return
	}
	state.fill(v)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *vpcResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state vpcModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var u cloudxino.UpdateVPCRequest
	if !plan.Name.Equal(state.Name) {
		u.Name = optString(plan.Name)
	}
	if !plan.Description.Equal(state.Description) {
		d := plan.Description.ValueString() // null clears it
		u.Description = &d
	}
	if !plan.FirewallAllow.Equal(state.FirewallAllow) {
		allow := plan.FirewallAllow.ValueBool()
		u.FirewallAllow = &allow
	}
	v, err := r.client.VPCs.Update(ctx, state.ID.ValueString(), u)
	if err != nil {
		apiError(&resp.Diagnostics, "update the VPC", err)
		return
	}
	plan.fill(v)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *vpcResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state vpcModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.VPCs.Delete(ctx, state.ID.ValueString())
	if cloudxino.IsConflict(err) {
		apiError(&resp.Diagnostics, "delete the VPC (servers are still in it; move them out or destroy them first)", err)
		return
	}
	if err != nil && !cloudxino.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete the VPC", err)
	}
}

func (r *vpcResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// --- data source cloudxino_vpc -------------------------------------------------------------------

type vpcDataSource struct{ dataSourceBase }

type vpcMemberModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	PrivateIP types.String `tfsdk:"private_ip"`
}

type vpcDSModel struct {
	ID            types.String     `tfsdk:"id"`
	Name          types.String     `tfsdk:"name"`
	Description   types.String     `tfsdk:"description"`
	Region        types.String     `tfsdk:"region"`
	IPRange       types.String     `tfsdk:"ip_range"`
	ProjectID     types.String     `tfsdk:"project_id"`
	FirewallAllow types.Bool       `tfsdk:"firewall_allow"`
	Members       []vpcMemberModel `tfsdk:"members"`
}

func newVPCDataSource() datasource.DataSource { return &vpcDataSource{} }

func (d *vpcDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vpc"
}

func (d *vpcDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		Description: "A VPC of the team, by `name` or `id`, with its member servers' private addresses.",
		Attributes: map[string]dschema.Attribute{
			"id":             dschema.StringAttribute{Optional: true, Computed: true},
			"name":           dschema.StringAttribute{Optional: true, Computed: true},
			"description":    dschema.StringAttribute{Computed: true},
			"region":         dschema.StringAttribute{Computed: true},
			"ip_range":       dschema.StringAttribute{Computed: true},
			"project_id":     dschema.StringAttribute{Computed: true},
			"firewall_allow": dschema.BoolAttribute{Computed: true},
			"members": dschema.ListNestedAttribute{
				Computed:    true,
				Description: "Servers in the VPC.",
				NestedObject: dschema.NestedAttributeObject{Attributes: map[string]dschema.Attribute{
					"id":         dschema.StringAttribute{Computed: true},
					"name":       dschema.StringAttribute{Computed: true},
					"private_ip": dschema.StringAttribute{Computed: true, Description: "The server's address in the VPC."},
				}},
			},
		},
	}
}

func (d *vpcDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m vpcDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := m.ID.ValueString()
	if m.ID.IsNull() {
		if m.Name.IsNull() {
			resp.Diagnostics.AddError("Which VPC?", "Set name or id.")
			return
		}
		all, err := d.client.VPCs.List(ctx, nil)
		if err != nil {
			apiError(&resp.Diagnostics, "list VPCs", err)
			return
		}
		var found []string
		for _, v := range all {
			if v.Name == m.Name.ValueString() {
				found = append(found, v.Id)
			}
		}
		if len(found) != 1 {
			resp.Diagnostics.AddError("VPC not found", fmt.Sprintf("The team has %d VPCs named %q; use id.", len(found), m.Name.ValueString()))
			return
		}
		id = found[0]
	}
	v, err := d.client.VPCs.Get(ctx, id)
	if err != nil {
		apiError(&resp.Diagnostics, "read the VPC", err)
		return
	}
	m.ID = types.StringValue(v.Id)
	m.Name = types.StringValue(v.Name)
	m.Description = strValueOrEmpty(v.Description)
	m.Region = types.StringValue(v.Region)
	m.IPRange = types.StringValue(v.IpRange)
	m.ProjectID = strValueOrEmpty(v.ProjectId)
	m.FirewallAllow = types.BoolValue(v.FirewallAllow)
	m.Members = []vpcMemberModel{}
	for _, mem := range v.Members {
		m.Members = append(m.Members, vpcMemberModel{ID: types.StringValue(mem.Id), Name: types.StringValue(mem.Name), PrivateIP: strValueOrEmpty(mem.PrivateIp)})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}
