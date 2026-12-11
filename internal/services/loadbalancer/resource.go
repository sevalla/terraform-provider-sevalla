package loadbalancer

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/sevalla/terraform-provider-sevalla/internal/client"
)

var (
	_ resource.Resource                   = &loadBalancerResource{}
	_ resource.ResourceWithConfigure      = &loadBalancerResource{}
	_ resource.ResourceWithImportState    = &loadBalancerResource{}
	_ resource.ResourceWithValidateConfig = &loadBalancerResource{}
)

type loadBalancerResource struct {
	client *client.SevallaClient
}

func NewResource() resource.Resource {
	return &loadBalancerResource{}
}

func (r *loadBalancerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_load_balancer"
}

func (r *loadBalancerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages a Sevalla load balancer.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description: "The unique identifier of the load balancer.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"display_name": schema.StringAttribute{
				Description: "The display name of the load balancer (2-64 characters).",
				Required:    true,
				Validators:  []validator.String{stringvalidator.LengthBetween(2, 64)},
			},
			"type": schema.StringAttribute{
				Description: "The routing type: `DEFAULT` (round-robin or weighted routing) or `GEO` (routing by client location). Defaults to `DEFAULT`.",
				Optional:    true,
				Computed:    true,
				Validators:  []validator.String{stringvalidator.OneOf("DEFAULT", "GEO")},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				Description: "The ID of the project to group the load balancer under. Removing it removes the load balancer from the project.",
				Optional:    true,
			},
			"failover": schema.SingleNestedAttribute{
				Description: "Failover settings: health rules that take a failing destination out of rotation and send its traffic to the healthy destinations, or to backup destinations. Terraform manages failover only while this block is set: without it, settings made elsewhere (for example in the dashboard) are neither read nor changed, and removing the block leaves the stored settings as they are. Set `enabled = false` to turn failover off.",
				Optional:    true,
				Attributes: map[string]schema.Attribute{
					"enabled": schema.BoolAttribute{
						Description: "Whether failover is active. Set to `false` to keep the rules without applying them. Enabling needs at least one rule.",
						Required:    true,
					},
					"rules": schema.ListNestedAttribute{
						Description: "Health rules evaluated per destination, at most 10. The list replaces the stored rules as a whole.",
						Required:    true,
						Validators:  []validator.List{listvalidator.SizeAtMost(10)},
						NestedObject: schema.NestedAttributeObject{
							Attributes: map[string]schema.Attribute{
								"id": schema.StringAttribute{
									Description: "Identifier of the rule, unique within the load balancer. Generated when not set. Rules without an `id` keep the identifier stored at the same position in the list, so set it when you reorder or remove rules. `built-in` is reserved.",
									Optional:    true,
									Computed:    true,
									Validators:  []validator.String{stringvalidator.LengthBetween(1, 64), stringvalidator.NoneOf("built-in")},
									PlanModifiers: []planmodifier.String{
										// A rule added to the list has no prior id and must stay unknown for the API to fill in.
										stringplanmodifier.UseNonNullStateForUnknown(),
									},
								},
								"mode": schema.StringAttribute{
									Description: "What the rule does when it trips: `OBSERVE` evaluates it without changing traffic, `ENFORCE` takes the failing destination out of rotation until it recovers.",
									Required:    true,
									Validators:  []validator.String{stringvalidator.OneOf("OBSERVE", "ENFORCE")},
								},
								"metric": schema.StringAttribute{
									Description: "What the rule measures per destination: `STATUS_SHARE` is the share of requests whose outcome is in `match`, `SLOW_SHARE` the share of requests slower than `slower_than_ms` to send response headers.",
									Required:    true,
									Validators:  []validator.String{stringvalidator.OneOf("STATUS_SHARE", "SLOW_SHARE")},
								},
								"match": schema.ListAttribute{
									Description: "Outcomes a `STATUS_SHARE` rule counts: a status code (`503`), a status class (`5xx`) or `unreachable`. Required for `STATUS_SHARE`, not set for `SLOW_SHARE`.",
									Optional:    true,
									ElementType: types.StringType,
									Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
								},
								"slower_than_ms": schema.Int64Attribute{
									Description: "Latency threshold in milliseconds for a `SLOW_SHARE` rule: 250, 500, 1000, 2000, 3000, 5000, 10000 or 30000. Required for `SLOW_SHARE`, not set for `STATUS_SHARE`.",
									Optional:    true,
									Validators:  []validator.Int64{int64validator.OneOf(250, 500, 1000, 2000, 3000, 5000, 10000, 30000)},
								},
								"above_pct": schema.Float64Attribute{
									Description: "The rule trips when the measured share is at or above this percentage (1-100).",
									Required:    true,
									Validators:  []validator.Float64{float64validator.Between(1, 100)},
								},
								"window_s": schema.Int64Attribute{
									Description: "Time window in seconds over which the share is measured: 60, 300, 900 or 3600.",
									Required:    true,
									Validators:  []validator.Int64{int64validator.OneOf(60, 300, 900, 3600)},
								},
							},
						},
					},
				},
			},
			// Computed-only attributes
			"name": schema.StringAttribute{
				Description: "The system-generated name of the load balancer.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"company_id": schema.StringAttribute{
				Description: "The company ID that owns the load balancer.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				Description: "The timestamp when the load balancer was created.",
				Computed:    true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				Description: "The timestamp when the load balancer was last updated.",
				Computed:    true,
			},
		},
	}
}

