package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cloudxino/cloudxino-go"
)

const (
	databaseCreateTimeout = 30 * time.Minute
	databaseUpdateTimeout = 60 * time.Minute
	databaseDeleteTimeout = 20 * time.Minute
)

// --- cloudxino_database --------------------------------------------------------------------------

type databaseResource struct{ resourceBase }

type trustedSourceModel struct {
	Type types.String `tfsdk:"type"`
	ID   types.String `tfsdk:"id"`
}

type databaseModel struct {
	ID             types.String         `tfsdk:"id"`
	Name           types.String         `tfsdk:"name"`
	Engine         types.String         `tfsdk:"engine"`
	Version        types.String         `tfsdk:"version"`
	Size           types.String         `tfsdk:"size"`
	Plan           types.String         `tfsdk:"plan"`
	ReadNodes      types.Int64          `tfsdk:"read_nodes"`
	Region         types.String         `tfsdk:"region"`
	DatabaseName   types.String         `tfsdk:"database_name"`
	VPCID          types.String         `tfsdk:"vpc_id"`
	ProjectID      types.String         `tfsdk:"project_id"`
	Tags           types.Set            `tfsdk:"tags"`
	TrustedSources []trustedSourceModel `tfsdk:"trusted_sources"`
	Status         types.String         `tfsdk:"status"`
	Host           types.String         `tfsdk:"host"`
	Port           types.Int64          `tfsdk:"port"`
	Username       types.String         `tfsdk:"username"`
	Password       types.String         `tfsdk:"password"`
	URI            types.String         `tfsdk:"uri"`
	Timeouts       timeouts.Value       `tfsdk:"timeouts"`
}

func newDatabaseResource() resource.Resource { return &databaseResource{} }

var (
	_ resource.ResourceWithConfigure   = (*databaseResource)(nil)
	_ resource.ResourceWithImportState = (*databaseResource)(nil)
)

func (r *databaseResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_database"
}

func (r *databaseResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keepReplace := []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()}
	emptySet := setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{}))
	resp.Schema = schema.Schema{
		Description: "A managed database (MySQL, PostgreSQL or Valkey) on the team's private network, reachable " +
			"only from its `trusted_sources`. Billed per hour. Destroying it deletes its data; take a backup first.",
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"name": schema.StringAttribute{Required: true, PlanModifiers: replace},
			"engine": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("mysql"), PlanModifiers: replace,
				Description: "`mysql`, `postgresql` or `valkey`.",
				Validators:  []validator.String{oneOf("mysql", "postgresql", "valkey")},
			},
			"version": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: keepReplace,
				Description: "Engine version, e.g. `8.4`; left out = the newest offered.",
			},
			"size": schema.StringAttribute{Required: true, Description: "Size slug. Changing it resizes the database in place."},
			"plan": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("single"),
				Description: "`single` or `ha` (3 nodes). Changing it is done in place.",
				Validators:  []validator.String{oneOf("single", "ha")},
			},
			"read_nodes": schema.Int64Attribute{
				Optional: true, Computed: true, Default: int64default.StaticInt64(0),
				Description: "Read-only replicas (HA plan).",
			},
			"region": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keepReplace, Description: "Left out = the default region."},
			"database_name": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: keepReplace, Description: "First database created (default `app`).",
			},
			"vpc_id":     schema.StringAttribute{Optional: true, PlanModifiers: replace, Description: "A `cloudxino_vpc` to put the database in."},
			"project_id": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep, Description: "Left out = the team's default project."},
			"tags": schema.SetAttribute{
				Optional: true, Computed: true, ElementType: types.StringType, Default: emptySet,
			},
			"trusted_sources": schema.ListNestedAttribute{
				Optional: true, Computed: true,
				Default:     listdefault.StaticValue(types.ListValueMust(types.ObjectType{AttrTypes: map[string]attr.Type{"type": types.StringType, "id": types.StringType}}, []attr.Value{})),
				Description: "Who may connect: CC2 servers (`vps`), Kubernetes clusters (`cluster`) or hosting (`hosting`).",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"type": schema.StringAttribute{Required: true, Validators: []validator.String{oneOf("vps", "cluster", "hosting")}},
					"id":   schema.StringAttribute{Required: true},
				}},
			},
			"status":   schema.StringAttribute{Computed: true},
			"host":     schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "Private address to connect to."},
			"port":     schema.Int64Attribute{Computed: true},
			"username": schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"password": schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: keep, Description: "The main user's password. Kept in state."},
			"uri":      schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: keep, Description: "Connection URI with the password."},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (m *databaseModel) fill(d *cloudxino.Database) {
	m.ID = types.StringValue(d.Id)
	m.Name = types.StringValue(d.Name)
	m.Engine = types.StringValue(d.Engine)
	m.Version = types.StringValue(d.Version)
	m.Size = types.StringValue(d.Size)
	m.Plan = types.StringValue(d.Plan)
	m.ReadNodes = types.Int64Value(int64(d.ReadNodes))
	m.Region = types.StringValue(d.Region)
	m.DatabaseName = strValueOrEmpty(d.DatabaseName)
	m.ProjectID = types.StringValue(d.ProjectId)
	tags := d.Tags
	m.Tags = setOf(&tags)
	m.TrustedSources = []trustedSourceModel{}
	for _, t := range d.TrustedSources {
		m.TrustedSources = append(m.TrustedSources, trustedSourceModel{Type: types.StringValue(t.Type), ID: types.StringValue(t.Id)})
	}
	m.Status = types.StringValue(d.Status)
	m.Host = strValueOrEmpty(d.Endpoint)
	m.Port = intValue(d.Port)
	m.Username = strValueOrEmpty(d.Username)
}

