package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/lettermint/lettermint-go/v3"
)

const (
	testInboundRouteID = "route-1"
	testInboundRuleID  = "rule-1"
)

type inboundRuleAPICall struct {
	method string
	path   string
	body   map[string]any
}

type inboundRuleAPIResponse struct {
	status int
	body   string
}

// inboundRuleTestClient returns a client whose API answers each request with
// the next response, and records the requests it receives.
func inboundRuleTestClient(t *testing.T, responses ...inboundRuleAPIResponse) (*clientData, *[]inboundRuleAPICall) {
	t.Helper()

	calls := &[]inboundRuleAPICall{}
	client := dataSourceClient(t, func(request *http.Request) (*http.Response, error) {
		call := inboundRuleAPICall{method: request.Method, path: request.URL.EscapedPath()}
		if request.URL.RawQuery != "" {
			t.Errorf("unexpected query %q", request.URL.RawQuery)
		}
		if request.Body != nil {
			raw, _ := io.ReadAll(request.Body)
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &call.body); err != nil {
					t.Errorf("decode body %q: %v", raw, err)
				}
			}
		}
		*calls = append(*calls, call)
		if len(*calls) > len(responses) {
			t.Fatalf("unexpected request %s %s", call.method, call.path)
		}
		response := responses[len(*calls)-1]
		return &http.Response{
			StatusCode: response.status,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(response.body)),
			Request:    request,
		}, nil
	})
	return client, calls
}

func inboundRuleJSON(id string, position int, action, senders, lastMatchedAt string) string {
	return fmt.Sprintf(`{"id":%q,"position":%d,"action":%q,"senders":%s,"last_matched_at":%s,"created_at":"2026-12-01T00:00:00Z"}`, id, position, action, senders, lastMatchedAt)
}

func inboundRuleMutation(rule string) string {
	return `{"message":"Inbound rule saved.","data":` + rule + `}`
}

func inboundRuleList(rules ...string) string {
	return `{"data":[` + strings.Join(rules, ",") + `]}`
}

const testInboundSendersJSON = `[{"type":"domain","value":"partner.example"},{"type":"email","value":"ceo@client.example"}]`

func inboundRuleTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()

	var response resource.SchemaResponse
	(&routeInboundRuleResource{}).Schema(context.Background(), resource.SchemaRequest{}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics = %v", response.Diagnostics)
	}
	return response
}

func senderSet(values ...string) types.Set {
	elements := make([]attr.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, types.StringValue(value))
	}
	return types.SetValueMust(types.StringType, elements)
}

func setStrings(t *testing.T, value types.Set) []string {
	t.Helper()

	var values []string
	if diags := value.ElementsAs(context.Background(), &values, false); diags.HasError() {
		t.Fatalf("set diagnostics = %v", diags)
	}
	slices.Sort(values)
	return values
}

func requestSenders(t *testing.T, call inboundRuleAPICall) []string {
	t.Helper()

	raw, ok := call.body["senders"].([]any)
	if !ok {
		t.Fatalf("body = %#v, want a senders list", call.body)
	}
	values := make([]string, 0, len(raw))
	for _, value := range raw {
		values = append(values, value.(string))
	}
	slices.Sort(values)
	return values
}

func plannedInboundRule(senders types.Set, position types.Int64) routeInboundRuleResourceModel {
	return routeInboundRuleResourceModel{
		ID:            types.StringUnknown(),
		RouteID:       types.StringValue(testInboundRouteID),
		Action:        types.StringValue("allow"),
		Senders:       senders,
		Position:      position,
		SenderDetails: types.ListUnknown(inboundRuleSenderObjectType()),
		LastMatchedAt: types.StringUnknown(),
		CreatedAt:     types.StringUnknown(),
	}
}

func knownInboundRule(senders types.Set, position int64) routeInboundRuleResourceModel {
	return routeInboundRuleResourceModel{
		ID:            types.StringValue(testInboundRuleID),
		RouteID:       types.StringValue(testInboundRouteID),
		Action:        types.StringValue("allow"),
		Senders:       senders,
		Position:      types.Int64Value(position),
		SenderDetails: inboundRuleSenderList(nil),
		LastMatchedAt: types.StringNull(),
		CreatedAt:     types.StringValue("2026-12-01T00:00:00Z"),
	}
}

