package loadbalancer

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/sevalla/terraform-provider-sevalla/internal/client"
)

func ptr[T any](v T) *T { return &v }

func TestFlattenFailover(t *testing.T) {
	ctx := context.Background()

	empty, diags := flattenFailover(ctx, nil)
	if diags.HasError() || !empty.IsNull() {
		t.Fatalf("expected a null object, got %v (%v)", empty, diags)
	}

	value, diags := flattenFailover(ctx, &client.LoadBalancerFailover{Enabled: true, Rules: []client.LoadBalancerFailoverRule{
		{ID: ptr("down"), Mode: "ENFORCE", Metric: "STATUS_SHARE", Match: []string{"unreachable", "503"}, AbovePct: 50, WindowS: 60},
		{ID: ptr("slow"), Mode: "OBSERVE", Metric: "SLOW_SHARE", SlowerThanMs: ptr(2000), AbovePct: 20, WindowS: 300},
	}})
	if diags.HasError() {
		t.Fatal(diags)
	}

	back, diags := expandFailover(ctx, value)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if !back.Enabled || len(back.Rules) != 2 || *back.Rules[0].ID != "down" || back.Rules[0].Match[1] != "503" ||
		back.Rules[0].SlowerThanMs != nil || *back.Rules[1].SlowerThanMs != 2000 || back.Rules[1].Match != nil {
		t.Errorf("round trip changed the failover: %+v", back)
	}
}

func TestExpandFailover_LeavesOutUnknownRuleIDs(t *testing.T) {
	ctx := context.Background()
	value, diags := types.ObjectValueFrom(ctx, failoverAttrTypes, failoverModel{
		Enabled: types.BoolValue(true),
		Rules: []failoverRuleModel{{
			ID: types.StringUnknown(), Mode: types.StringValue("ENFORCE"), Metric: types.StringValue("STATUS_SHARE"),
			Match: types.ListValueMust(types.StringType, []attr.Value{types.StringValue("5xx")}), SlowerThanMs: types.Int64Null(), AbovePct: types.Float64Value(50), WindowS: types.Int64Value(60),
		}},
	})
	if diags.HasError() {
		t.Fatal(diags)
	}

	failover, diags := expandFailover(ctx, value)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if failover.Rules[0].ID != nil {
		t.Errorf("expected no id, got %q", *failover.Rules[0].ID)
	}
}

func TestBuildUpdateRequest_Failover(t *testing.T) {
	ctx := context.Background()
	stored, _ := flattenFailover(ctx, &client.LoadBalancerFailover{Rules: []client.LoadBalancerFailoverRule{}})
	enabled, _ := flattenFailover(ctx, &client.LoadBalancerFailover{Enabled: true, Rules: []client.LoadBalancerFailoverRule{
		{Mode: "ENFORCE", Metric: "STATUS_SHARE", Match: []string{"unreachable"}, AbovePct: 50, WindowS: 60},
	}})
	state := LoadBalancerResourceModel{DisplayName: types.StringValue("lb"), Failover: stored}

	for name, tc := range map[string]struct {
		plan types.Object
		sent bool
	}{
		"unchanged": {stored, false},
		"left out":  {types.ObjectNull(failoverAttrTypes), false},
		"changed":   {enabled, true},
	} {
		plan := state
		plan.Failover = tc.plan
		req, diags := buildUpdateRequest(ctx, &plan, &state)
		if diags.HasError() {
			t.Fatal(diags)
		}
		if (req.Failover != nil) != tc.sent {
			t.Errorf("%s: expected failover sent = %v, got %+v", name, tc.sent, req.Failover)
		}
	}
}

func TestBuildDestinationUpdateRequest(t *testing.T) {
	state := LoadBalancerDestinationResourceModel{
		Weight:    types.Int64Value(30),
		URL:       types.StringValue("https://example.com"),
		Latitude:  types.Float64Value(50),
		Longitude: types.Float64Value(8),
		IsBackup:  types.BoolValue(false),
		IsEnabled: types.BoolValue(true),
	}

	plan := state
	plan.IsEnabled = types.BoolValue(false)
	if req := buildDestinationUpdateRequest(&plan, &state); req != nil {
		t.Errorf("expected no request when only is_enabled changes, got %+v", req)
	}

	plan = state
	plan.Weight = types.Int64Value(0)
	plan.IsBackup = types.BoolValue(true)
	plan.URL = types.StringUnknown()
	req := buildDestinationUpdateRequest(&plan, &state)
	if req == nil || *req.Weight != 0 || !*req.IsBackup || req.URL != nil || req.Latitude != nil || req.Longitude != nil {
		t.Errorf("expected only weight and is_backup, got %+v", req)
	}
}

