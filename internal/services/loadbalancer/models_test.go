package loadbalancer

import (
	"context"
	"testing"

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
			Match: []string{"5xx"}, SlowerThanMs: types.Int64Null(), AbovePct: types.Float64Value(50), WindowS: types.Int64Value(60),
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
