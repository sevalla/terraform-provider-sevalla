package loadbalancer

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/sevalla/terraform-provider-sevalla/internal/client"
)

// LoadBalancerResourceModel is the Terraform state model for the sevalla_load_balancer resource.
type LoadBalancerResourceModel struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	Type        types.String `tfsdk:"type"`
	ProjectID   types.String `tfsdk:"project_id"`
	Failover    types.Object `tfsdk:"failover"`
	Name        types.String `tfsdk:"name"`
	CompanyID   types.String `tfsdk:"company_id"`
	CreatedAt   types.String `tfsdk:"created_at"`
	UpdatedAt   types.String `tfsdk:"updated_at"`
}

type failoverModel struct {
	Enabled types.Bool          `tfsdk:"enabled"`
	Rules   []failoverRuleModel `tfsdk:"rules"`
}

type failoverRuleModel struct {
	ID           types.String  `tfsdk:"id"`
	Mode         types.String  `tfsdk:"mode"`
	Metric       types.String  `tfsdk:"metric"`
	Match        types.List    `tfsdk:"match"`
	SlowerThanMs types.Int64   `tfsdk:"slower_than_ms"`
	AbovePct     types.Float64 `tfsdk:"above_pct"`
	WindowS      types.Int64   `tfsdk:"window_s"`
}

var failoverRuleAttrTypes = map[string]attr.Type{
	"id":             types.StringType,
	"mode":           types.StringType,
	"metric":         types.StringType,
	"match":          types.ListType{ElemType: types.StringType},
	"slower_than_ms": types.Int64Type,
	"above_pct":      types.Float64Type,
	"window_s":       types.Int64Type,
}

var failoverAttrTypes = map[string]attr.Type{
	"enabled": types.BoolType,
	"rules":   types.ListType{ElemType: types.ObjectType{AttrTypes: failoverRuleAttrTypes}},
}

// LoadBalancerListItemModel is the Terraform state model for items in the sevalla_load_balancers data source.
type LoadBalancerListItemModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	DisplayName types.String `tfsdk:"display_name"`
	Type        types.String `tfsdk:"type"`
	ProjectID   types.String `tfsdk:"project_id"`
	CompanyID   types.String `tfsdk:"company_id"`
	CreatedAt   types.String `tfsdk:"created_at"`
	UpdatedAt   types.String `tfsdk:"updated_at"`
}

// LoadBalancerListDataSourceModel is the top-level model for the sevalla_load_balancers data source.
type LoadBalancerListDataSourceModel struct {
	LoadBalancers []LoadBalancerListItemModel `tfsdk:"load_balancers"`
}

// flattenLoadBalancer maps a client.LoadBalancer to the Terraform resource model.
func flattenLoadBalancer(ctx context.Context, lb *client.LoadBalancer, model *LoadBalancerResourceModel) diag.Diagnostics {
	var diags diag.Diagnostics

	model.ID = types.StringValue(lb.ID)
	model.Name = types.StringValue(lb.Name)
	model.DisplayName = types.StringValue(lb.DisplayName)
	model.CreatedAt = types.StringValue(lb.CreatedAt)
	model.UpdatedAt = types.StringValue(lb.UpdatedAt)

	// Nullable string fields
	model.CompanyID = optionalString(lb.CompanyID)
	model.ProjectID = optionalString(lb.ProjectID)
	model.Type = types.StringValue(lb.Type)

	model.Failover, diags = flattenFailover(ctx, lb.Failover)

	return diags
}

func flattenFailover(ctx context.Context, failover *client.LoadBalancerFailover) (types.Object, diag.Diagnostics) {
	if failover == nil {
		return types.ObjectNull(failoverAttrTypes), nil
	}
	model := failoverModel{Enabled: types.BoolValue(failover.Enabled), Rules: []failoverRuleModel{}}
	for _, rule := range failover.Rules {
		slowerThanMs := types.Int64Null()
		if rule.SlowerThanMs != nil {
			slowerThanMs = types.Int64Value(int64(*rule.SlowerThanMs))
		}
		match := types.ListNull(types.StringType)
		if rule.Match != nil {
			var diags diag.Diagnostics
			match, diags = types.ListValueFrom(ctx, types.StringType, rule.Match)
			if diags.HasError() {
				return types.ObjectNull(failoverAttrTypes), diags
			}
		}
		model.Rules = append(model.Rules, failoverRuleModel{
			ID:           optionalString(rule.ID),
			Mode:         types.StringValue(rule.Mode),
			Metric:       types.StringValue(rule.Metric),
			Match:        match,
			SlowerThanMs: slowerThanMs,
			AbovePct:     types.Float64Value(rule.AbovePct),
			WindowS:      types.Int64Value(int64(rule.WindowS)),
		})
	}
	return types.ObjectValueFrom(ctx, failoverAttrTypes, model)
}