func TestRouteInboundRuleCreate(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name         string
		position     types.Int64
		response     string
		wantBody     map[string]any
		wantPosition int64
	}{
		{
			name:         "without position",
			position:     types.Int64Unknown(),
			response:     inboundRuleJSON(testInboundRuleID, 3, "allow", testInboundSendersJSON, "null"),
			wantBody:     map[string]any{"action": "allow"},
			wantPosition: 3,
		},
		{
			name:         "with position",
			position:     types.Int64Value(1),
			response:     inboundRuleJSON(testInboundRuleID, 1, "allow", testInboundSendersJSON, "null"),
			wantBody:     map[string]any{"action": "allow", "position": float64(1)},
			wantPosition: 1,
		},
		{
			name:         "with a position that the API placed elsewhere",
			position:     types.Int64Value(5),
			response:     inboundRuleJSON(testInboundRuleID, 2, "allow", testInboundSendersJSON, "null"),
			wantBody:     map[string]any{"action": "allow", "position": float64(5)},
			wantPosition: 5,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, calls := inboundRuleTestClient(t, inboundRuleAPIResponse{http.StatusCreated, inboundRuleMutation(testCase.response)})
			underTest := &routeInboundRuleResource{client: client}
			schemaResponse := inboundRuleTestSchema(t)
			plan := tfsdk.Plan{Schema: schemaResponse.Schema}
			if diags := plan.Set(context.Background(), plannedInboundRule(senderSet("Partner.Example", "ceo@client.example"), testCase.position)); diags.HasError() {
				t.Fatalf("plan diagnostics = %v", diags)
			}

			response := resource.CreateResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
			underTest.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("create diagnostics = %v", response.Diagnostics)
			}

			if len(*calls) != 1 {
				t.Fatalf("calls = %#v, want 1", *calls)
			}
			call := (*calls)[0]
			if call.method != http.MethodPost || call.path != "/v1/routes/"+testInboundRouteID+"/inbound-rules" {
				t.Fatalf("request = %s %s", call.method, call.path)
			}
			if got := requestSenders(t, call); !slices.Equal(got, []string{"Partner.Example", "ceo@client.example"}) {
				t.Fatalf("requested senders = %v", got)
			}
			delete(call.body, "senders")
			if !reflect.DeepEqual(call.body, testCase.wantBody) {
				t.Fatalf("body = %#v, want %#v", call.body, testCase.wantBody)
			}

			var state routeInboundRuleResourceModel
			if diags := response.State.Get(context.Background(), &state); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}
			if state.ID.ValueString() != testInboundRuleID || state.RouteID.ValueString() != testInboundRouteID {
				t.Fatalf("state IDs = %v %v", state.ID, state.RouteID)
			}
			if got := setStrings(t, state.Senders); !slices.Equal(got, []string{"Partner.Example", "ceo@client.example"}) {
				t.Fatalf("senders = %v, want the configured spelling", got)
			}
			if state.Position.ValueInt64() != testCase.wantPosition {
				t.Fatalf("position = %v, want %d", state.Position, testCase.wantPosition)
			}
			if !state.LastMatchedAt.IsNull() {
				t.Fatalf("last_matched_at = %v, want null", state.LastMatchedAt)
			}
			if got := len(state.SenderDetails.Elements()); got != 2 {
				t.Fatalf("sender_details count = %d, want 2", got)
			}
		})
	}
}

func TestRouteInboundRuleRead(t *testing.T) {
	t.Parallel()

	other := inboundRuleJSON("rule-0", 1, "reject", `[{"type":"domain","value":"spam.example"}]`, "null")
	for _, testCase := range []struct {
		name         string
		response     inboundRuleAPIResponse
		wantRemoved  bool
		wantSenders  []string
		wantPosition int64
	}{
		{
			name: "moved by another rule",
			response: inboundRuleAPIResponse{http.StatusOK, inboundRuleList(other,
				inboundRuleJSON(testInboundRuleID, 2, "allow", testInboundSendersJSON, `"2026-12-02T10:00:00Z"`))},
			wantSenders:  []string{"Partner.Example", "ceo@client.example"},
			wantPosition: 2,
		},
		{
			name: "senders changed outside Terraform",
			response: inboundRuleAPIResponse{http.StatusOK, inboundRuleList(
				inboundRuleJSON(testInboundRuleID, 1, "allow", `[{"type":"domain","value":"partner.example"},{"type":"domain","value":"new.example"}]`, "null"))},
			wantSenders:  []string{"Partner.Example", "new.example"},
			wantPosition: 1,
		},
		{
			name:        "rule deleted",
			response:    inboundRuleAPIResponse{http.StatusOK, inboundRuleList(other)},
			wantRemoved: true,
		},
		{
			name:        "route deleted",
			response:    inboundRuleAPIResponse{http.StatusNotFound, `{"message":"Not found.","error_code":"RESOURCE_NOT_FOUND"}`},
			wantRemoved: true,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, calls := inboundRuleTestClient(t, testCase.response)
			underTest := &routeInboundRuleResource{client: client}
			schemaResponse := inboundRuleTestSchema(t)
			state := tfsdk.State{Schema: schemaResponse.Schema}
			if diags := state.Set(context.Background(), knownInboundRule(senderSet("Partner.Example", "ceo@client.example"), 1)); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}

			response := resource.ReadResponse{State: state}
			underTest.Read(context.Background(), resource.ReadRequest{State: state}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("read diagnostics = %v", response.Diagnostics)
			}
			if len(*calls) != 1 || (*calls)[0].method != http.MethodGet || (*calls)[0].path != "/v1/routes/"+testInboundRouteID+"/inbound-rules" {
				t.Fatalf("calls = %#v", *calls)
			}
			if testCase.wantRemoved {
				if !response.State.Raw.IsNull() {
					t.Fatal("state remains, want the resource removed")
				}
				return
			}

			var model routeInboundRuleResourceModel
			if diags := response.State.Get(context.Background(), &model); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}
			if got := setStrings(t, model.Senders); !slices.Equal(got, testCase.wantSenders) {
				t.Fatalf("senders = %v, want %v", got, testCase.wantSenders)
			}
			if model.Position.ValueInt64() != testCase.wantPosition {
				t.Fatalf("position = %v, want %d", model.Position, testCase.wantPosition)
			}
		})
	}
}

