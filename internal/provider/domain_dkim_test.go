package provider

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/lettermint/lettermint-go/v3"
)

const (
	dkimLegacyRecord = `{"id":"record-1","type":"TXT","hostname":"lm._domainkey","fqdn":"lm._domainkey.example.com","content":"v=DKIM1; k=rsa; p=key","status":"verified","purpose":"dkim_legacy","verification_scope":"required","required_for_verification":true,"verified_at":"2026-09-29T00:00:00Z","last_checked_at":"2026-09-29T00:00:00Z"}`
	dkimCNAMERecord1 = `{"id":"record-2","type":"CNAME","hostname":"lm1._domainkey","fqdn":"lm1._domainkey.example.com","content":"lm1.example.dkim.lettermint.co","status":"pending","purpose":"dkim_primary","verification_scope":"migration","required_for_verification":false,"verified_at":null,"last_checked_at":null}`
	dkimCNAMERecord2 = `{"id":"record-3","type":"CNAME","hostname":"lm2._domainkey","fqdn":"lm2._domainkey.example.com","content":"lm2.example.dkim.lettermint.co","status":"pending","purpose":"dkim_secondary","verification_scope":"migration","required_for_verification":false,"verified_at":null,"last_checked_at":null}`
)

func dkimDomainJSON(mode, transition, records string) string {
	body := `{"id":"domain-1","domain":"example.com","dkim_mode":"` + mode + `","rotation_ready":false,"dkim_transition":` + transition + `,"status_changed_at":null,"created_at":"2026-09-29T00:00:00Z"`
	if records != "" {
		body += `,"dns_records":[` + records + `]`
	}
	return body + "}"
}

func dkimMutationJSON(message, domain string) string {
	return `{"message":"` + message + `","data":` + domain + `}`
}

