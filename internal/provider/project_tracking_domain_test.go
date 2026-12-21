package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type trackingDomainAPIResponse struct {
	status int
	body   string
}

// trackingDomainTestClient returns a client whose API answers each request
// with the next response, and records the requests it receives.
func trackingDomainTestClient(t *testing.T, responses ...trackingDomainAPIResponse) (*clientData, *[]domainAPICall) {
	t.Helper()

	calls := &[]domainAPICall{}
	client := dataSourceClient(t, func(request *http.Request) (*http.Response, error) {
		if got := request.Header.Get("Authorization"); got != "Bearer team-secret" {
			t.Errorf("Authorization = %q", got)
		}
		call := domainAPICall{method: request.Method, path: request.URL.EscapedPath(), query: request.URL.RawQuery}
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
			t.Fatalf("unexpected request %s %s?%s", call.method, call.path, call.query)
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

const trackingDomainPath = "/v1/projects/project-1/tracking-domain"

func trackingDomainJSON(domain string, verified bool) string {
	domainJSON := "null"
	if domain != "" {
		domainJSON = `"` + domain + `"`
	}
	if verified {
		return `{"domain":` + domainJSON + `,"verified":true,"active":true,"verified_at":"2026-11-26T09:00:00Z","last_verification_at":"2026-11-26T09:00:00Z","cname_target":"custom.ltrmnt.com"}`
	}
	return `{"domain":` + domainJSON + `,"verified":false,"active":false,"verified_at":null,"last_verification_at":null,"cname_target":"custom.ltrmnt.com"}`
}

func trackingDomainMutationJSON(domain string) string {
	return `{"data":` + trackingDomainJSON(domain, false) + `,"message":"The tracking domain has been saved."}`
}

func trackingDomainTestSchema(t *testing.T) resource.SchemaResponse {
	t.Helper()

	var response resource.SchemaResponse
	(&projectTrackingDomainResource{}).Schema(context.Background(), resource.SchemaRequest{}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics = %v", response.Diagnostics)
	}
	return response
}

func plannedTrackingDomain(domain string) projectTrackingDomainResourceModel {
	return projectTrackingDomainResourceModel{
		ID:                 types.StringUnknown(),
		ProjectID:          types.StringValue("project-1"),
		Domain:             types.StringValue(domain),
		CNAMETarget:        types.StringUnknown(),
		Verified:           types.BoolUnknown(),
		Active:             types.BoolUnknown(),
		VerifiedAt:         types.StringUnknown(),
		LastVerificationAt: types.StringUnknown(),
	}
}

func knownTrackingDomainState(domain string) projectTrackingDomainResourceModel {
	return projectTrackingDomainResourceModel{
		ID:                 types.StringValue("project-1"),
		ProjectID:          types.StringValue("project-1"),
		Domain:             types.StringValue(domain),
		CNAMETarget:        types.StringValue("custom.ltrmnt.com"),
		Verified:           types.BoolValue(false),
		Active:             types.BoolValue(false),
		VerifiedAt:         types.StringNull(),
		LastVerificationAt: types.StringNull(),
	}
}

func expectTrackingDomainPut(t *testing.T, call domainAPICall, domain string) {
	t.Helper()
	if call.method != http.MethodPut || call.path != trackingDomainPath || call.query != "" {
		t.Fatalf("request = %s %s?%s", call.method, call.path, call.query)
	}
	if len(call.body) != 1 || call.body["domain"] != domain {
		t.Fatalf("body = %#v, want only domain %q", call.body, domain)
	}
}

func TestProjectTrackingDomainCreate(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name       string
		configured string
		returned   string
	}{
		{name: "lower case", configured: "track.example.com", returned: "track.example.com"},
		{name: "keeps the configured spelling", configured: "Track.Example.com", returned: "track.example.com"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, calls := trackingDomainTestClient(t, trackingDomainAPIResponse{http.StatusOK, trackingDomainMutationJSON(testCase.returned)})
			schemaResponse := trackingDomainTestSchema(t)
			plan := tfsdk.Plan{Schema: schemaResponse.Schema}
			planned := plannedTrackingDomain(testCase.configured)
			if diags := plan.Set(context.Background(), &planned); diags.HasError() {
				t.Fatalf("plan diagnostics = %v", diags)
			}

			response := resource.CreateResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
			(&projectTrackingDomainResource{client: client}).Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("create diagnostics = %v", response.Diagnostics)
			}
			if len(*calls) != 1 {
				t.Fatalf("calls = %#v, want one", *calls)
			}
			expectTrackingDomainPut(t, (*calls)[0], testCase.configured)

			var state projectTrackingDomainResourceModel
			if diags := response.State.Get(context.Background(), &state); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}
			if state.ID.ValueString() != "project-1" || state.Domain.ValueString() != testCase.configured || state.CNAMETarget.ValueString() != "custom.ltrmnt.com" {
				t.Fatalf("state = %#v", state)
			}
			if state.Verified.ValueBool() || state.Active.ValueBool() || !state.VerifiedAt.IsNull() || !state.LastVerificationAt.IsNull() {
				t.Fatalf("state = %#v, want an unverified domain", state)
			}
		})
	}
}

