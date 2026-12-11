package loadbalancer_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/sevalla/terraform-provider-sevalla/internal/testutil"
)

type fakeLBCalls struct {
	lbPatches, destCreates, destPatches int
}

// fakeLoadBalancerAPI generates ids for failover rules sent without one, as the API does.
func fakeLoadBalancerAPI(t *testing.T, calls *fakeLBCalls) http.HandlerFunc {
	var mu sync.Mutex
	var lb, dest map[string]any
	generated := 0
	stamp := "2025-01-01T00:00:00.000Z"

	return func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		var in map[string]any
		if r.Body != nil {
			json.NewDecoder(r.Body).Decode(&in)
		}

		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/load-balancers":
			lb = map[string]any{
				"id": "lb-1", "company_id": "c-1", "project_id": nil, "name": "lb", "display_name": in["display_name"],
				"type": "DEFAULT", "failover": nil, "created_at": stamp, "updated_at": stamp,
			}
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(lb)
		case lb != nil && r.URL.Path == "/load-balancers/lb-1":
			switch r.Method {
			case http.MethodPatch:
				calls.lbPatches++
				if failover, ok := in["failover"].(map[string]any); ok {
					for _, rule := range failover["rules"].([]any) {
						rule := rule.(map[string]any)
						if rule["id"] == nil {
							generated++
							rule["id"] = fmt.Sprintf("gen-%d", generated)
						}
						rule["match"], _ = rule["match"].([]any)
						if _, ok := rule["slower_than_ms"]; !ok {
							rule["slower_than_ms"] = nil
						}
					}
					lb["failover"] = failover
				}
				json.NewEncoder(w).Encode(lb)
			case http.MethodGet:
				json.NewEncoder(w).Encode(lb)
			case http.MethodDelete:
				lb = nil
				w.WriteHeader(http.StatusNoContent)
			}
		case r.Method == http.MethodPost && r.URL.Path == "/load-balancers/lb-1/destinations":
			calls.destCreates++
			isBackup, _ := in["is_backup"].(bool)
			dest = map[string]any{
				"id": "d-1", "service_id": in["service_id"], "service_type": in["service_type"], "is_enabled": true,
				"weight": in["weight"], "url": in["url"], "latitude": nil, "longitude": nil, "is_backup": isBackup,
				"created_at": stamp, "updated_at": stamp,
			}
			if in["service_type"] != "EXTERNAL" {
				dest["url"] = "https://app-1.example.com"
			}
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(dest)
		case dest != nil && r.URL.Path == "/load-balancers/lb-1/destinations/d-1":
			switch r.Method {
			case http.MethodPatch:
				calls.destPatches++
				for key, value := range in {
					dest[key] = value
				}
				// Like the API, a patch takes a service destination's URL from its active domain
				// and fills missing coordinates from the app's region.
				if dest["service_type"] != "EXTERNAL" {
					dest["url"] = "https://app-1-active.example.com"
					if dest["latitude"] == nil {
						dest["latitude"], dest["longitude"] = 50.1, 8.7
					}
				}
				json.NewEncoder(w).Encode(dest)
			case http.MethodGet:
				json.NewEncoder(w).Encode(dest)
			case http.MethodDelete:
				dest = nil
				w.WriteHeader(http.StatusNoContent)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
			json.NewEncoder(w).Encode(map[string]any{"message": "Not found", "status": 404})
		}
	}
}

func loadBalancerFailoverConfig(failover string, weight int, isBackup bool) string {
	return fmt.Sprintf(`
resource "sevalla_load_balancer" "test" {
  display_name = "tf-fake"
%s
}

resource "sevalla_load_balancer_destination" "test" {
  load_balancer_id = sevalla_load_balancer.test.id
  service_type     = "EXTERNAL"
  url              = "https://example.com"
  weight           = %d
  is_backup        = %t
}
`, failover, weight, isBackup)
}

const statusRule = `{ mode = "ENFORCE", metric = "STATUS_SHARE", match = ["unreachable", "503"], above_pct = 50, window_s = 60 }`
const slowRule = `{ mode = "OBSERVE", metric = "SLOW_SHARE", slower_than_ms = 2000, above_pct = 20, window_s = 300 }`

func failoverBlock(rules ...string) string {
	return fmt.Sprintf("  failover = {\n    enabled = true\n    rules = [%s]\n  }", strings.Join(rules, ", "))
}

func expectCalls(calls *fakeLBCalls, want fakeLBCalls) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if *calls != want {
			return fmt.Errorf("expected calls %+v, got %+v", want, *calls)
		}
		return nil
	}
}

