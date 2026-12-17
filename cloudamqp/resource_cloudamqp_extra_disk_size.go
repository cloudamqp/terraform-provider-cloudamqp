package cloudamqp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cloudamqp/terraform-provider-cloudamqp/api"
	models "github.com/cloudamqp/terraform-provider-cloudamqp/api/models/instance"
	"github.com/cloudamqp/terraform-provider-cloudamqp/api/models/instance/node"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var (
	_ resource.Resource              = &extraDiskSizeResource{}
	_ resource.ResourceWithConfigure = &extraDiskSizeResource{}
)

type extraDiskSizeResource struct {
	client *api.API
}

func NewExtraDiskSizeResource() resource.Resource {
	return &extraDiskSizeResource{}
}

type extraDiskSizeResourceModel struct {
	ID            types.String `tfsdk:"id"`
	InstanceID    types.Int64  `tfsdk:"instance_id"`
	ExtraDiskSize types.Int64  `tfsdk:"extra_disk_size"`
	AllowDowntime types.Bool   `tfsdk:"allow_downtime"`
	Sleep         types.Int64  `tfsdk:"sleep"`
	Timeout       types.Int64  `tfsdk:"timeout"`
	Nodes         types.List   `tfsdk:"nodes"`
}

var extraDiskNodeObjectType = types.ObjectType{
	AttrTypes: map[string]attr.Type{
		"name":                 types.StringType,
		"disk_size":            types.Int64Type,
		"additional_disk_size": types.Int64Type,
	},
}

func (r *extraDiskSizeResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "cloudamqp_extra_disk_size"
}

func (r *extraDiskSizeResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Resize additional disk for an instance and wait until all nodes are configured.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Resource identifier (same as instance_id)",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"instance_id": schema.Int64Attribute{
				Required:    true,
				Description: "Instance identifier",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
			},
			"extra_disk_size": schema.Int64Attribute{
				Required:    true,
				Description: "Extra disk size in GB. Valid values: 0, 25, 50, 100, 250, 500, 1000, 2000",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
				Validators: []validator.Int64{
					int64validator.OneOf(0, 25, 50, 100, 250, 500, 1000, 2000),
				},
			},
			"allow_downtime": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(extraDiskDefaultAllowDowntime),
				Description: "When resizing disk, allow cluster downtime to do so",
			},
			"sleep": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(extraDiskDefaultSleep),
				Description: "Sleep time in seconds between retries for disk resize polling",
			},
			"timeout": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(extraDiskDefaultTimeout),
				Description: "Timeout in seconds for the resize request and for reading the nodes. Waiting for all nodes to be configured has its own limit of 3 hours",
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
			"nodes": schema.ListAttribute{
				Computed:    true,
				Description: "Nodes and resulting disk sizes",
				PlanModifiers: []planmodifier.List{
					listplanmodifier.UseStateForUnknown(),
				},
				ElementType: extraDiskNodeObjectType,
			},
		},
	}
}

func (r *extraDiskSizeResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*api.API)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data Type",
			fmt.Sprintf("Expected *api.API, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	r.client = client
}