func TestProjectTrackingDomainRead(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name        string
		response    trackingDomainAPIResponse
		wantRemoved bool
		wantDomain  string
	}{
		{
			name:       "verified in the background",
			response:   trackingDomainAPIResponse{http.StatusOK, trackingDomainJSON("track.example.com", true)},
			wantDomain: "track.example.com",
		},
		{
			name:       "changed outside Terraform",
			response:   trackingDomainAPIResponse{http.StatusOK, trackingDomainJSON("links.example.com", true)},
			wantDomain: "links.example.com",
		},
		{
			name:        "removed outside Terraform",
			response:    trackingDomainAPIResponse{http.StatusOK, trackingDomainJSON("", false)},
			wantRemoved: true,
		},
		{
			name:        "project deleted",
			response:    trackingDomainAPIResponse{http.StatusNotFound, `{"message":"Not found.","error_code":"RESOURCE_NOT_FOUND"}`},
			wantRemoved: true,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, calls := trackingDomainTestClient(t, testCase.response)
			schemaResponse := trackingDomainTestSchema(t)
			state := tfsdk.State{Schema: schemaResponse.Schema}
			previous := knownTrackingDomainState("track.example.com")
			if diags := state.Set(context.Background(), &previous); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}

			response := resource.ReadResponse{State: state}
			(&projectTrackingDomainResource{client: client}).Read(context.Background(), resource.ReadRequest{State: state}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("read diagnostics = %v", response.Diagnostics)
			}
			if call := (*calls)[0]; call.method != http.MethodGet || call.path != trackingDomainPath || call.query != "" {
				t.Fatalf("request = %s %s?%s", call.method, call.path, call.query)
			}
			if testCase.wantRemoved {
				if !response.State.Raw.IsNull() {
					t.Fatalf("state = %v, want removed", response.State.Raw)
				}
				return
			}

			var actual projectTrackingDomainResourceModel
			if diags := response.State.Get(context.Background(), &actual); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}
			if actual.Domain.ValueString() != testCase.wantDomain || !actual.Verified.ValueBool() || !actual.Active.ValueBool() || actual.VerifiedAt.ValueString() != "2026-11-26T09:00:00Z" {
				t.Fatalf("state = %#v", actual)
			}
		})
	}
}

func TestProjectTrackingDomainUpdateReplacesDomainInPlace(t *testing.T) {
	t.Parallel()

	client, calls := trackingDomainTestClient(t, trackingDomainAPIResponse{http.StatusOK, trackingDomainMutationJSON("links.example.com")})
	schemaResponse := trackingDomainTestSchema(t)
	state := tfsdk.State{Schema: schemaResponse.Schema}
	previous := knownTrackingDomainState("track.example.com")
	previous.Verified = types.BoolValue(true)
	if diags := state.Set(context.Background(), &previous); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	plan := tfsdk.Plan{Schema: schemaResponse.Schema}
	planned := plannedTrackingDomain("links.example.com")
	planned.ID = types.StringValue("project-1")
	if diags := plan.Set(context.Background(), &planned); diags.HasError() {
		t.Fatalf("plan diagnostics = %v", diags)
	}

	response := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
	(&projectTrackingDomainResource{client: client}).Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("update diagnostics = %v", response.Diagnostics)
	}
	if len(*calls) != 1 {
		t.Fatalf("calls = %#v, want one", *calls)
	}
	expectTrackingDomainPut(t, (*calls)[0], "links.example.com")

	var actual projectTrackingDomainResourceModel
	if diags := response.State.Get(context.Background(), &actual); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if actual.Domain.ValueString() != "links.example.com" || actual.Verified.ValueBool() || actual.CNAMETarget.IsUnknown() {
		t.Fatalf("state = %#v", actual)
	}
}

