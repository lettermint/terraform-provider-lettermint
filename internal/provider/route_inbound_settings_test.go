package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/lettermint/lettermint-go/v3"
)

type routeAPICall struct {
	method string
	path   string
	body   map[string]any
}

// routeInboundTestClient returns a client whose API answers each request with
// the next response, and records the requests it receives.
func routeInboundTestClient(t *testing.T, responses ...string) (*clientData, *[]routeAPICall) {
	t.Helper()

	calls := &[]routeAPICall{}
	client := dataSourceClient(t, func(request *http.Request) (*http.Response, error) {
		call := routeAPICall{method: request.Method, path: request.URL.EscapedPath()}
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
		status := http.StatusOK
		if call.method == http.MethodPost {
			status = http.StatusCreated
		}
		return &http.Response{
			StatusCode: status,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(responses[len(*calls)-1])),
			Request:    request,
		}, nil
	})
	return client, calls
}

func inboundRouteResponse(inboundSettings string) string {
	return `{"id":"route-1","project_id":"` + testProjectID + `","slug":"support","name":"Support","route_type":"inbound","is_default":false,` +
		`"inbound_address":"support@inbound.lettermint.co","inbound_mx_hostname":"mx.example.test","inbound_domain":null,"inbound_domain_verified_at":null,` +
		`"inbound_spam_threshold":null,"attachment_delivery":"inline",` + inboundSettings + `,` +
		`"settings":{},"created_at":"2026-09-29T00:00:00Z","updated_at":"2026-09-29T00:00:00Z"}`
}

func unknownRouteModel() routeResourceModel {
	return routeResourceModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue(testProjectID), Slug: types.StringUnknown(), Name: types.StringValue("Support"),
		RouteType: types.StringValue("inbound"), IsDefault: types.BoolUnknown(), InboundAddress: types.StringUnknown(),
		InboundDomain: types.StringUnknown(), InboundDomainVerifiedAt: types.StringUnknown(), InboundMXHostname: types.StringUnknown(),
		InboundSpamThreshold: types.Float64Unknown(), InboundUnmatchedAction: types.StringUnknown(), InboundQuarantineMalware: types.BoolUnknown(),
		AttachmentDelivery: types.StringUnknown(), TrackOpens: types.BoolUnknown(), TrackClicks: types.BoolUnknown(),
		GeneratePlaintextFallback: types.BoolUnknown(), SuppressAutoResponders: types.BoolUnknown(), SuppressDisposableRecipients: types.BoolUnknown(),
		TLS: types.StringUnknown(), DisableHostedUnsubscribe: types.BoolUnknown(), RedactEmailContent: types.BoolUnknown(),
		CreatedAt: types.StringUnknown(), UpdatedAt: types.StringUnknown(),
	}
}

func TestRouteCreateSendsInboundSettingsInTheUpdate(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name         string
		action       types.String
		malware      types.Bool
		responses    []string
		wantInbound  map[string]any
		wantAction   string
		wantMalware  bool
		wantRequests int
	}{
		{
			name:         "values from the API",
			action:       types.StringUnknown(),
			malware:      types.BoolUnknown(),
			responses:    []string{`{"message":"Route created successfully.","data":` + inboundRouteResponse(`"inbound_unmatched_action":"spam_filter","inbound_quarantine_malware":true`) + `}`},
			wantAction:   "spam_filter",
			wantMalware:  true,
			wantRequests: 1,
		},
		{
			name:    "configured values",
			action:  types.StringValue("reject"),
			malware: types.BoolValue(false),
			responses: []string{
				`{"message":"Route created successfully.","data":` + inboundRouteResponse(`"inbound_unmatched_action":"spam_filter","inbound_quarantine_malware":true`) + `}`,
				`{"message":"Route updated successfully.","data":` + inboundRouteResponse(`"inbound_unmatched_action":"reject","inbound_quarantine_malware":false`) + `}`,
			},
			wantInbound:  map[string]any{"inbound_unmatched_action": "reject", "inbound_quarantine_malware": false},
			wantAction:   "reject",
			wantMalware:  false,
			wantRequests: 2,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, calls := routeInboundTestClient(t, testCase.responses...)
			var schemaResponse resource.SchemaResponse
			(&routeResource{}).Schema(context.Background(), resource.SchemaRequest{}, &schemaResponse)
			if schemaResponse.Diagnostics.HasError() {
				t.Fatalf("schema diagnostics = %v", schemaResponse.Diagnostics)
			}
			model := unknownRouteModel()
			model.InboundUnmatchedAction = testCase.action
			model.InboundQuarantineMalware = testCase.malware
			plan := tfsdk.Plan{Schema: schemaResponse.Schema}
			if diags := plan.Set(context.Background(), &model); diags.HasError() {
				t.Fatalf("plan diagnostics = %v", diags)
			}

			response := resource.CreateResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
			(&routeResource{client: client}).Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("create diagnostics = %v", response.Diagnostics)
			}
			if len(*calls) != testCase.wantRequests {
				t.Fatalf("calls = %#v, want %d", *calls, testCase.wantRequests)
			}
			create := (*calls)[0]
			if create.method != http.MethodPost || create.path != "/v1/projects/"+testProjectID+"/routes" {
				t.Fatalf("create request = %s %s", create.method, create.path)
			}
			if want := map[string]any{"name": "Support", "route_type": "inbound"}; !reflect.DeepEqual(create.body, want) {
				t.Fatalf("create body = %#v, want %#v", create.body, want)
			}
			if testCase.wantInbound != nil {
				update := (*calls)[1]
				if update.method != http.MethodPut || update.path != "/v1/routes/route-1" {
					t.Fatalf("update request = %s %s", update.method, update.path)
				}
				if want := map[string]any{"inbound_settings": testCase.wantInbound}; !reflect.DeepEqual(update.body, want) {
					t.Fatalf("update body = %#v, want %#v", update.body, want)
				}
			}

			var state routeResourceModel
			if diags := response.State.Get(context.Background(), &state); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}
			if state.InboundMXHostname.ValueString() != "mx.example.test" {
				t.Fatalf("inbound_mx_hostname = %s", state.InboundMXHostname)
			}
			if state.InboundUnmatchedAction.ValueString() != testCase.wantAction {
				t.Fatalf("inbound_unmatched_action = %s, want %s", state.InboundUnmatchedAction, testCase.wantAction)
			}
			if state.InboundQuarantineMalware.IsNull() || state.InboundQuarantineMalware.ValueBool() != testCase.wantMalware {
				t.Fatalf("inbound_quarantine_malware = %s, want %t", state.InboundQuarantineMalware, testCase.wantMalware)
			}
		})
	}
}