func TestDomainDKIMActionsUseDocumentedRequests(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name         string
		method       string
		path         string
		status       int
		responseBody string
		action       action.Action
		wantProgress []string
	}{
		{
			name:   "start the managed DKIM upgrade",
			method: http.MethodPost,
			path:   "/v1/domains/domain-1/dkim/upgrade",
			status: http.StatusAccepted,
			responseBody: dkimMutationJSON("DKIM upgrade started.", dkimDomainJSON("legacy_txt",
				`{"type":"legacy_upgrade","state":"awaiting_dns","completes_after":null}`,
				dkimLegacyRecord+","+dkimCNAMERecord1+","+dkimCNAMERecord2)),
			action: &startDomainDKIMUpgradeAction{},
			wantProgress: []string{
				"DKIM upgrade started.",
				"DKIM transition legacy_upgrade of example.com is in state awaiting_dns.",
				"Add DNS record CNAME lm1._domainkey.example.com with content lm1.example.dkim.lettermint.co (record ID record-2, status pending).",
				"Add DNS record CNAME lm2._domainkey.example.com with content lm2.example.dkim.lettermint.co (record ID record-3, status pending).",
			},
		},
		{
			name:         "start on a domain that already uses managed DKIM",
			method:       http.MethodPost,
			path:         "/v1/domains/domain-1/dkim/upgrade",
			status:       http.StatusOK,
			responseBody: dkimMutationJSON("The domain already uses managed DKIM.", dkimDomainJSON("managed_cname", "null", "")),
			action:       &startDomainDKIMUpgradeAction{},
			wantProgress: []string{
				"The domain already uses managed DKIM.",
				"example.com has no DKIM transition in progress. DKIM mode: managed_cname.",
			},
		},
		{
			name:   "activate the managed DKIM upgrade",
			method: http.MethodPost,
			path:   "/v1/domains/domain-1/dkim/upgrade/activate",
			status: http.StatusOK,
			responseBody: dkimMutationJSON("DKIM upgrade activated.", dkimDomainJSON("legacy_txt",
				`{"type":"legacy_upgrade","state":"grace_period","completes_after":"2026-10-06T00:00:00Z"}`,
				dkimLegacyRecord+","+dkimCNAMERecord1+","+dkimCNAMERecord2)),
			action: &activateDomainDKIMUpgradeAction{},
			wantProgress: []string{
				"DKIM upgrade activated.",
				"DKIM transition legacy_upgrade of example.com is in state grace_period and completes after 2026-10-06T00:00:00Z.",
			},
		},
		{
			name:         "cancel the managed DKIM upgrade",
			method:       http.MethodDelete,
			path:         "/v1/domains/domain-1/dkim/upgrade",
			status:       http.StatusOK,
			responseBody: dkimMutationJSON("DKIM upgrade cancelled.", dkimDomainJSON("legacy_txt", "null", dkimLegacyRecord)),
			action:       &cancelDomainDKIMUpgradeAction{},
			wantProgress: []string{
				"DKIM upgrade cancelled.",
				"example.com has no DKIM transition in progress. DKIM mode: legacy_txt.",
			},
		},
		{
			name:   "rotate the DKIM key",
			method: http.MethodPost,
			path:   "/v1/domains/domain-1/dkim/rotate",
			status: http.StatusAccepted,
			responseBody: dkimMutationJSON("DKIM key rotation started.", dkimDomainJSON("managed_cname",
				`{"type":"rotation","state":"preparing","completes_after":null}`, "")),
			action: &rotateDomainDKIMKeyAction{},
			wantProgress: []string{
				"DKIM key rotation started.",
				"DKIM transition rotation of example.com is in state preparing.",
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			client := dkimTestClient(t, func(request *http.Request) (int, string) {
				if request.Method != testCase.method || request.URL.EscapedPath() != testCase.path || request.URL.RawQuery != "" {
					t.Errorf("request = %s %s?%s", request.Method, request.URL.EscapedPath(), request.URL.RawQuery)
				}
				if request.Body != nil {
					body, err := io.ReadAll(request.Body)
					if err != nil {
						t.Errorf("read body: %v", err)
					}
					if len(body) != 0 {
						t.Errorf("body = %q", body)
					}
				}
				return testCase.status, testCase.responseBody
			})

			var progress []string
			response := &action.InvokeResponse{SendProgress: func(event action.InvokeProgressEvent) { progress = append(progress, event.Message) }}
			invokeDKIMTestAction(ctx, t, testCase.action, client, response)
			if response.Diagnostics.HasError() {
				t.Fatalf("invoke diagnostics = %v", response.Diagnostics)
			}
			if !slices.Equal(progress, testCase.wantProgress) {
				t.Fatalf("progress = %q, want %q", progress, testCase.wantProgress)
			}
		})
	}
}

func TestDomainDKIMActionsReportAPIErrors(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name        string
		action      action.Action
		errorCode   string
		wantSummary string
	}{
		{name: "start", action: &startDomainDKIMUpgradeAction{}, errorCode: "DKIM_UPGRADE_UNAVAILABLE", wantSummary: "Cannot start domain DKIM upgrade"},
		{name: "activate", action: &activateDomainDKIMUpgradeAction{}, errorCode: "DKIM_UPGRADE_NOT_READY", wantSummary: "Cannot activate domain DKIM upgrade"},
		{name: "cancel", action: &cancelDomainDKIMUpgradeAction{}, errorCode: "DKIM_UPGRADE_IN_GRACE_PERIOD", wantSummary: "Cannot cancel domain DKIM upgrade"},
		{name: "rotate", action: &rotateDomainDKIMKeyAction{}, errorCode: "DKIM_ROTATION_UNAVAILABLE", wantSummary: "Cannot rotate domain DKIM key"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			client := dkimTestClient(t, func(*http.Request) (int, string) {
				return http.StatusUnprocessableEntity, `{"error":{"code":"` + testCase.errorCode + `","message":"The request cannot be completed."}}`
			})

			progressSent := false
			response := &action.InvokeResponse{SendProgress: func(action.InvokeProgressEvent) { progressSent = true }}
			invokeDKIMTestAction(ctx, t, testCase.action, client, response)
			if !response.Diagnostics.HasError() {
				t.Fatal("invoke succeeded, want an error")
			}
			if got := response.Diagnostics.Errors()[0].Summary(); got != testCase.wantSummary {
				t.Fatalf("summary = %q, want %q", got, testCase.wantSummary)
			}
			if !strings.Contains(response.Diagnostics.Errors()[0].Detail(), testCase.errorCode) {
				t.Fatalf("detail = %q, want the error code %s", response.Diagnostics.Errors()[0].Detail(), testCase.errorCode)
			}
			if progressSent {
				t.Fatal("progress was sent for a failed request")
			}
		})
	}
}