func TestProjectTrackingDomainDelete(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name      string
		response  trackingDomainAPIResponse
		wantError bool
	}{
		{name: "removed", response: trackingDomainAPIResponse{http.StatusNoContent, ""}},
		{name: "project already deleted", response: trackingDomainAPIResponse{http.StatusNotFound, `{"message":"Not found."}`}},
		{name: "forbidden", response: trackingDomainAPIResponse{http.StatusForbidden, `{"message":"Forbidden."}`}, wantError: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, calls := trackingDomainTestClient(t, testCase.response)
			schemaResponse := trackingDomainTestSchema(t)
			state := tfsdk.State{Schema: schemaResponse.Schema}
			previous := knownTrackingDomainState("track.example.com")
			if diags := state.Set(context.Background(), &previous); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}

			response := resource.DeleteResponse{State: state}
			(&projectTrackingDomainResource{client: client}).Delete(context.Background(), resource.DeleteRequest{State: state}, &response)
			if response.Diagnostics.HasError() != testCase.wantError {
				t.Fatalf("delete diagnostics = %v, want error %t", response.Diagnostics, testCase.wantError)
			}
			if call := (*calls)[0]; call.method != http.MethodDelete || call.path != trackingDomainPath || call.query != "" || call.body != nil {
				t.Fatalf("request = %#v", call)
			}
		})
	}
}

func TestProjectTrackingDomainImportUsesProjectID(t *testing.T) {
	t.Parallel()

	schemaResponse := trackingDomainTestSchema(t)
	response := resource.ImportStateResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
	if diags := response.State.Set(context.Background(), &projectTrackingDomainResourceModel{
		ID: types.StringNull(), ProjectID: types.StringNull(), Domain: types.StringNull(), CNAMETarget: types.StringNull(),
		Verified: types.BoolNull(), Active: types.BoolNull(), VerifiedAt: types.StringNull(), LastVerificationAt: types.StringNull(),
	}); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	(&projectTrackingDomainResource{}).ImportState(context.Background(), resource.ImportStateRequest{ID: "project-1"}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("import diagnostics = %v", response.Diagnostics)
	}
	var state projectTrackingDomainResourceModel
	if diags := response.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if state.ID.ValueString() != "project-1" || state.ProjectID.ValueString() != "project-1" {
		t.Fatalf("state = %#v", state)
	}
}

func TestProjectTrackingDomainValidatesDocumentedDomainFormat(t *testing.T) {
	t.Parallel()

	for domain, valid := range map[string]bool{
		"track.example.com":     true,
		"Track.Example.com":     true,
		"t-1.example.co.uk":     true,
		"example":               false,
		"-track.example.com":    false,
		"track.example.com.":    false,
		"https://track.example": false,
		"track_1.example.com":   false,
	} {
		if got := trackingDomainPattern.MatchString(domain); got != valid {
			t.Errorf("pattern match %q = %t, want %t", domain, got, valid)
		}
	}
}

func TestVerifyProjectTrackingDomainAction(t *testing.T) {
	t.Parallel()

	verified := `{"data":{"domain":"track.example.com","verified":true,"verified_at":"2026-11-26T09:00:00Z","expected_cname":"custom.ltrmnt.com","found_cname":"custom.ltrmnt.com","temporary_error":false},"message":"The tracking domain is verified."}`
	wrongTarget := `{"data":{"domain":"track.example.com","verified":false,"verified_at":null,"expected_cname":"custom.ltrmnt.com","found_cname":"elsewhere.example.net","temporary_error":false},"message":"The CNAME record points to another target."}`
	lookupFailed := `{"data":{"domain":"track.example.com","verified":false,"verified_at":null,"expected_cname":"custom.ltrmnt.com","found_cname":null,"temporary_error":true},"message":"The DNS lookup failed."}`
	noDomain := `{"message":"The project has no custom tracking domain.","error_code":"VALIDATION_ERROR"}`

	for _, testCase := range []struct {
		name         string
		response     trackingDomainAPIResponse
		wantProgress string
		wantError    []string
	}{
		{
			name:         "verified",
			response:     trackingDomainAPIResponse{http.StatusOK, verified},
			wantProgress: "The tracking domain is verified.",
		},
		{
			name:      "wrong target",
			response:  trackingDomainAPIResponse{http.StatusUnprocessableEntity, wrongTarget},
			wantError: []string{"The CNAME record points to another target.", "Expected CNAME: custom.ltrmnt.com", "Found CNAME: elsewhere.example.net"},
		},
		{
			name:      "lookup failed",
			response:  trackingDomainAPIResponse{http.StatusUnprocessableEntity, lookupFailed},
			wantError: []string{"Found CNAME: none", "Invoke the action again later."},
		},
		{
			name:      "no custom tracking domain",
			response:  trackingDomainAPIResponse{http.StatusUnprocessableEntity, noDomain},
			wantError: []string{"The project has no custom tracking domain."},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()

			client, calls := trackingDomainTestClient(t, testCase.response)
			var schemaResponse action.SchemaResponse
			(&verifyProjectTrackingDomainAction{}).Schema(ctx, action.SchemaRequest{}, &schemaResponse)

			var progress string
			response := &action.InvokeResponse{SendProgress: func(event action.InvokeProgressEvent) { progress = event.Message }}
			(&verifyProjectTrackingDomainAction{client: client}).Invoke(ctx, action.InvokeRequest{Config: actionConfig(ctx, schemaResponse.Schema, map[string]string{"project_id": "project-1"})}, response)

			if call := (*calls)[0]; call.method != http.MethodPost || call.path != trackingDomainPath+"/verify" || call.query != "" || call.body != nil {
				t.Fatalf("request = %#v", call)
			}
			if testCase.wantError == nil {
				if response.Diagnostics.HasError() {
					t.Fatalf("invoke diagnostics = %v", response.Diagnostics)
				}
				if progress != testCase.wantProgress {
					t.Fatalf("progress = %q, want %q", progress, testCase.wantProgress)
				}
				return
			}
			if !response.Diagnostics.HasError() {
				t.Fatal("invoke succeeded, want an error")
			}
			detail := response.Diagnostics.Errors()[0].Detail()
			for _, want := range testCase.wantError {
				if !strings.Contains(detail, want) {
					t.Errorf("error detail = %q, want %q", detail, want)
				}
			}
			if testCase.name == "no custom tracking domain" && strings.Contains(detail, "Expected CNAME") {
				t.Errorf("error detail = %q, want no CNAME outcome", detail)
			}
		})
	}
}