func failoverValue(t *testing.T, enabled types.Bool, rules ...failoverRuleModel) types.Object {
	t.Helper()
	elements := []attr.Value{}
	for _, rule := range rules {
		element, diags := types.ObjectValueFrom(context.Background(), failoverRuleAttrTypes, rule)
		if diags.HasError() {
			t.Fatal(diags)
		}
		elements = append(elements, element)
	}
	value, diags := types.ObjectValue(failoverAttrTypes, map[string]attr.Value{
		"enabled": enabled,
		"rules":   types.ListValueMust(types.ObjectType{AttrTypes: failoverRuleAttrTypes}, elements),
	})
	if diags.HasError() {
		t.Fatal(diags)
	}
	return value
}

func rule(id, metric string, match types.List, slowerThanMs types.Int64) failoverRuleModel {
	idValue := types.StringNull()
	if id != "" {
		idValue = types.StringValue(id)
	}
	return failoverRuleModel{
		ID: idValue, Mode: types.StringValue("ENFORCE"), Metric: types.StringValue(metric), Match: match,
		SlowerThanMs: slowerThanMs, AbovePct: types.Float64Value(50), WindowS: types.Int64Value(60),
	}
}

func TestValidateFailover(t *testing.T) {
	ctx := context.Background()
	match := types.ListValueMust(types.StringType, []attr.Value{types.StringValue("5xx")})
	noMatch := types.ListNull(types.StringType)
	on := types.BoolValue(true)

	for name, tc := range map[string]struct {
		failover types.Object
		errors   int
	}{
		"valid":                         {failoverValue(t, on, rule("a", "STATUS_SHARE", match, types.Int64Null()), rule("", "SLOW_SHARE", noMatch, types.Int64Value(2000))), 0},
		"null":                          {types.ObjectNull(failoverAttrTypes), 0},
		"unknown":                       {types.ObjectUnknown(failoverAttrTypes), 0},
		"enabled without rules":         {failoverValue(t, on), 1},
		"disabled without rules":        {failoverValue(t, types.BoolValue(false)), 0},
		"enabled unknown without rules": {failoverValue(t, types.BoolUnknown()), 0},
		"status share without match":    {failoverValue(t, on, rule("", "STATUS_SHARE", noMatch, types.Int64Null())), 1},
		"status share with threshold":   {failoverValue(t, on, rule("", "STATUS_SHARE", match, types.Int64Value(2000))), 1},
		"slow share without threshold":  {failoverValue(t, on, rule("", "SLOW_SHARE", noMatch, types.Int64Null())), 1},
		"slow share with match":         {failoverValue(t, on, rule("", "SLOW_SHARE", match, types.Int64Value(2000))), 1},
		"unknown metric":                {failoverValue(t, on, rule("", "STATUS_SHARE", noMatch, types.Int64Null()), failoverRuleModel{ID: types.StringNull(), Mode: types.StringValue("ENFORCE"), Metric: types.StringUnknown(), Match: noMatch, SlowerThanMs: types.Int64Null(), AbovePct: types.Float64Value(50), WindowS: types.Int64Value(60)}), 1},
		"unknown match and threshold":   {failoverValue(t, on, rule("", "STATUS_SHARE", types.ListUnknown(types.StringType), types.Int64Unknown())), 0},
		"duplicate ids":                 {failoverValue(t, on, rule("a", "STATUS_SHARE", match, types.Int64Null()), rule("a", "STATUS_SHARE", match, types.Int64Null())), 1},
		"unknown ids":                   {failoverValue(t, on, rule("a", "STATUS_SHARE", match, types.Int64Null()), failoverRuleModel{ID: types.StringUnknown(), Mode: types.StringValue("ENFORCE"), Metric: types.StringValue("STATUS_SHARE"), Match: match, SlowerThanMs: types.Int64Null(), AbovePct: types.Float64Value(50), WindowS: types.Int64Value(60)}), 0},
	} {
		if got := validateFailover(ctx, tc.failover).ErrorsCount(); got != tc.errors {
			t.Errorf("%s: expected %d errors, got %d", name, tc.errors, got)
		}
	}
}

func TestValidateFailover_UnknownRules(t *testing.T) {
	value, diags := types.ObjectValue(failoverAttrTypes, map[string]attr.Value{
		"enabled": types.BoolValue(true),
		"rules":   types.ListUnknown(types.ObjectType{AttrTypes: failoverRuleAttrTypes}),
	})
	if diags.HasError() {
		t.Fatal(diags)
	}
	if got := validateFailover(context.Background(), value); got.HasError() {
		t.Errorf("expected no errors for unknown rules, got %v", got)
	}
}
