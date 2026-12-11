package loadbalancer

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/sevalla/terraform-provider-sevalla/internal/client"
)

var (
	_ resource.Resource                = &loadBalancerDestinationResource{}
	_ resource.ResourceWithConfigure   = &loadBalancerDestinationResource{}
	_ resource.ResourceWithImportState = &loadBalancerDestinationResource{}
	_ resource.ResourceWithModifyPlan  = &loadBalancerDestinationResource{}
)

type loadBalancerDestinationResource struct {
	client *client.SevallaClient
}

type LoadBalancerDestinationResourceModel struct {
	ID             types.String  `tfsdk:"id"`
	LoadBalancerID types.String  `tfsdk:"load_balancer_id"`
	ServiceType    types.String  `tfsdk:"service_type"`
	ServiceID      types.String  `tfsdk:"service_id"`
	Weight         types.Int64   `tfsdk:"weight"`
	URL            types.String  `tfsdk:"url"`
	Latitude       types.Float64 `tfsdk:"latitude"`
	Longitude      types.Float64 `tfsdk:"longitude"`
	IsEnabled      types.Bool    `tfsdk:"is_enabled"`
	IsBackup       types.Bool    `tfsdk:"is_backup"`
	CreatedAt      types.String  `tfsdk:"created_at"`
	UpdatedAt      types.String  `tfsdk:"updated_at"`
}

func NewDestinationResource() resource.Resource {
	return &loadBalancerDestinationResource{}
}

func (r *loadBalancerDestinationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_load_balancer_destination"
}