func TestDomainModelMapsDKIMTransition(t *testing.T) {
	t.Parallel()

	completesAfter := "2026-10-06T00:00:00Z"
	for _, testCase := range []struct {
		name       string
		transition lettermint.Nullable[lettermint.DomainDkimTransition]
		wantNull   bool
		want       map[string]types.String
	}{
		{name: "absent", wantNull: true},
		{name: "null", transition: lettermint.Null[lettermint.DomainDkimTransition](), wantNull: true},
		{
			name:       "awaiting DNS",
			transition: lettermint.Value(lettermint.DomainDkimTransition{Type: lettermint.DkimTransitionTypeLegacyUpgrade, State: lettermint.DkimTransitionPhaseAwaitingDNS}),
			want:       map[string]types.String{"type": types.StringValue("legacy_upgrade"), "state": types.StringValue("awaiting_dns"), "completes_after": types.StringNull()},
		},
		{
			name:       "grace period",
			transition: lettermint.Value(lettermint.DomainDkimTransition{Type: lettermint.DkimTransitionTypeRotation, State: lettermint.DkimTransitionPhaseGracePeriod, CompletesAfter: &completesAfter}),
			want:       map[string]types.String{"type": types.StringValue("rotation"), "state": types.StringValue("grace_period"), "completes_after": types.StringValue(completesAfter)},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			actual := domainModelFromAPI(lettermint.DomainData{ID: "domain-1", Domain: "example.com", DkimTransition: testCase.transition}, domainResourceModel{})
			assertDKIMTransition(t, actual.DKIMTransition, testCase.wantNull, testCase.want)
		})
	}
}