func TestProjectDataSourceReadsTrackingDomain(t *testing.T) {
	t.Parallel()

	project := `{"id":"project-1","name":"Application","delivery_mode":"live","smtp_enabled":false,"redact_email_content":false,"default_route_id":null,"token_generated_at":null,"token_last_used_at":null,"token_last_used_ip":null,"created_at":"2026-09-29T00:00:00Z","updated_at":"2026-09-29T00:00:00Z"`
	for _, testCase := range []struct {
		name       string
		body       string
		wantNull   bool
		wantDomain types.String
	}{
		{name: "custom domain", body: project + `,"tracking_domain":` + trackingDomainJSON("track.example.com", true) + `}`, wantDomain: types.StringValue("track.example.com")},
		{name: "Lettermint tracking domain", body: project + `,"tracking_domain":` + trackingDomainJSON("", false) + `}`, wantDomain: types.StringNull()},
		{name: "absent", body: project + `}`, wantNull: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, calls := trackingDomainTestClient(t, trackingDomainAPIResponse{http.StatusOK, testCase.body})
			underTest := &projectDataSource{client: client}
			var schemaResponse datasource.SchemaResponse
			underTest.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResponse)
			config := projectDataSourceModel{ID: types.StringValue("project-1"), TrackingDomain: types.ObjectNull(projectTrackingDomainObjectType().AttrTypes)}
			response := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
			underTest.Read(context.Background(), datasource.ReadRequest{Config: dataSourceConfig(t, schemaResponse.Schema, &config)}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("read diagnostics = %v", response.Diagnostics)
			}
			if call := (*calls)[0]; call.method != http.MethodGet || call.path != "/v1/projects/project-1" || call.query != "" {
				t.Fatalf("request = %#v", call)
			}

			var state projectDataSourceModel
			if diags := response.State.Get(context.Background(), &state); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}
			if state.DeliveryMode.ValueString() != "live" {
				t.Fatalf("delivery_mode = %v, want live", state.DeliveryMode)
			}
			if testCase.wantNull {
				if !state.TrackingDomain.IsNull() {
					t.Fatalf("tracking_domain = %v, want null", state.TrackingDomain)
				}
				return
			}
			attributes := state.TrackingDomain.Attributes()
			if !attributes["domain"].Equal(testCase.wantDomain) || !attributes["cname_target"].Equal(types.StringValue("custom.ltrmnt.com")) {
				t.Fatalf("tracking_domain = %v", state.TrackingDomain)
			}
		})
	}
}

func TestProjectResourceDoesNotExposeTrackingDomain(t *testing.T) {
	t.Parallel()

	// lettermint_project_tracking_domain manages the domain. The project
	// create and update responses do not contain it.
	var projectSchema resource.SchemaResponse
	(&projectResource{}).Schema(context.Background(), resource.SchemaRequest{}, &projectSchema)
	if _, ok := projectSchema.Schema.Attributes["tracking_domain"]; ok {
		t.Error("project resource must not expose tracking_domain")
	}
}
