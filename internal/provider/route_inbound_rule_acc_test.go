package provider

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/lettermint/lettermint-go/v3"
)

// inboundRulesAPI is a fake of the inbound rule endpoints of one route. It
// keeps the rules in the order they are checked and renumbers them after each
// change, as the API documents.
type inboundRulesAPI struct {
	t       *testing.T
	mu      sync.Mutex
	rules   []map[string]any
	nextID  int
	deleted []string
}

func (a *inboundRulesAPI) RoundTrip(request *http.Request) (*http.Response, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if request.Header.Get("Authorization") != "Bearer test-token" {
		return apiResponse(request, http.StatusUnauthorized, map[string]any{"message": "Unauthorized."})
	}
	if request.URL.RawQuery != "" {
		a.t.Errorf("unexpected query for %s %s: %s", request.Method, request.URL.EscapedPath(), request.URL.RawQuery)
	}
	collection := "/v1/routes/" + testRouteID + "/inbound-rules"
	path := request.URL.EscapedPath()
	switch {
	case request.Method == http.MethodGet && path == collection:
		return apiResponse(request, http.StatusOK, map[string]any{"data": a.rules})
	case request.Method == http.MethodPost && path == collection:
		body := requestJSON(request)
		a.nextID++
		rule := map[string]any{
			"id": fmt.Sprintf("00000000-0000-4000-8000-0000000001%02d", a.nextID), "action": body["action"],
			"senders": fakeInboundSenders(body["senders"]), "last_matched_at": nil, "created_at": "2026-12-01T00:00:00Z",
		}
		a.insert(rule, body["position"])
		return apiResponse(request, http.StatusCreated, map[string]any{"data": rule, "message": "Inbound rule created."})
	case strings.HasPrefix(path, collection+"/"):
		index := a.find(strings.TrimPrefix(path, collection+"/"))
		if index < 0 {
			return apiResponse(request, http.StatusNotFound, map[string]any{"message": "Not found.", "error_code": "RESOURCE_NOT_FOUND"})
		}
		rule := a.rules[index]
		switch request.Method {
		case http.MethodPatch:
			body := requestJSON(request)
			if value, ok := body["action"]; ok {
				rule["action"] = value
			}
			if value, ok := body["senders"]; ok {
				rule["senders"] = fakeInboundSenders(value)
			}
			if value, ok := body["position"]; ok {
				a.rules = slices.Delete(a.rules, index, index+1)
				a.insert(rule, value)
			}
			return apiResponse(request, http.StatusOK, map[string]any{"data": rule, "message": "Inbound rule updated."})
		case http.MethodDelete:
			a.rules = slices.Delete(a.rules, index, index+1)
			a.deleted = append(a.deleted, rule["id"].(string))
			a.renumber()
			return apiResponse(request, http.StatusOK, map[string]any{"message": "Inbound rule deleted."})
		}
	}
	return apiResponse(request, http.StatusNotFound, map[string]any{"message": fmt.Sprintf("No acceptance fixture for %s %s", request.Method, path)})
}

// insert places a rule at a position from 1, or below the other rules
// without a position.
func (a *inboundRulesAPI) insert(rule map[string]any, position any) {
	index := len(a.rules)
	if value, ok := position.(float64); ok && int(value)-1 < index {
		index = int(value) - 1
	}
	a.rules = slices.Insert(a.rules, index, rule)
	a.renumber()
}

func (a *inboundRulesAPI) renumber() {
	for index, rule := range a.rules {
		rule["position"] = index + 1
	}
}

func (a *inboundRulesAPI) find(id string) int {
	return slices.IndexFunc(a.rules, func(rule map[string]any) bool { return rule["id"] == id })
}

// addRuleOutsideTerraform adds a rule at the top, as a dashboard user could.
func (a *inboundRulesAPI) addRuleOutsideTerraform() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.insert(map[string]any{
		"id": "00000000-0000-4000-8000-000000000199", "action": "quarantine",
		"senders":         fakeInboundSenders([]any{"dashboard.example"}),
		"last_matched_at": nil, "created_at": "2026-12-01T00:00:00Z",
	}, float64(1))
}

// matchAllRules sets last_matched_at, as an inbound message would.
func (a *inboundRulesAPI) matchAllRules() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, rule := range a.rules {
		rule["last_matched_at"] = "2026-12-02T10:00:00Z"
	}
}

func (a *inboundRulesAPI) wasDeleted(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Contains(a.deleted, id)
}

// fakeInboundSenders stores senders as the API documents: in lowercase, with
// the type the value implies.
func fakeInboundSenders(value any) []any {
	raw, _ := value.([]any)
	senders := make([]any, 0, len(raw))
	for _, item := range raw {
		sender := strings.ToLower(item.(string))
		senderType := "domain"
		if strings.Contains(sender, "@") {
			senderType = "email"
		}
		senders = append(senders, map[string]any{"type": senderType, "value": sender})
	}
	return senders
}