func TestRouteUpdateSendsChangedInboundSettings(t *testing.T) {
	t.Parallel()

	client, calls := routeInboundTestClient(t,
		`{"message":"Route updated successfully.","data":`+inboundRouteResponse(`"inbound_unmatched_action":"quarantine","inbound_quarantine_malware":true`)+`}`,
	)
	var schemaResponse resource.SchemaResponse
	(&routeResource{}).Schema(context.Background(), resource.SchemaRequest{}, &schemaResponse)

	prior := routeModelFromAPI(mustRouteData(t, inboundRouteResponse(`"inbound_unmatched_action":"spam_filter","inbound_quarantine_malware":true`)))
	state := tfsdk.State{Schema: schemaResponse.Schema}
	if diags := state.Set(context.Background(), &prior); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	model := unknownRouteModel()
	model.ID = types.StringValue("route-1")
	model.InboundUnmatchedAction = types.StringValue("quarantine")
	plan := tfsdk.Plan{Schema: schemaResponse.Schema}
	if diags := plan.Set(context.Background(), &model); diags.HasError() {
		t.Fatalf("plan diagnostics = %v", diags)
	}

	response := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
	(&routeResource{client: client}).Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("update diagnostics = %v", response.Diagnostics)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %#v, want 1", *calls)
	}
	want := map[string]any{"name": "Support", "inbound_settings": map[string]any{"inbound_unmatched_action": "quarantine"}}
	if call := (*calls)[0]; call.method != http.MethodPut || call.path != "/v1/routes/route-1" || !reflect.DeepEqual(call.body, want) {
		t.Fatalf("update request = %s %s %#v, want %#v", call.method, call.path, call.body, want)
	}

	var updated routeResourceModel
	if diags := response.State.Get(context.Background(), &updated); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if updated.InboundUnmatchedAction.ValueString() != "quarantine" || !updated.InboundQuarantineMalware.ValueBool() {
		t.Fatalf("updated state = %#v", updated)
	}
}

func TestRouteDataSourceReadsInboundSettings(t *testing.T) {
	t.Parallel()

	client, calls := routeInboundTestClient(t, inboundRouteResponse(`"inbound_unmatched_action":"reject","inbound_quarantine_malware":false`))
	var schemaResponse datasource.SchemaResponse
	(&routeDataSource{}).Schema(context.Background(), datasource.SchemaRequest{}, &schemaResponse)
	config := routeResourceModel{ID: types.StringValue("route-1")}
	response := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
	(&routeDataSource{client: client}).Read(context.Background(), datasource.ReadRequest{Config: dataSourceConfig(t, schemaResponse.Schema, &config)}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	if len(*calls) != 1 || (*calls)[0].method != http.MethodGet || (*calls)[0].path != "/v1/routes/route-1" {
		t.Fatalf("calls = %#v", *calls)
	}

	var state routeResourceModel
	if diags := response.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if state.InboundMXHostname.ValueString() != "mx.example.test" || state.InboundUnmatchedAction.ValueString() != "reject" ||
		state.InboundQuarantineMalware.IsNull() || state.InboundQuarantineMalware.ValueBool() {
		t.Fatalf("state = %#v", state)
	}
}

func mustRouteData(t *testing.T, body string) lettermint.RouteData {
	t.Helper()

	var route lettermint.RouteData
	if err := json.Unmarshal([]byte(body), &route); err != nil {
		t.Fatalf("decode route: %v", err)
	}
	return route
}
