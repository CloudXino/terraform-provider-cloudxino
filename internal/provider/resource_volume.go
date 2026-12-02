package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/cloudxino/cloudxino-go"
)

const volumeTimeout = 10 * time.Minute

// --- cloudxino_volume ----------------------------------------------------------------------------

type volumeResource struct{ resourceBase }

type volumeModel struct {
	ID        types.String   `tfsdk:"id"`
	Name      types.String   `tfsdk:"name"`
	SizeGB    types.Int64    `tfsdk:"size_gb"`
	Region    types.String   `tfsdk:"region"`
	ProjectID types.String   `tfsdk:"project_id"`
	ServerID  types.String   `tfsdk:"server_id"`
	Status    types.String   `tfsdk:"status"`
	Device    types.String   `tfsdk:"device"`
	Timeouts  timeouts.Value `tfsdk:"timeouts"`
}

func newVolumeResource() resource.Resource { return &volumeResource{} }

var (
	_ resource.ResourceWithConfigure   = (*volumeResource)(nil)
	_ resource.ResourceWithImportState = (*volumeResource)(nil)
)

func (r *volumeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_volume"
}

func (r *volumeResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	keepReplace := []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A block storage volume: a disk for CC2 servers in one region, billed per GB while it exists. " +
			"Its data outlives the server it is attached to. Destroying it deletes the data.",
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Computed: true, PlanModifiers: keep},
			"name": schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"size_gb": schema.Int64Attribute{
				Required: true, PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()},
				Description: "Size in GB. Changing it replaces the volume (and its data).",
			},
			"region": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: keepReplace,
				Description: "Region ID; left out = the server's region with `server_id`, else the default region.",
			},
			"project_id": schema.StringAttribute{
				Optional: true, Computed: true, PlanModifiers: keepReplace,
				Description: "Left out = the team's default project (or the server's).",
			},
			"server_id": schema.StringAttribute{
				Optional: true,
				Description: "ID of a `cloudxino_server` in the same region to attach the volume to. Changing it moves " +
					"the volume; removing it detaches it (the data stays).",
			},
			"status": schema.StringAttribute{Computed: true},
			"device": schema.StringAttribute{
				Computed: true, Description: "The disk's device path inside the server while attached, e.g. `/dev/disk/by-id/...`.",
			},
			"timeouts": timeouts.Attributes(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (m *volumeModel) fill(v *cloudxino.Volume) {
	m.ID = types.StringValue(v.Id)
	m.Name = types.StringValue(v.Name)
	m.SizeGB = types.Int64Value(v.Size / cloudxino.GiB)
	m.Region = strValueOrEmpty(v.Region)
	if m.ProjectID.IsUnknown() { // the API does not answer a volume's project
		m.ProjectID = types.StringValue("")
	}
	m.ServerID = strValue(v.Mc2InstanceId)
	m.Status = types.StringValue(v.Status)
	m.Device = strValueOrEmpty(v.Device)
}

func (r *volumeResource) wait(ctx context.Context, id string, timeout time.Duration) (*cloudxino.Volume, error) {
	return r.client.Volumes.WaitReady(ctx, id, &cloudxino.WaitOptions{Interval: waitInterval, Timeout: timeout})
}

func (r *volumeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan volumeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, d := plan.Timeouts.Create(ctx, volumeTimeout)
	resp.Diagnostics.Append(d...)
	v, err := r.client.Volumes.Create(ctx, cloudxino.CreatePVCRequest{
		Name:          plan.Name.ValueString(),
		Size:          int(plan.SizeGB.ValueInt64()) * cloudxino.GiB,
		Region:        optString(plan.Region),
		ProjectId:     optString(plan.ProjectID),
		Mc2InstanceId: optString(plan.ServerID),
	})
	if err != nil {
		apiError(&resp.Diagnostics, "create the volume", err)
		return
	}
	plan.ID = types.StringValue(v.Id)
	ready, err := r.wait(ctx, v.Id, timeout)
	if ready != nil {
		plan.fill(ready)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	if err != nil {
		apiError(&resp.Diagnostics, "create the volume", err)
	}
}

func (r *volumeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state volumeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v, err := r.client.Volumes.Get(ctx, state.ID.ValueString())
	if cloudxino.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read the volume", err)
		return
	}
	state.fill(v)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *volumeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state volumeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, d := plan.Timeouts.Update(ctx, volumeTimeout)
	resp.Diagnostics.Append(d...)
	id := state.ID.ValueString()
	from, to := state.ServerID.ValueString(), plan.ServerID.ValueString()
	if from != to {
		if from != "" {
			if err := r.client.Volumes.Detach(ctx, id); err != nil {
				apiError(&resp.Diagnostics, "detach the volume", err)
				return
			}
			if _, err := r.wait(ctx, id, timeout); err != nil {
				apiError(&resp.Diagnostics, "detach the volume", err)
				return
			}
		}
		if to != "" {
			if err := r.client.Volumes.Attach(ctx, id, to); err != nil {
				apiError(&resp.Diagnostics, "attach the volume", err)
				return
			}
		}
	}
	v, err := r.wait(ctx, id, timeout)
	if err != nil {
		apiError(&resp.Diagnostics, "attach the volume", err)
		return
	}
	plan.fill(v)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *volumeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state volumeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	timeout, d := state.Timeouts.Delete(ctx, volumeTimeout)
	resp.Diagnostics.Append(d...)
	id := state.ID.ValueString()
	opts := &cloudxino.WaitOptions{Interval: waitInterval, Timeout: timeout}
	if !state.ServerID.IsNull() && state.ServerID.ValueString() != "" {
		if err := r.client.Volumes.Detach(ctx, id); err != nil && !cloudxino.IsNotFound(err) {
			apiError(&resp.Diagnostics, "detach the volume", err)
			return
		}
		if _, err := r.client.Volumes.WaitReady(ctx, id, opts); err != nil && !cloudxino.IsNotFound(err) {
			apiError(&resp.Diagnostics, "detach the volume", err)
			return
		}
	}
	if err := r.client.Volumes.Delete(ctx, id); err != nil {
		if !cloudxino.IsNotFound(err) {
			apiError(&resp.Diagnostics, "delete the volume", err)
		}
		return
	}
	if err := r.client.Volumes.WaitDeleted(ctx, id, opts); err != nil {
		apiError(&resp.Diagnostics, "delete the volume", err)
	}
}

func (r *volumeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// --- data source cloudxino_volume ----------------------------------------------------------------

type volumeDataSource struct{ dataSourceBase }

type volumeDSModel struct {
	ID       types.String `tfsdk:"id"`
	Name     types.String `tfsdk:"name"`
	SizeGB   types.Int64  `tfsdk:"size_gb"`
	Region   types.String `tfsdk:"region"`
	ServerID types.String `tfsdk:"server_id"`
	Status   types.String `tfsdk:"status"`
	Device   types.String `tfsdk:"device"`
}

func newVolumeDataSource() datasource.DataSource { return &volumeDataSource{} }

func (d *volumeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_volume"
}

func (d *volumeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		Description: "A volume of the team, by `name` or `id`.",
		Attributes: map[string]dschema.Attribute{
			"id":        dschema.StringAttribute{Optional: true, Computed: true},
			"name":      dschema.StringAttribute{Optional: true, Computed: true},
			"size_gb":   dschema.Int64Attribute{Computed: true},
			"region":    dschema.StringAttribute{Computed: true},
			"server_id": dschema.StringAttribute{Computed: true, Description: "The server it is attached to; null when detached."},
			"status":    dschema.StringAttribute{Computed: true},
			"device":    dschema.StringAttribute{Computed: true},
		},
	}
}

func (d *volumeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m volumeDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var v *cloudxino.Volume
	if !m.ID.IsNull() {
		got, err := d.client.Volumes.Get(ctx, m.ID.ValueString())
		if err != nil {
			apiError(&resp.Diagnostics, "read the volume", err)
			return
		}
		v = got
	} else {
		if m.Name.IsNull() {
			resp.Diagnostics.AddError("Which volume?", "Set name or id.")
			return
		}
		all, err := d.client.Volumes.List(ctx, nil)
		if err != nil {
			apiError(&resp.Diagnostics, "list volumes", err)
			return
		}
		var found []cloudxino.Volume
		for _, x := range all {
			if x.Name == m.Name.ValueString() {
				found = append(found, x)
			}
		}
		if len(found) != 1 {
			resp.Diagnostics.AddError("Volume not found", fmt.Sprintf("The team has %d volumes named %q; use id.", len(found), m.Name.ValueString()))
			return
		}
		v = &found[0]
	}
	m.ID = types.StringValue(v.Id)
	m.Name = types.StringValue(v.Name)
	m.SizeGB = types.Int64Value(v.Size / cloudxino.GiB)
	m.Region = strValueOrEmpty(v.Region)
	m.ServerID = strValue(v.Mc2InstanceId)
	m.Status = types.StringValue(v.Status)
	m.Device = strValueOrEmpty(v.Device)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}