func (r *databaseResource) credentials(ctx context.Context, m *databaseModel) {
	cr, err := r.client.Databases.Credentials(ctx, m.ID.ValueString())
	if err != nil {
		if m.Password.IsUnknown() {
			m.Password, m.URI = types.StringValue(""), types.StringValue("")
		}
		return
	}
	m.Password = types.StringValue(cr.Password)
	m.URI = types.StringValue(cr.URI)
}

func sourcesOf(list []trustedSourceModel) *[]cloudxino.TrustedSource {
	out := []cloudxino.TrustedSource{}
	for _, t := range list {
		out = append(out, cloudxino.TrustedSource{Type: t.Type.ValueString(), Id: t.ID.ValueString()})
	}
	return &out
}

func sameSources(a, b []trustedSourceModel) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].Type.Equal(b[i].Type) || !a[i].ID.Equal(b[i].ID) {
			return false
		}
	}
	return true
}

func (r *databaseResource) wait(ctx context.Context, id string, timeout time.Duration) (*cloudxino.Database, error) {
	return r.client.Databases.WaitAvailable(ctx, id, &cloudxino.WaitOptions{Interval: waitInterval, Timeout: timeout})
}

func (r *databaseResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan databaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, d := plan.Timeouts.Create(ctx, databaseCreateTimeout)
	resp.Diagnostics.Append(d...)
	tags := stringsFromSet(ctx, plan.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	db, err := r.client.Databases.Create(ctx, cloudxino.CreateRDSRequest{
		Name:           plan.Name.ValueString(),
		Engine:         optString(plan.Engine),
		Version:        optString(plan.Version),
		Size:           plan.Size.ValueString(),
		Plan:           optString(plan.Plan),
		Region:         optString(plan.Region),
		DatabaseName:   optString(plan.DatabaseName),
		VpcId:          optString(plan.VPCID),
		ProjectId:      optString(plan.ProjectID),
		TrustedSources: sourcesOf(plan.TrustedSources),
	})
	if err != nil {
		apiError(&resp.Diagnostics, "create the database", err)
		return
	}
	want := plan
	plan.ID = types.StringValue(db.Id)
	plan.fill(db)
	plan.Password, plan.URI = types.StringValue(""), types.StringValue("")
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	ready, err := r.wait(ctx, db.Id, timeout)
	if ready != nil {
		plan.fill(ready)
	}
	if err != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
		apiError(&resp.Diagnostics, "bring the database up", err)
		return
	}
	if len(tags) > 0 || want.ReadNodes.ValueInt64() > 0 {
		if len(tags) > 0 {
			if ready, err = r.client.Databases.UpdateSettings(ctx, db.Id, cloudxino.SettingsRequest{Tags: &tags}); err != nil {
				apiError(&resp.Diagnostics, "tag the database", err)
				return
			}
		}
		if n := int(want.ReadNodes.ValueInt64()); n > 0 {
			if _, err = r.client.Databases.Update(ctx, db.Id, cloudxino.UpdateRDSRequest{ReadNodes: &n}); err == nil {
				ready, err = r.wait(ctx, db.Id, timeout)
			}
			if err != nil {
				apiError(&resp.Diagnostics, "add read nodes", err)
				return
			}
		}
		plan.fill(ready)
	}
	r.credentials(ctx, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *databaseResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state databaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	db, err := r.client.Databases.Get(ctx, state.ID.ValueString())
	if cloudxino.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read the database", err)
		return
	}
	state.fill(db)
	if state.Password.IsNull() || state.Password.ValueString() == "" { // after an import
		r.credentials(ctx, &state)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *databaseResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state databaseModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, d := plan.Timeouts.Update(ctx, databaseUpdateTimeout)
	resp.Diagnostics.Append(d...)
	id := state.ID.ValueString()

	var set cloudxino.SettingsRequest
	if !plan.Tags.Equal(state.Tags) {
		tags := stringsFromSet(ctx, plan.Tags, &resp.Diagnostics)
		set.Tags = &tags
	}
	if !plan.ProjectID.IsUnknown() && !plan.ProjectID.Equal(state.ProjectID) {
		set.ProjectId = optString(plan.ProjectID)
	}
	if set.Tags != nil || set.ProjectId != nil {
		if _, err := r.client.Databases.UpdateSettings(ctx, id, set); err != nil {
			apiError(&resp.Diagnostics, "update the database's settings", err)
			return
		}
	}

	var u cloudxino.UpdateRDSRequest
	if !plan.Size.Equal(state.Size) {
		u.Size = optString(plan.Size)
	}
	if !plan.Plan.Equal(state.Plan) {
		u.Plan = optString(plan.Plan)
	}
	if !plan.ReadNodes.Equal(state.ReadNodes) {
		u.ReadNodes = optInt(plan.ReadNodes)
	}
	if !sameSources(plan.TrustedSources, state.TrustedSources) {
		u.TrustedSources = sourcesOf(plan.TrustedSources)
	}
	if u.Size != nil || u.Plan != nil || u.ReadNodes != nil || u.TrustedSources != nil {
		if _, err := r.client.Databases.Update(ctx, id, u); err != nil {
			apiError(&resp.Diagnostics, "update the database", err)
			return
		}
	}
	db, err := r.wait(ctx, id, timeout)
	if db != nil {
		state.fill(db)
	}
	state.Timeouts = plan.Timeouts
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	if err != nil {
		apiError(&resp.Diagnostics, "update the database", err)
	}
}

func (r *databaseResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state databaseModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, d := state.Timeouts.Delete(ctx, databaseDeleteTimeout)
	resp.Diagnostics.Append(d...)
	id := state.ID.ValueString()
	if err := r.client.Databases.Delete(ctx, id); err != nil {
		if !cloudxino.IsNotFound(err) {
			apiError(&resp.Diagnostics, "delete the database", err)
		}
		return
	}
	if err := r.client.Databases.WaitDeleted(ctx, id, &cloudxino.WaitOptions{Interval: waitInterval, Timeout: timeout}); err != nil {
		apiError(&resp.Diagnostics, "delete the database", err)
	}
}

func (r *databaseResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// --- cloudxino_database_user ---------------------------------------------------------------------

type databaseUserResource struct{ resourceBase }

type databaseUserModel struct {
	ID         types.String `tfsdk:"id"`
	DatabaseID types.String `tfsdk:"database_id"`
	Username   types.String `tfsdk:"username"`
	Access     types.String `tfsdk:"access"`
	Password   types.String `tfsdk:"password"`
}

func newDatabaseUserResource() resource.Resource { return &databaseUserResource{} }

var _ resource.ResourceWithConfigure = (*databaseUserResource)(nil)

func (r *databaseUserResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_database_user"
}

func (r *databaseUserResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A user of a `cloudxino_database`, with a generated password.",
		Attributes: map[string]schema.Attribute{
			"id":          schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"database_id": schema.StringAttribute{Required: true, PlanModifiers: replace},
			"username":    schema.StringAttribute{Required: true, PlanModifiers: replace},
			"access": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("readwrite"), PlanModifiers: replace,
				Description: "`readwrite` or `readonly`, on every database.",
				Validators:  []validator.String{oneOf("readwrite", "readonly")},
			},
			"password": schema.StringAttribute{
				Computed: true, Sensitive: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Description: "Generated password. Kept in state.",
			},
		},
	}
}

func (r *databaseUserResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan databaseUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	u, err := r.client.Databases.CreateUser(ctx, plan.DatabaseID.ValueString(), cloudxino.NewUser{
		Username: plan.Username.ValueString(), Access: optString(plan.Access),
	})
	if err != nil {
		apiError(&resp.Diagnostics, "create the database user", err)
		return
	}
	plan.ID = types.StringValue(plan.DatabaseID.ValueString() + "/" + plan.Username.ValueString())
	plan.Password = strValueOrEmpty(u.Password)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *databaseUserResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state databaseUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	users, err := r.client.Databases.ListUsers(ctx, state.DatabaseID.ValueString())
	if cloudxino.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "list the database's users", err)
		return
	}
	for _, u := range users {
		if u.Username == state.Username.ValueString() {
			if u.Access != nil {
				state.Access = types.StringValue(*u.Access)
			}
			resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *databaseUserResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan databaseUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *databaseUserResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state databaseUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.Databases.DeleteUser(ctx, state.DatabaseID.ValueString(), state.Username.ValueString()); err != nil && !cloudxino.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete the database user", err)
	}
}