func TestLoadBalancer_FakeAPIFailoverAndDestinationUpdate(t *testing.T) {
	calls := &fakeLBCalls{}
	testutil.FakeAPI(t, fakeLoadBalancerAPI(t, calls))
	lbName := "sevalla_load_balancer.test"
	destName := "sevalla_load_balancer_destination.test"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: loadBalancerFailoverConfig(failoverBlock(statusRule), 10, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(lbName, "failover.enabled", "true"),
					resource.TestCheckResourceAttr(lbName, "failover.rules.0.id", "gen-1"),
					resource.TestCheckResourceAttr(lbName, "failover.rules.0.match.1", "503"),
					resource.TestCheckNoResourceAttr(lbName, "failover.rules.0.slower_than_ms"),
					resource.TestCheckResourceAttr(destName, "is_backup", "false"),
					expectCalls(calls, fakeLBCalls{lbPatches: 1, destCreates: 1}),
				),
			},
			{
				Config: loadBalancerFailoverConfig(failoverBlock(statusRule, slowRule), 0, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(lbName, "failover.rules.0.id", "gen-1"),
					resource.TestCheckResourceAttr(lbName, "failover.rules.1.id", "gen-2"),
					resource.TestCheckResourceAttr(lbName, "failover.rules.1.slower_than_ms", "2000"),
					resource.TestCheckResourceAttr(destName, "id", "d-1"),
					resource.TestCheckResourceAttr(destName, "weight", "0"),
					resource.TestCheckResourceAttr(destName, "is_backup", "true"),
					expectCalls(calls, fakeLBCalls{lbPatches: 2, destCreates: 1, destPatches: 1}),
				),
			},
			{
				Config: loadBalancerFailoverConfig("", 0, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(lbName, "failover.enabled"),
					expectCalls(calls, fakeLBCalls{lbPatches: 2, destCreates: 1, destPatches: 1}),
				),
			},
			{
				ResourceName:      destName,
				ImportState:       true,
				ImportStateId:     "lb-1/d-1",
				ImportStateVerify: true,
			},
		},
	})
}

func appDestinationConfig(weight int, backup string) string {
	return fmt.Sprintf(`
resource "sevalla_load_balancer" "test" {
  display_name = "tf-fake"
}

resource "sevalla_load_balancer_destination" "test" {
  load_balancer_id = sevalla_load_balancer.test.id
  service_type     = "APP"
  service_id       = "app-1"
  weight           = %d
%s
}
`, weight, backup)
}

func TestLoadBalancerDestination_FakeAPIServiceDestinationUpdate(t *testing.T) {
	calls := &fakeLBCalls{}
	testutil.FakeAPI(t, fakeLoadBalancerAPI(t, calls))
	destName := "sevalla_load_balancer_destination.test"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: appDestinationConfig(10, "  is_backup = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(destName, "url", "https://app-1.example.com"),
					resource.TestCheckNoResourceAttr(destName, "latitude"),
					resource.TestCheckResourceAttr(destName, "is_backup", "true"),
				),
			},
			{
				Config: appDestinationConfig(20, "  is_backup = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(destName, "weight", "20"),
					resource.TestCheckResourceAttr(destName, "url", "https://app-1-active.example.com"),
					resource.TestCheckResourceAttr(destName, "latitude", "50.1"),
					resource.TestCheckResourceAttr(destName, "longitude", "8.7"),
					expectCalls(calls, fakeLBCalls{destCreates: 1, destPatches: 1}),
				),
			},
			{
				Config: appDestinationConfig(20, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(destName, "is_backup", "false"),
					resource.TestCheckResourceAttr(destName, "id", "d-1"),
					expectCalls(calls, fakeLBCalls{destCreates: 1, destPatches: 2}),
				),
			},
		},
	})
}

func TestLoadBalancer_FailoverValidatedAtPlan(t *testing.T) {
	testutil.FakeAPI(t, fakeLoadBalancerAPI(t, &fakeLBCalls{}))
	config := func(rule string) string {
		return fmt.Sprintf(`
resource "sevalla_load_balancer" "test" {
  display_name = "tf-fake"
  failover = {
    enabled = true
    rules   = [%s]
  }
}
`, rule)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      config(`{ mode = "ENFORCE", metric = "STATUS_SHARE", above_pct = 50, window_s = 60 }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`match is required for STATUS_SHARE rules`),
			},
			{
				Config:      config(`{ mode = "OBSERVE", metric = "SLOW_SHARE", match = [], slower_than_ms = 2000, above_pct = 20, window_s = 300 }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`at least 1 elements`),
			},
		},
	})
}

func TestLoadBalancerDestination_FakeAPIWeightUnknownAtPlan(t *testing.T) {
	calls := &fakeLBCalls{}
	testutil.FakeAPI(t, fakeLoadBalancerAPI(t, calls))
	config := func(weight int) string {
		return fmt.Sprintf(`
resource "terraform_data" "weight" {
  input = %d
}

resource "sevalla_load_balancer" "test" {
  display_name = "tf-fake"
}

resource "sevalla_load_balancer_destination" "test" {
  load_balancer_id = sevalla_load_balancer.test.id
  service_type     = "APP"
  service_id       = "app-1"
  weight           = terraform_data.weight.output
}
`, weight)
	}
	destName := "sevalla_load_balancer_destination.test"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testutil.TestAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(10),
				Check:  resource.TestCheckResourceAttr(destName, "weight", "10"),
			},
			{
				Config: config(20),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(destName, "weight", "20"),
					resource.TestCheckResourceAttr(destName, "url", "https://app-1-active.example.com"),
					resource.TestCheckResourceAttr(destName, "latitude", "50.1"),
					expectCalls(calls, fakeLBCalls{destCreates: 1, destPatches: 1}),
				),
			},
		},
	})
}