func (r *loadBalancerDestinationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a destination for a Sevalla load balancer.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The unique identifier of the destination.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"load_balancer_id": schema.StringAttribute{
				Description: "The ID of the load balancer.",
				Required:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"service_type": schema.StringAttribute{
				Description: "The type of the backing service. Valid values: `APP`, `STATIC_SITE`, `OBJECT_STORAGE`, `LOAD_BALANCER`, `EXTERNAL`.",
				Required:    true,
				Validators:  []validator.String{stringvalidator.OneOf("APP", "STATIC_SITE", "OBJECT_STORAGE", "EXTERNAL", "LOAD_BALANCER")},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"service_id": schema.StringAttribute{
				Description: "The ID of the backing service. Required for every type except `EXTERNAL`, where it must not be set.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"weight": schema.Int64Attribute{
				Description: "The traffic weight for weighted routing (0-100). Higher values receive proportionally more traffic.",
				Optional:    true,
				Computed:    true,
				Validators:  []validator.Int64{int64validator.Between(0, 100)},
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"url": schema.StringAttribute{
				Description: "The URL of an `EXTERNAL` destination. For the other types the API sets the URL from the service's active domain; a value set here is only a fallback used while the service has no active domain, and setting it for a service that has one makes the apply fail with an inconsistent result.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"latitude": schema.Float64Attribute{
				Description: "The latitude for GEO routing (-90 to 90).",
				Optional:    true,
				Computed:    true,
				Validators:  []validator.Float64{float64validator.Between(-90, 90)},
				PlanModifiers: []planmodifier.Float64{
					float64planmodifier.UseStateForUnknown(),
				},
			},
			"longitude": schema.Float64Attribute{
				Description: "The longitude for GEO routing (-180 to 180).",
				Optional:    true,
				Computed:    true,
				Validators:  []validator.Float64{float64validator.Between(-180, 180)},
				PlanModifiers: []planmodifier.Float64{
					float64planmodifier.UseStateForUnknown(),
				},
			},
			"is_enabled": schema.BoolAttribute{
				Description: "Whether the destination receives traffic. Defaults to `true`.",
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"is_backup": schema.BoolAttribute{
				Description: "Whether the destination is a backup. A backup gets no traffic while any primary (non-backup) destination is enabled. With failover enabled, backups also take over when every primary has been taken out of rotation by an `ENFORCE` rule. Defaults to `false`: Terraform owns this flag, so a destination made a backup elsewhere (for example in the dashboard) without `is_backup` in the configuration is set back to primary on the next apply.",
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
			},
			"created_at": schema.StringAttribute{
				Description: "The timestamp when the destination was created.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Description: "The timestamp when the destination was last updated.",
				Computed:    true,
			},
		},
	}
}

func (r *loadBalancerDestinationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	c, ok := req.ProviderData.(*client.SevallaClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.SevallaClient, got: %T.", req.ProviderData),
		)
		return
	}

	r.client = c
}

func (r *loadBalancerDestinationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan LoadBalancerDestinationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	lbID := plan.LoadBalancerID.ValueString()
	createReq := &client.CreateLoadBalancerDestinationRequest{
		ServiceType: plan.ServiceType.ValueString(),
	}
	if !plan.ServiceID.IsNull() && !plan.ServiceID.IsUnknown() {
		createReq.ServiceID = plan.ServiceID.ValueString()
	}
	if !plan.Weight.IsNull() && !plan.Weight.IsUnknown() {
		v := int(plan.Weight.ValueInt64())
		createReq.Weight = &v
	}
	if !plan.URL.IsNull() && !plan.URL.IsUnknown() {
		v := plan.URL.ValueString()
		createReq.URL = &v
	}
	if !plan.Latitude.IsNull() && !plan.Latitude.IsUnknown() {
		v := plan.Latitude.ValueFloat64()
		createReq.Latitude = &v
	}
	if !plan.Longitude.IsNull() && !plan.Longitude.IsUnknown() {
		v := plan.Longitude.ValueFloat64()
		createReq.Longitude = &v
	}
	if isKnown(plan.IsBackup) {
		createReq.IsBackup = plan.IsBackup.ValueBoolPointer()
	}
	dest, err := r.client.CreateLoadBalancerDestination(ctx, lbID, createReq)
	if err != nil {
		resp.Diagnostics.AddError("Error Creating Load Balancer Destination", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("load_balancer_id"), lbID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), dest.ID)...)

	dest, err = r.setEnabled(ctx, lbID, dest, plan.IsEnabled)
	if err != nil {
		resp.Diagnostics.AddError("Error Updating Load Balancer Destination", err.Error())
		return
	}

	flattenLBDestination(dest, &plan)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *loadBalancerDestinationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state LoadBalancerDestinationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	found, err := r.client.GetLoadBalancerDestination(ctx, state.LoadBalancerID.ValueString(), state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error Reading Load Balancer Destination", err.Error())
		return
	}

	flattenLBDestination(found, &state)

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update changes weight, url, coordinates and is_backup in place and toggles is_enabled;
// the load balancer and the service force replacement.
func (r *loadBalancerDestinationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state LoadBalancerDestinationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	lbID := state.LoadBalancerID.ValueString()
	var dest *client.LoadBalancerDestination
	var err error
	if patch := buildDestinationUpdateRequest(&plan, &state); patch != nil {
		dest, err = r.client.UpdateLoadBalancerDestination(ctx, lbID, state.ID.ValueString(), patch)
	} else {
		dest, err = r.client.GetLoadBalancerDestination(ctx, lbID, state.ID.ValueString())
	}
	if err == nil {
		dest, err = r.setEnabled(ctx, lbID, dest, plan.IsEnabled)
	}
	if err != nil {
		resp.Diagnostics.AddError("Error Updating Load Balancer Destination", err.Error())
		return
	}

	flattenLBDestination(dest, &plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// ModifyPlan marks url and coordinates the configuration leaves out as unknown when a
// service destination may be patched: the API derives them again from the service then.
// A value still unknown at plan time may turn into a patch at apply, and only unknown
// values may change between the two.
func (r *loadBalancerDestinationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state, config LoadBalancerDestinationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || plan.ServiceType.ValueString() == "EXTERNAL" {
		return
	}
	mayPatch := buildDestinationUpdateRequest(&plan, &state) != nil || plan.Weight.IsUnknown() || plan.URL.IsUnknown() ||
		plan.Latitude.IsUnknown() || plan.Longitude.IsUnknown() || plan.IsBackup.IsUnknown()
	if !mayPatch {
		return
	}
	if config.URL.IsNull() {
		plan.URL = types.StringUnknown()
	}
	if config.Latitude.IsNull() {
		plan.Latitude = types.Float64Unknown()
	}
	if config.Longitude.IsNull() {
		plan.Longitude = types.Float64Unknown()
	}
	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

// buildDestinationUpdateRequest returns the configured fields that differ from the state,
// or nil when none does.
func buildDestinationUpdateRequest(plan, state *LoadBalancerDestinationResourceModel) *client.UpdateLoadBalancerDestinationRequest {
	req := client.UpdateLoadBalancerDestinationRequest{}
	if isKnown(plan.Weight) && !plan.Weight.Equal(state.Weight) {
		v := int(plan.Weight.ValueInt64())
		req.Weight = &v
	}
	if isKnown(plan.URL) && !plan.URL.Equal(state.URL) {
		req.URL = plan.URL.ValueStringPointer()
	}
	if isKnown(plan.Latitude) && !plan.Latitude.Equal(state.Latitude) {
		req.Latitude = plan.Latitude.ValueFloat64Pointer()
	}
	if isKnown(plan.Longitude) && !plan.Longitude.Equal(state.Longitude) {
		req.Longitude = plan.Longitude.ValueFloat64Pointer()
	}
	if isKnown(plan.IsBackup) && !plan.IsBackup.Equal(state.IsBackup) {
		req.IsBackup = plan.IsBackup.ValueBoolPointer()
	}
	if req == (client.UpdateLoadBalancerDestinationRequest{}) {
		return nil
	}
	return &req
}

// setEnabled toggles the destination when its enabled state differs from
// want, which is skipped when want is unknown (not configured).
func (r *loadBalancerDestinationResource) setEnabled(ctx context.Context, lbID string, dest *client.LoadBalancerDestination, want types.Bool) (*client.LoadBalancerDestination, error) {
	if want.IsUnknown() || want.IsNull() || want.ValueBool() == dest.IsEnabled {
		return dest, nil
	}
	if err := r.client.ToggleLoadBalancerDestination(ctx, lbID, dest.ID); err != nil {
		return nil, fmt.Errorf("could not toggle destination %s: %w", dest.ID, err)
	}
	return r.client.GetLoadBalancerDestination(ctx, lbID, dest.ID)
}

func (r *loadBalancerDestinationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state LoadBalancerDestinationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteLoadBalancerDestination(ctx, state.LoadBalancerID.ValueString(), state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError("Error Deleting Load Balancer Destination", err.Error())
		return
	}
}

func (r *loadBalancerDestinationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Expected import ID in format 'load_balancer_id/destination_id', got: %s", req.ID),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("load_balancer_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}

func flattenLBDestination(dest *client.LoadBalancerDestination, model *LoadBalancerDestinationResourceModel) {
	model.ID = types.StringValue(dest.ID)
	if dest.ServiceID != nil {
		model.ServiceID = types.StringValue(*dest.ServiceID)
	} else {
		model.ServiceID = types.StringNull()
	}
	model.IsEnabled = types.BoolValue(dest.IsEnabled)
	model.IsBackup = types.BoolValue(dest.IsBackup)

	if dest.ServiceType != nil {
		model.ServiceType = types.StringValue(*dest.ServiceType)
	} else {
		model.ServiceType = types.StringNull()
	}
	if dest.Weight != nil {
		model.Weight = types.Int64Value(int64(*dest.Weight))
	} else {
		model.Weight = types.Int64Null()
	}
	if dest.URL != nil {
		model.URL = types.StringValue(*dest.URL)
	} else {
		model.URL = types.StringNull()
	}
	if dest.Latitude != nil {
		model.Latitude = types.Float64Value(*dest.Latitude)
	} else {
		model.Latitude = types.Float64Null()
	}
	if dest.Longitude != nil {
		model.Longitude = types.Float64Value(*dest.Longitude)
	} else {
		model.Longitude = types.Float64Null()
	}
	if dest.CreatedAt != nil {
		model.CreatedAt = types.StringValue(*dest.CreatedAt)
	} else {
		model.CreatedAt = types.StringNull()
	}
	if dest.UpdatedAt != nil {
		model.UpdatedAt = types.StringValue(*dest.UpdatedAt)
	} else {
		model.UpdatedAt = types.StringNull()
	}
}