func TestRouteInboundRuleUpdateSendsOnlyChanges(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name         string
		plan         routeInboundRuleResourceModel
		response     string
		wantBody     map[string]any
		wantPosition int64
	}{
		{
			name: "action",
			plan: func() routeInboundRuleResourceModel {
				plan := plannedInboundRule(senderSet("partner.example"), types.Int64Unknown())
				plan.Action = types.StringValue("reject")
				return plan
			}(),
			response:     inboundRuleJSON(testInboundRuleID, 4, "reject", `[{"type":"domain","value":"partner.example"}]`, "null"),
			wantBody:     map[string]any{"action": "reject"},
			wantPosition: 4,
		},
		{
			name:         "senders",
			plan:         plannedInboundRule(senderSet("partner.example", "other.example"), types.Int64Unknown()),
			response:     inboundRuleJSON(testInboundRuleID, 2, "allow", `[{"type":"domain","value":"partner.example"},{"type":"domain","value":"other.example"}]`, "null"),
			wantBody:     map[string]any{"senders": []any{"other.example", "partner.example"}},
			wantPosition: 2,
		},
		{
			name:         "configured position",
			plan:         plannedInboundRule(senderSet("partner.example"), types.Int64Value(1)),
			response:     inboundRuleJSON(testInboundRuleID, 1, "allow", `[{"type":"domain","value":"partner.example"}]`, "null"),
			wantBody:     map[string]any{"position": float64(1)},
			wantPosition: 1,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, calls := inboundRuleTestClient(t, inboundRuleAPIResponse{http.StatusOK, inboundRuleMutation(testCase.response)})
			underTest := &routeInboundRuleResource{client: client}
			schemaResponse := inboundRuleTestSchema(t)
			plan := tfsdk.Plan{Schema: schemaResponse.Schema}
			if diags := plan.Set(context.Background(), testCase.plan); diags.HasError() {
				t.Fatalf("plan diagnostics = %v", diags)
			}
			state := tfsdk.State{Schema: schemaResponse.Schema}
			if diags := state.Set(context.Background(), knownInboundRule(senderSet("partner.example"), 2)); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}

			response := resource.UpdateResponse{State: state}
			underTest.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("update diagnostics = %v", response.Diagnostics)
			}
			if len(*calls) != 1 {
				t.Fatalf("calls = %#v, want 1", *calls)
			}
			call := (*calls)[0]
			if call.method != http.MethodPatch || call.path != "/v1/routes/"+testInboundRouteID+"/inbound-rules/"+testInboundRuleID {
				t.Fatalf("request = %s %s", call.method, call.path)
			}
			if senders, ok := call.body["senders"].([]any); ok {
				slices.SortFunc(senders, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
			}
			if !reflect.DeepEqual(call.body, testCase.wantBody) {
				t.Fatalf("body = %#v, want %#v", call.body, testCase.wantBody)
			}

			var model routeInboundRuleResourceModel
			if diags := response.State.Get(context.Background(), &model); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}
			if model.Position.ValueInt64() != testCase.wantPosition {
				t.Fatalf("position = %v, want %d", model.Position, testCase.wantPosition)
			}
		})
	}
}