func TestAccRouteInboundRules(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1 to run acceptance tests")
	}

	api := &inboundRulesAPI{t: t}
	factories := map[string]func() (tfprotov6.ProviderServer, error){
		"lettermint": providerserver.NewProtocol6WithError(&lettermintProvider{
			version: "test",
			clientFactory: func(config clientConfig) (*lettermint.Client, error) {
				return lettermint.New(
					lettermint.WithTeamToken(config.Token),
					lettermint.WithBaseURL("https://api.example.test/v1"),
					lettermint.WithHTTPClient(&http.Client{Transport: api}),
				)
			},
		}),
	}
	const partnersID = "00000000-0000-4000-8000-000000000101"
	const blockedID = "00000000-0000-4000-8000-000000000102"

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		CheckDestroy: func(*terraform.State) error {
			for _, id := range []string{partnersID, blockedID} {
				if !api.wasDeleted(id) {
					return fmt.Errorf("inbound rule %s remains", id)
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: inboundRulesAcceptanceConfig("reject", `["spam.example"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_route_inbound_rule.partners", "id", partnersID),
					resource.TestCheckResourceAttr("lettermint_route_inbound_rule.partners", "position", "1"),
					resource.TestCheckTypeSetElemAttr("lettermint_route_inbound_rule.partners", "senders.*", "Partner.Example"),
					resource.TestCheckTypeSetElemNestedAttrs("lettermint_route_inbound_rule.partners", "sender_details.*", map[string]string{"type": "domain", "value": "partner.example"}),
					resource.TestCheckTypeSetElemNestedAttrs("lettermint_route_inbound_rule.partners", "sender_details.*", map[string]string{"type": "email", "value": "ceo@client.example"}),
					resource.TestCheckNoResourceAttr("lettermint_route_inbound_rule.partners", "last_matched_at"),
					resource.TestCheckResourceAttr("lettermint_route_inbound_rule.blocked", "id", blockedID),
					resource.TestCheckResourceAttr("lettermint_route_inbound_rule.blocked", "position", "2"),
				),
			},
			{
				// A match changes last_matched_at outside Terraform. The plan stays empty.
				PreConfig: api.matchAllRules,
				Config:    inboundRulesAcceptanceConfig("reject", `["spam.example"]`),
				PlanOnly:  true,
			},
			{
				// A rule added at the top moves both rules down. Only the rule with a
				// configured position shows a difference.
				PreConfig:          api.addRuleOutsideTerraform,
				Config:             inboundRulesAcceptanceConfig("reject", `["spam.example"]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: inboundRulesAcceptanceConfig("reject", `["spam.example"]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("lettermint_route_inbound_rule.partners", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("lettermint_route_inbound_rule.blocked", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_route_inbound_rule.partners", "position", "1"),
					resource.TestCheckResourceAttr("lettermint_route_inbound_rule.partners", "last_matched_at", "2026-12-02T10:00:00Z"),
				),
			},
			{
				Config: inboundRulesAcceptanceConfig("quarantine", `["spam.example", "Bad@Sender.Example"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_route_inbound_rule.blocked", "action", "quarantine"),
					resource.TestCheckResourceAttr("lettermint_route_inbound_rule.blocked", "position", "3"),
					resource.TestCheckTypeSetElemAttr("lettermint_route_inbound_rule.blocked", "senders.*", "Bad@Sender.Example"),
					resource.TestCheckResourceAttr("data.lettermint_route_inbound_rules.all", "rules.#", "3"),
					resource.TestCheckResourceAttr("data.lettermint_route_inbound_rules.all", "rules.0.id", partnersID),
					resource.TestCheckResourceAttr("data.lettermint_route_inbound_rules.all", "rules.2.id", blockedID),
					resource.TestCheckTypeSetElemNestedAttrs("data.lettermint_route_inbound_rules.all", "rules.2.senders.*", map[string]string{"type": "email", "value": "bad@sender.example"}),
				),
			},
			{
				ResourceName:            "lettermint_route_inbound_rule.partners",
				ImportState:             true,
				ImportStateId:           testRouteID + "/" + partnersID,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"senders"},
			},
		},
	})
}

func inboundRulesAcceptanceConfig(blockedAction, blockedSenders string) string {
	return fmt.Sprintf(`
provider "lettermint" {
  team_token = "test-token"
}

resource "lettermint_route_inbound_rule" "partners" {
  route_id = %[1]q
  action   = "allow"
  senders  = ["Partner.Example", "ceo@client.example"]
  position = 1
}

resource "lettermint_route_inbound_rule" "blocked" {
  route_id = %[1]q
  action   = %[2]q
  senders  = %[3]s

  depends_on = [lettermint_route_inbound_rule.partners]
}

data "lettermint_route_inbound_rules" "all" {
  route_id = %[1]q

  depends_on = [lettermint_route_inbound_rule.partners, lettermint_route_inbound_rule.blocked]
}
`, testRouteID, blockedAction, blockedSenders)
}