// expandFailover turns a known failover plan value into the request body; rule ids
// that are still unknown are left out so the API generates them.
func expandFailover(ctx context.Context, value types.Object) (*client.LoadBalancerFailover, diag.Diagnostics) {
	var model failoverModel
	diags := value.As(ctx, &model, basetypes.ObjectAsOptions{})
	if diags.HasError() {
		return nil, diags
	}
	failover := &client.LoadBalancerFailover{Enabled: model.Enabled.ValueBool(), Rules: []client.LoadBalancerFailoverRule{}}
	for _, rule := range model.Rules {
		out := client.LoadBalancerFailoverRule{
			Mode:     rule.Mode.ValueString(),
			Metric:   rule.Metric.ValueString(),
			AbovePct: rule.AbovePct.ValueFloat64(),
			WindowS:  int(rule.WindowS.ValueInt64()),
		}
		if isKnown(rule.Match) {
			diags.Append(rule.Match.ElementsAs(ctx, &out.Match, false)...)
		}
		if !rule.ID.IsNull() && !rule.ID.IsUnknown() {
			out.ID = rule.ID.ValueStringPointer()
		}
		if !rule.SlowerThanMs.IsNull() && !rule.SlowerThanMs.IsUnknown() {
			v := int(rule.SlowerThanMs.ValueInt64())
			out.SlowerThanMs = &v
		}
		failover.Rules = append(failover.Rules, out)
	}
	return failover, diags
}

func isKnown(value attr.Value) bool {
	return !value.IsNull() && !value.IsUnknown()
}

// buildCreateRequest constructs a CreateLoadBalancerRequest from the Terraform plan model.
func buildCreateRequest(model *LoadBalancerResourceModel) *client.CreateLoadBalancerRequest {
	req := &client.CreateLoadBalancerRequest{
		DisplayName: model.DisplayName.ValueString(),
	}

	if !model.ProjectID.IsNull() && !model.ProjectID.IsUnknown() {
		v := model.ProjectID.ValueString()
		req.ProjectID = &v
	}

	if !model.Type.IsNull() && !model.Type.IsUnknown() {
		v := model.Type.ValueString()
		req.Type = &v
	}

	return req
}

// buildUpdateRequest constructs an UpdateLoadBalancerRequest from the Terraform plan model.
// Failover is sent only when it is configured and differs from the state.
func buildUpdateRequest(ctx context.Context, plan *LoadBalancerResourceModel, state *LoadBalancerResourceModel) (*client.UpdateLoadBalancerRequest, diag.Diagnostics) {
	req := &client.UpdateLoadBalancerRequest{}
	var diags diag.Diagnostics

	if !plan.DisplayName.Equal(state.DisplayName) {
		v := plan.DisplayName.ValueString()
		req.DisplayName = &v
	}
	if !plan.Type.IsNull() && !plan.Type.IsUnknown() && !plan.Type.Equal(state.Type) {
		v := plan.Type.ValueString()
		req.Type = &v
	}
	if !plan.ProjectID.IsUnknown() && !plan.ProjectID.Equal(state.ProjectID) {
		// A null plan value is sent as JSON null to remove the project assignment.
		req.ProjectID = client.NullableOf(plan.ProjectID.ValueStringPointer())
	}
	if isKnown(plan.Failover) && !plan.Failover.Equal(state.Failover) {
		req.Failover, diags = expandFailover(ctx, plan.Failover)
	}

	return req, diags
}

// optionalString converts a *string to a types.String, returning null for nil pointers.
func optionalString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// validateFailover checks at plan time what the API would reject: the fields each metric
// needs, a rule for enabled failover and unique rule ids. Unknown values are skipped.
func validateFailover(ctx context.Context, failover types.Object) diag.Diagnostics {
	var diags diag.Diagnostics
	if !isKnown(failover) {
		return diags
	}
	var config struct {
		Enabled types.Bool `tfsdk:"enabled"`
		Rules   types.List `tfsdk:"rules"`
	}
	diags.Append(failover.As(ctx, &config, basetypes.ObjectAsOptions{})...)
	if diags.HasError() || config.Rules.IsUnknown() {
		return diags
	}
	rules := path.Root("failover").AtName("rules")
	if config.Enabled.ValueBool() && len(config.Rules.Elements()) == 0 {
		diags.AddAttributeError(rules, "Failover Needs a Rule", "Enabling failover needs at least one rule.")
	}
	ids := map[string]bool{}
	for i, element := range config.Rules.Elements() {
		object, ok := element.(types.Object)
		if !ok || !isKnown(object) {
			continue
		}
		var rule failoverRuleModel
		diags.Append(object.As(ctx, &rule, basetypes.ObjectAsOptions{UnhandledUnknownAsEmpty: true})...)
		at := rules.AtListIndex(i)
		if isKnown(rule.ID) {
			if ids[rule.ID.ValueString()] {
				diags.AddAttributeError(at.AtName("id"), "Duplicate Failover Rule ID", "Rule id "+rule.ID.ValueString()+" is used more than once.")
			}
			ids[rule.ID.ValueString()] = true
		}
		required, other := "match", "slower_than_ms"
		requiredValue, otherValue := attr.Value(rule.Match), attr.Value(rule.SlowerThanMs)
		switch rule.Metric.ValueString() {
		case "SLOW_SHARE":
			required, other = other, required
			requiredValue, otherValue = otherValue, requiredValue
		case "STATUS_SHARE":
		default:
			continue
		}
		if requiredValue.IsNull() {
			diags.AddAttributeError(at.AtName(required), "Missing Failover Rule Field", required+" is required for "+rule.Metric.ValueString()+" rules.")
		}
		if isKnown(otherValue) {
			diags.AddAttributeError(at.AtName(other), "Unexpected Failover Rule Field", other+" must not be set for "+rule.Metric.ValueString()+" rules.")
		}
	}
	return diags
}