func TestRouteInboundRuleDeleteIgnoresMissingRule(t *testing.T) {
	t.Parallel()

	client, calls := inboundRuleTestClient(t, inboundRuleAPIResponse{http.StatusNotFound, `{"message":"Not found.","error_code":"RESOURCE_NOT_FOUND"}`})
	underTest := &routeInboundRuleResource{client: client}
	schemaResponse := inboundRuleTestSchema(t)
	state := tfsdk.State{Schema: schemaResponse.Schema}
	if diags := state.Set(context.Background(), knownInboundRule(senderSet("partner.example"), 1)); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}

	response := resource.DeleteResponse{State: state}
	underTest.Delete(context.Background(), resource.DeleteRequest{State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("delete diagnostics = %v", response.Diagnostics)
	}
	if len(*calls) != 1 || (*calls)[0].method != http.MethodDelete || (*calls)[0].path != "/v1/routes/"+testInboundRouteID+"/inbound-rules/"+testInboundRuleID {
		t.Fatalf("calls = %#v", *calls)
	}
}

func TestRouteInboundRuleImportState(t *testing.T) {
	t.Parallel()

	schemaResponse := inboundRuleTestSchema(t)
	for _, testCase := range []struct {
		id        string
		wantError bool
	}{
		{id: "route-1/rule-1"},
		{id: "rule-1", wantError: true},
		{id: "route-1/", wantError: true},
		{id: "/rule-1", wantError: true},
		{id: "route-1/rule-1/extra", wantError: true},
	} {
		response := resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResponse.Schema, Raw: tftypes.NewValue(schemaResponse.Schema.Type().TerraformType(context.Background()), nil)}}
		(&routeInboundRuleResource{}).ImportState(context.Background(), resource.ImportStateRequest{ID: testCase.id}, &response)
		if response.Diagnostics.HasError() != testCase.wantError {
			t.Fatalf("%q: diagnostics = %v, want error %v", testCase.id, response.Diagnostics, testCase.wantError)
		}
		if testCase.wantError {
			continue
		}
		var routeID, ruleID types.String
		response.State.GetAttribute(context.Background(), path.Root("route_id"), &routeID)
		response.State.GetAttribute(context.Background(), path.Root("id"), &ruleID)
		if routeID.ValueString() != "route-1" || ruleID.ValueString() != "rule-1" {
			t.Fatalf("%q: route_id = %v, id = %v", testCase.id, routeID, ruleID)
		}
	}
}

func TestInboundSenderForm(t *testing.T) {
	t.Parallel()

	for input, want := range map[string]string{
		"Partner.Example":       "partner.example",
		"CEO@Client.Example":    "ceo@client.example",
		"Bücher.example":        "xn--bcher-kva.example",
		"info@Bücher.example":   "info@xn--bcher-kva.example",
		"xn--bcher-kva.example": "xn--bcher-kva.example",
	} {
		if got := inboundSenderForm(input); got != want {
			t.Errorf("inboundSenderForm(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestRouteInboundRulesDataSource(t *testing.T) {
	t.Parallel()

	client, calls := inboundRuleTestClient(t, inboundRuleAPIResponse{http.StatusOK, inboundRuleList(
		inboundRuleJSON("rule-0", 1, "reject", `[{"type":"domain","value":"spam.example"}]`, `"2026-12-02T10:00:00Z"`),
		inboundRuleJSON(testInboundRuleID, 2, "allow", testInboundSendersJSON, "null"),
	)})
	underTest := &routeInboundRulesDataSource{client: client}
	var schemaResponse datasource.SchemaResponse
	underTest.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResponse)
	config := dataSourceConfig(t, schemaResponse.Schema, &routeInboundRulesDataSourceModel{RouteID: types.StringValue(testInboundRouteID)})

	response := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
	underTest.Read(context.Background(), datasource.ReadRequest{Config: config}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	if len(*calls) != 1 || (*calls)[0].method != http.MethodGet || (*calls)[0].path != "/v1/routes/"+testInboundRouteID+"/inbound-rules" {
		t.Fatalf("calls = %#v", *calls)
	}

	var state routeInboundRulesDataSourceModel
	if diags := response.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if len(state.Rules) != 2 {
		t.Fatalf("rules = %#v, want 2", state.Rules)
	}
	first, second := state.Rules[0], state.Rules[1]
	if first.ID.ValueString() != "rule-0" || first.Position.ValueInt64() != 1 || first.Action.ValueString() != "reject" || first.LastMatchedAt.ValueString() != "2026-12-02T10:00:00Z" {
		t.Fatalf("first rule = %#v", first)
	}
	if second.ID.ValueString() != testInboundRuleID || second.Position.ValueInt64() != 2 || !second.LastMatchedAt.IsNull() {
		t.Fatalf("second rule = %#v", second)
	}
	senders := second.Senders.Elements()
	if len(senders) != 2 {
		t.Fatalf("senders = %#v", senders)
	}
	email := senders[1].(types.Object).Attributes()
	if email["type"].(types.String).ValueString() != string(lettermint.InboundSenderTypeEmail) || email["value"].(types.String).ValueString() != "ceo@client.example" {
		t.Fatalf("second sender = %#v", email)
	}
}