// TestDomainReadShowsDKIMTransitionAndKeepsDNSRecords covers an upgrade that
// started outside Terraform. If the response omits the requested DNS
// records, the provider must retain those it already has.
func TestDomainReadShowsDKIMTransitionAndKeepsDNSRecords(t *testing.T) {
	t.Parallel()

	underTest, calls := domainProjectsTestResource(t, dkimDomainJSON("legacy_txt", `{"type":"legacy_upgrade","state":"awaiting_dns","completes_after":null}`, ""))
	schemaResponse := domainProjectsTestSchema(t)
	state := tfsdk.State{Schema: schemaResponse.Schema}
	previous := knownDomainState(types.SetNull(types.StringType))
	if diags := state.Set(context.Background(), &previous); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}

	response := resource.ReadResponse{State: state}
	underTest.Read(context.Background(), resource.ReadRequest{State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	if call := (*calls)[0]; call.method != http.MethodGet || call.path != "/v1/domains/domain-1" || call.query != "include=dnsRecords" {
		t.Fatalf("request = %s %s?%s", call.method, call.path, call.query)
	}

	var actual domainResourceModel
	if diags := response.State.Get(context.Background(), &actual); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	assertDKIMTransition(t, actual.DKIMTransition, false, map[string]types.String{
		"type": types.StringValue("legacy_upgrade"), "state": types.StringValue("awaiting_dns"), "completes_after": types.StringNull(),
	})
	if actual.DKIMMode.ValueString() != "legacy_txt" {
		t.Fatalf("dkim_mode = %s, want legacy_txt", actual.DKIMMode)
	}
	if domainDNSRecordID(t, actual.DNSRecords) != "record-1" {
		t.Fatalf("DNS records were not preserved: %#v", actual.DNSRecords)
	}
}

func TestDomainImportAndRefreshDNSRecords(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, calls := domainProjectsTestResource(t,
		dkimDomainJSON("legacy_txt", "null", dkimLegacyRecord),
		dkimDomainJSON("managed_cname", "null", dkimCNAMERecord1+","+dkimCNAMERecord2),
	)
	schema := domainProjectsTestSchema(t)
	imported := resource.ImportStateResponse{State: tfsdk.State{
		Schema: schema.Schema, Raw: tftypes.NewValue(schema.Schema.Type().TerraformType(ctx), nil),
	}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "domain-1"}, &imported)
	if imported.Diagnostics.HasError() {
		t.Fatal(imported.Diagnostics)
	}
	state := imported.State
	for i, want := range [][]string{{"record-1"}, {"record-2", "record-3"}} {
		resp := resource.ReadResponse{State: state}
		r.Read(ctx, resource.ReadRequest{State: state}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
		if call := (*calls)[i]; call.method != http.MethodGet || call.path != "/v1/domains/domain-1" || call.query != "include=dnsRecords" {
			t.Fatalf("request = %#v", call)
		}
		state = resp.State
		var model domainResourceModel
		if diags := state.Get(ctx, &model); diags.HasError() {
			t.Fatal(diags)
		}
		if !model.ProjectIDs.IsNull() {
			t.Fatal("import started managing project assignments")
		}
		var ids []string
		for _, record := range model.DNSRecords.Elements() {
			ids = append(ids, record.(types.Object).Attributes()["id"].(types.String).ValueString())
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("read %d: record IDs = %v, want %v", i, ids, want)
		}
	}
}

func assertDKIMTransition(t *testing.T, actual types.Object, wantNull bool, want map[string]types.String) {
	t.Helper()

	if wantNull {
		if !actual.IsNull() {
			t.Fatalf("dkim_transition = %#v, want null", actual)
		}
		return
	}
	if actual.IsNull() || actual.IsUnknown() {
		t.Fatalf("dkim_transition = %#v, want a known value", actual)
	}
	attributes := actual.Attributes()
	if len(attributes) != len(want) {
		t.Fatalf("dkim_transition attributes = %#v, want %#v", attributes, want)
	}
	for name, value := range want {
		if !attributes[name].Equal(value) {
			t.Errorf("dkim_transition.%s = %s, want %s", name, attributes[name], value)
		}
	}
}

func dkimTestClient(t *testing.T, respond func(*http.Request) (int, string)) *clientData {
	t.Helper()

	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if got := request.Header.Get("Authorization"); got != "Bearer team-secret" {
			t.Errorf("Authorization = %q", got)
		}
		status, body := respond(request)
		return &http.Response{
			StatusCode: status,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    request,
		}, nil
	})}
	api, err := lettermint.New(lettermint.WithTeamToken("team-secret"), lettermint.WithBaseURL("https://api.example.test/v1"), lettermint.WithHTTPClient(client))
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return &clientData{Client: api}
}

func invokeDKIMTestAction(ctx context.Context, t *testing.T, underTest action.Action, client *clientData, response *action.InvokeResponse) {
	t.Helper()

	configurable, ok := underTest.(action.ActionWithConfigure)
	if !ok {
		t.Fatalf("%T does not accept provider data", underTest)
	}
	var configureResponse action.ConfigureResponse
	configurable.Configure(ctx, action.ConfigureRequest{ProviderData: client}, &configureResponse)
	if configureResponse.Diagnostics.HasError() {
		t.Fatalf("configure diagnostics = %v", configureResponse.Diagnostics)
	}

	var schemaResponse action.SchemaResponse
	underTest.Schema(ctx, action.SchemaRequest{}, &schemaResponse)
	underTest.Invoke(ctx, action.InvokeRequest{Config: actionConfig(ctx, schemaResponse.Schema, map[string]string{"domain_id": "domain-1"})}, response)
}