func (r *loadBalancerResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var failover types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("failover"), &failover)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(validateFailover(ctx, failover)...)
}

func (r *loadBalancerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	c, ok := req.ProviderData.(*client.SevallaClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *client.SevallaClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}

	r.client = c
}

func (r *loadBalancerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan LoadBalancerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	createReq := buildCreateRequest(&plan)

	lb, err := r.client.CreateLoadBalancer(ctx, createReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Creating Load Balancer",
			"Could not create load balancer, unexpected error: "+err.Error(),
		)
		return
	}

	// The create endpoint takes no failover, so it is set with an update right after.
	if isKnown(plan.Failover) {
		id := lb.ID
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
		failover, diags := expandFailover(ctx, plan.Failover)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		lb, err = r.client.UpdateLoadBalancer(ctx, id, &client.UpdateLoadBalancerRequest{Failover: failover})
		if err != nil {
			resp.Diagnostics.AddError(
				"Error Configuring Load Balancer Failover",
				"Created load balancer ID "+id+" but could not configure its failover: "+err.Error(),
			)
			return
		}
	}

	resp.Diagnostics.Append(flattenManagedLoadBalancer(ctx, lb, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *loadBalancerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state LoadBalancerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	lb, err := r.client.GetLoadBalancer(ctx, state.ID.ValueString())
	if err != nil {
		if client.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}

		resp.Diagnostics.AddError(
			"Error Reading Load Balancer",
			"Could not read load balancer ID "+state.ID.ValueString()+": "+err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(flattenManagedLoadBalancer(ctx, lb, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *loadBalancerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan LoadBalancerResourceModel
	var state LoadBalancerResourceModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	updateReq, diags := buildUpdateRequest(ctx, &plan, &state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var lb *client.LoadBalancer
	var err error
	if *updateReq == (client.UpdateLoadBalancerRequest{}) {
		// Only the management of failover changed (its block was removed), so there is nothing to send.
		lb, err = r.client.GetLoadBalancer(ctx, state.ID.ValueString())
	} else {
		lb, err = r.client.UpdateLoadBalancer(ctx, state.ID.ValueString(), updateReq)
	}
	if err != nil {
		resp.Diagnostics.AddError(
			"Error Updating Load Balancer",
			"Could not update load balancer ID "+state.ID.ValueString()+": "+err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(flattenManagedLoadBalancer(ctx, lb, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *loadBalancerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state LoadBalancerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	err := r.client.DeleteLoadBalancer(ctx, state.ID.ValueString())
	if err != nil && !client.IsNotFound(err) {
		resp.Diagnostics.AddError(
			"Error Deleting Load Balancer",
			"Could not delete load balancer ID "+state.ID.ValueString()+": "+err.Error(),
		)
		return
	}
}

func (r *loadBalancerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// flattenManagedLoadBalancer keeps failover null while the configuration does not manage it.
func flattenManagedLoadBalancer(ctx context.Context, lb *client.LoadBalancer, model *LoadBalancerResourceModel) diag.Diagnostics {
	managed := !model.Failover.IsNull()
	diags := flattenLoadBalancer(ctx, lb, model)
	if !managed {
		model.Failover = types.ObjectNull(failoverAttrTypes)
	}
	return diags
}