func (r *extraDiskSizeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan extraDiskSizeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.applyResize(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("Error Resizing Extra Disk", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *extraDiskSizeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state extraDiskSizeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// State written before v1.25.0 has no allow_downtime, sleep or timeout, and defaults only
	// apply to plans. A null timeout would read as 0 and expire the context at once.
	if state.AllowDowntime.IsNull() {
		state.AllowDowntime = types.BoolValue(extraDiskDefaultAllowDowntime)
	}
	if state.Sleep.IsNull() {
		state.Sleep = types.Int64Value(extraDiskDefaultSleep)
	}
	if state.Timeout.IsNull() {
		state.Timeout = types.Int64Value(extraDiskDefaultTimeout)
	}

	// callWithRetry only retries 429, 503 and backend timeouts with a deadline
	timeoutCtx, cancel := context.WithTimeout(ctx, time.Duration(state.Timeout.ValueInt64())*time.Second)
	defer cancel()

	data, err := r.client.ListNodes(timeoutCtx, state.InstanceID.ValueInt64())
	if err != nil {
		resp.Diagnostics.AddError("Error Reading Extra Disk State", err.Error())
		return
	}

	// Resource drift: instance not found (404 or 410), trigger re-creation
	if data == nil {
		tflog.Info(ctx, fmt.Sprintf("instance not found (404 or 410), extra disk will be recreated: %d", state.InstanceID.ValueInt64()))
		resp.State.RemoveResource(ctx)
		return
	}

	state.Nodes = extraDiskNodesValue(data)
	state.ID = types.StringValue(state.InstanceID.String())

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *extraDiskSizeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state extraDiskSizeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// instance_id and extra_disk_size require replace, so only allow_downtime, sleep or timeout
	// changed. They only matter for the next resize, nothing to send to the backend.
	tflog.Info(ctx, fmt.Sprintf("only options changed for extra disk on instance %d, skipping API call", plan.InstanceID.ValueInt64()))
	plan.ID = state.ID
	plan.Nodes = state.Nodes
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *extraDiskSizeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	// No delete route exists in backend; this resource is state-only on destroy.
	resp.State.RemoveResource(ctx)
}

const (
	extraDiskDefaultAllowDowntime = false
	extraDiskDefaultSleep         = 30
	extraDiskDefaultTimeout       = 1800
)

// extraDiskWaitTimeout is how long to wait for all nodes to be configured after a resize. A swap
// copies all data to a new disk one node at a time, recommended minimum for a cluster is 3 hours.
const extraDiskWaitTimeout = 3 * time.Hour

func (r *extraDiskSizeResource) applyResize(ctx context.Context, plan *extraDiskSizeResourceModel) error {
	instanceID := plan.InstanceID.ValueInt64()
	params := models.ExtraDiskRequest{
		ExtraDisk:     plan.ExtraDiskSize.ValueInt64(),
		AllowDowntime: plan.AllowDowntime.ValueBool(),
	}

	// timeout only covers the resize request and its retries, like SDK v2
	putCtx, cancelPut := context.WithTimeout(ctx, time.Duration(plan.Timeout.ValueInt64())*time.Second)
	defer cancelPut()
	if _, err := r.client.ResizeDisk(putCtx, instanceID, params, plan.Sleep.ValueInt64()); err != nil {
		return fmt.Errorf("could not resize extra disk for instance %d: %w", instanceID, err)
	}

	waitCtx, cancelWait := context.WithTimeout(ctx, extraDiskWaitTimeout)
	defer cancelWait()
	// sleep = 0 is allowed like SDK v2, but must not poll for 3 hours without a pause
	pollSleep := max(plan.Sleep.ValueInt64(), 1)
	if err := r.client.PollAllNodesConfigured(waitCtx, instanceID, 1, pollSleep); err != nil {
		return fmt.Errorf("could not resize extra disk for instance %d: %w", instanceID, err)
	}

	plan.ID = types.StringValue(plan.InstanceID.String())

	readCtx, cancelRead := context.WithTimeout(ctx, time.Duration(plan.Timeout.ValueInt64())*time.Second)
	defer cancelRead()
	data, err := r.client.ListNodes(readCtx, instanceID)
	if err != nil {
		return fmt.Errorf("could not read nodes after resize for instance %d: %w", plan.InstanceID.ValueInt64(), err)
	}

	// 404 or 410 also passes the resize and the wait, without nodes there is nothing to verify
	if len(data) == 0 {
		return fmt.Errorf("could not resize extra disk for instance %d: instance not found", instanceID)
	}

	// An aborted resize also marks the nodes as configured, but keeps their old disk size
	var mismatches []string
	for _, node := range data {
		if node.AdditionalDiskSize != params.ExtraDisk {
			mismatches = append(mismatches, fmt.Sprintf("node %s has %d", node.Name, node.AdditionalDiskSize))
		}
	}
	if len(mismatches) > 0 {
		return fmt.Errorf("disk resize did not complete for instance %d: requested extra_disk_size %d, but %s. "+
			"The backend may have aborted the resize", instanceID, params.ExtraDisk, strings.Join(mismatches, ", "))
	}

	plan.Nodes = extraDiskNodesValue(data)

	return nil
}

func extraDiskNodesValue(data []node.NodeResponse) types.List {
	nodeValues := make([]attr.Value, len(data))
	for i, n := range data {
		nodeValues[i] = types.ObjectValueMust(
			extraDiskNodeObjectType.AttrTypes,
			map[string]attr.Value{
				"name":                 types.StringValue(n.Name),
				"disk_size":            types.Int64Value(n.DiskSize),
				"additional_disk_size": types.Int64Value(n.AdditionalDiskSize),
			},
		)
	}
	return types.ListValueMust(extraDiskNodeObjectType, nodeValues)
}
