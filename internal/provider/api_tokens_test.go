package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const (
	testTeamTokenID    = "team-token-1"
	testProjectTokenID = "project-token-1"
)

// tokenAPICall is one expected request and the response that the fake API
// sends for it.
type tokenAPICall struct {
	method string
	path   string
	query  string
	body   map[string]any
	status int
	reply  string
}

// tokenAPIClient returns a client whose API expects the calls in order.
func tokenAPIClient(t *testing.T, calls ...tokenAPICall) (*clientData, *int) {
	t.Helper()
	count := new(int)
	client := dataSourceClient(t, func(request *http.Request) (*http.Response, error) {
		*count++
		if *count > len(calls) {
			t.Fatalf("unexpected request %s %s?%s", request.Method, request.URL.EscapedPath(), request.URL.RawQuery)
		}
		call := calls[*count-1]
		wantQuery, _ := url.ParseQuery(call.query)
		if request.Method != call.method || request.URL.EscapedPath() != call.path || !reflect.DeepEqual(request.URL.Query(), wantQuery) {
			t.Errorf("request %d = %s %s?%s, want %s %s?%s", *count, request.Method, request.URL.EscapedPath(), request.URL.RawQuery, call.method, call.path, call.query)
		}
		if got := request.Header.Get("Authorization"); got != "Bearer team-secret" {
			t.Errorf("Authorization = %q", got)
		}
		var body map[string]any
		if request.Body != nil {
			raw, _ := io.ReadAll(request.Body)
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &body); err != nil {
					t.Errorf("decode body %q: %v", raw, err)
				}
			}
		}
		if !reflect.DeepEqual(body, call.body) {
			t.Errorf("request %d body = %#v, want %#v", *count, body, call.body)
		}
		return &http.Response{
			StatusCode: call.status,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(call.reply)),
			Request:    request,
		}, nil
	})
	return client, count
}

func page(data string, next string) string {
	cursor := "null"
	if next != "" {
		cursor = `"` + next + `"`
	}
	return `{"data":[` + data + `],"path":null,"per_page":30,"next_cursor":` + cursor + `,"next_page_url":null,"prev_cursor":null,"prev_page_url":null}`
}

func teamTokenJSON(id, name, abilities, expiresAt string) string {
	return `{"id":"` + id + `","name":"` + name + `","abilities":` + abilities + `,"allowed_ips":["192.0.2.0/24"],"created_via":"api","expires_at":` + expiresAt + `,"last_used_at":null,"created_at":"2026-12-01T00:00:00.000000Z"}`
}

func projectTokenJSON(id, name string) string {
	return `{"id":"` + id + `","project_id":"` + testProjectID + `","name":"` + name + `","short_token":true,"created_via":"api","allowed_ips":[],"last_used_at":null,"created_at":"2026-12-01T00:00:00.000000Z"}`
}

func stringSet(values ...string) types.Set {
	return stringSetValue(values)
}

func knownTeamTokenState() teamAPITokenResourceModel {
	return teamAPITokenResourceModel{
		ID:         types.StringValue(testTeamTokenID),
		Name:       types.StringValue("CI"),
		Abilities:  stringSet("read:projects"),
		ExpiresAt:  types.StringValue("2027-01-01T00:00:00Z"),
		Token:      types.StringValue("lm_team_secret"),
		AllowedIPs: stringListValue([]string{"192.0.2.0/24"}),
		CreatedVia: types.StringValue("api"),
		LastUsedAt: types.StringNull(),
		CreatedAt:  types.StringValue("2026-12-01T00:00:00.000000Z"),
	}
}

func TestTeamAPITokenCreateStoresTokenOnce(t *testing.T) {
	t.Parallel()

	client, count := tokenAPIClient(t, tokenAPICall{
		method: http.MethodPost, path: "/v1/team/api-tokens", status: http.StatusCreated,
		body: map[string]any{"name": "CI", "abilities": []any{"read:projects", "write:projects"}, "expires_at": "2027-01-01T00:00:00Z"},
		reply: `{"message":"Team API token created.","data":` + strings.TrimSuffix(teamTokenJSON(testTeamTokenID, "CI", `["read:projects","write:projects"]`, `"2027-01-01T00:00:00.000000Z"`), "}") +
			`,"token":"lm_team_secret"}}`,
	})
	underTest := &teamAPITokenResource{client: client}
	s := teamAPITokenResourceSchema()
	plan := tfsdk.Plan{Schema: s}
	if diags := plan.Set(context.Background(), &teamAPITokenResourceModel{
		ID: types.StringUnknown(), Name: types.StringValue("CI"), Abilities: stringSet("read:projects", "write:projects"),
		ExpiresAt: types.StringValue("2027-01-01T00:00:00Z"), Token: types.StringUnknown(), AllowedIPs: types.ListUnknown(types.StringType),
		CreatedVia: types.StringUnknown(), LastUsedAt: types.StringUnknown(), CreatedAt: types.StringUnknown(),
	}); diags.HasError() {
		t.Fatalf("plan diagnostics = %v", diags)
	}
	response := resource.CreateResponse{State: tfsdk.State{Schema: s}}
	underTest.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("create diagnostics = %v", response.Diagnostics)
	}
	if *count != 1 {
		t.Fatalf("request count = %d, want 1", *count)
	}
	var state teamAPITokenResourceModel
	if diags := response.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if state.ID.ValueString() != testTeamTokenID || state.Token.ValueString() != "lm_team_secret" {
		t.Fatalf("state = %#v", state)
	}
	// The API spells the same instant differently. The state keeps the
	// configured value, so Terraform sees no difference.
	if state.ExpiresAt.ValueString() != "2027-01-01T00:00:00Z" {
		t.Fatalf("expires_at = %q", state.ExpiresAt.ValueString())
	}
	if !state.CreatedVia.Equal(types.StringValue("api")) || !state.LastUsedAt.IsNull() || len(state.AllowedIPs.Elements()) != 1 {
		t.Fatalf("computed values = %#v", state)
	}
}

func TestTeamAPITokenCreateLeavesOutUnsetExpiry(t *testing.T) {
	t.Parallel()

	client, _ := tokenAPIClient(t, tokenAPICall{
		method: http.MethodPost, path: "/v1/team/api-tokens", status: http.StatusCreated,
		body: map[string]any{"name": "CI", "abilities": []any{}},
		reply: `{"message":"Team API token created.","data":` + strings.TrimSuffix(teamTokenJSON(testTeamTokenID, "CI", `[]`, `null`), "}") +
			`,"token":"lm_team_secret"}}`,
	})
	underTest := &teamAPITokenResource{client: client}
	s := teamAPITokenResourceSchema()
	plan := tfsdk.Plan{Schema: s}
	if diags := plan.Set(context.Background(), &teamAPITokenResourceModel{
		ID: types.StringUnknown(), Name: types.StringValue("CI"), Abilities: stringSet(),
		ExpiresAt: types.StringUnknown(), Token: types.StringUnknown(), AllowedIPs: types.ListUnknown(types.StringType),
		CreatedVia: types.StringUnknown(), LastUsedAt: types.StringUnknown(), CreatedAt: types.StringUnknown(),
	}); diags.HasError() {
		t.Fatalf("plan diagnostics = %v", diags)
	}
	response := resource.CreateResponse{State: tfsdk.State{Schema: s}}
	underTest.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("create diagnostics = %v", response.Diagnostics)
	}
	var state teamAPITokenResourceModel
	response.State.Get(context.Background(), &state)
	if !state.ExpiresAt.IsNull() {
		t.Fatalf("expires_at = %#v, want null", state.ExpiresAt)
	}
}

func TestTeamAPITokenReadFollowsPagesAndKeepsToken(t *testing.T) {
	t.Parallel()

	client, count := tokenAPIClient(t,
		tokenAPICall{method: http.MethodGet, path: "/v1/team/api-tokens", status: http.StatusOK,
			reply: page(teamTokenJSON("other", "Other", `["*"]`, `null`), "next-page")},
		tokenAPICall{method: http.MethodGet, path: "/v1/team/api-tokens", query: "page%5Bcursor%5D=next-page", status: http.StatusOK,
			reply: page(teamTokenJSON(testTeamTokenID, "Renamed", `["read:projects"]`, `"2027-01-01T00:00:00.000000Z"`), "")},
	)
	underTest := &teamAPITokenResource{client: client}
	s := teamAPITokenResourceSchema()
	state := tfsdk.State{Schema: s}
	previous := knownTeamTokenState()
	state.Set(context.Background(), &previous)
	response := resource.ReadResponse{State: state}
	underTest.Read(context.Background(), resource.ReadRequest{State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	if *count != 2 {
		t.Fatalf("request count = %d, want 2", *count)
	}
	var got teamAPITokenResourceModel
	response.State.Get(context.Background(), &got)
	if got.Name.ValueString() != "Renamed" || got.Token.ValueString() != "lm_team_secret" || got.ExpiresAt.ValueString() != "2027-01-01T00:00:00Z" {
		t.Fatalf("state = %#v", got)
	}
}

func TestTeamAPITokenReadRemovesMissingToken(t *testing.T) {
	t.Parallel()

	client, _ := tokenAPIClient(t, tokenAPICall{method: http.MethodGet, path: "/v1/team/api-tokens", status: http.StatusOK, reply: page("", "")})
	underTest := &teamAPITokenResource{client: client}
	s := teamAPITokenResourceSchema()
	state := tfsdk.State{Schema: s}
	previous := knownTeamTokenState()
	state.Set(context.Background(), &previous)
	response := resource.ReadResponse{State: state}
	underTest.Read(context.Background(), resource.ReadRequest{State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	if !response.State.Raw.IsNull() {
		t.Fatal("missing token was not removed from state")
	}
}

func TestTeamAPITokenUpdateSendsChangedFields(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name      string
		plan      func(*teamAPITokenResourceModel)
		wantBody  map[string]any
		noRequest bool
	}{
		{
			name:     "name",
			plan:     func(m *teamAPITokenResourceModel) { m.Name = types.StringValue("Deploy") },
			wantBody: map[string]any{"name": "Deploy"},
		},
		{
			name:     "abilities",
			plan:     func(m *teamAPITokenResourceModel) { m.Abilities = stringSet("read:projects", "write:projects") },
			wantBody: map[string]any{"abilities": []any{"read:projects", "write:projects"}},
		},
		{
			name:     "empty abilities",
			plan:     func(m *teamAPITokenResourceModel) { m.Abilities = stringSet() },
			wantBody: map[string]any{"abilities": []any{}},
		},
		{
			name:      "same expiry in another form",
			plan:      func(m *teamAPITokenResourceModel) { m.ExpiresAt = types.StringValue("2027-01-01T01:00:00+01:00") },
			noRequest: true,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			var calls []tokenAPICall
			if !testCase.noRequest {
				name, abilities := "CI", `["read:projects"]`
				if value, ok := testCase.wantBody["name"].(string); ok {
					name = value
				}
				if value, ok := testCase.wantBody["abilities"]; ok {
					raw, _ := json.Marshal(value)
					abilities = string(raw)
				}
				calls = append(calls, tokenAPICall{
					method: http.MethodPut, path: "/v1/team/api-tokens/" + testTeamTokenID, status: http.StatusOK,
					body: testCase.wantBody, reply: teamTokenJSON(testTeamTokenID, name, abilities, `"2027-01-01T00:00:00.000000Z"`),
				})
			}
			client, count := tokenAPIClient(t, calls...)
			underTest := &teamAPITokenResource{client: client}
			s := teamAPITokenResourceSchema()
			current := knownTeamTokenState()
			planned := knownTeamTokenState()
			planned.LastUsedAt = types.StringUnknown()
			testCase.plan(&planned)
			state := tfsdk.State{Schema: s}
			state.Set(context.Background(), &current)
			plan := tfsdk.Plan{Schema: s}
			plan.Set(context.Background(), &planned)
			response := resource.UpdateResponse{State: tfsdk.State{Schema: s}}
			underTest.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("update diagnostics = %v", response.Diagnostics)
			}
			if *count != len(calls) {
				t.Fatalf("request count = %d, want %d", *count, len(calls))
			}
			var got teamAPITokenResourceModel
			response.State.Get(context.Background(), &got)
			if got.Token.ValueString() != "lm_team_secret" || got.ID.ValueString() != testTeamTokenID || got.LastUsedAt.IsUnknown() {
				t.Fatalf("state = %#v", got)
			}
			if !got.ExpiresAt.Equal(planned.ExpiresAt) {
				t.Fatalf("expires_at = %#v, want %#v", got.ExpiresAt, planned.ExpiresAt)
			}
		})
	}
}

func TestTeamAPITokenExpiryReplacement(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name        string
		plan, state types.String
		want        bool
	}{
		{name: "same instant", plan: types.StringValue("2027-01-01T01:00:00+01:00"), state: types.StringValue("2027-01-01T00:00:00.000000Z")},
		{name: "other instant", plan: types.StringValue("2027-02-01T00:00:00Z"), state: types.StringValue("2027-01-01T00:00:00Z"), want: true},
		{name: "unknown", plan: types.StringUnknown(), state: types.StringValue("2027-01-01T00:00:00Z"), want: true},
		{name: "added", plan: types.StringValue("2027-01-01T00:00:00Z"), state: types.StringNull(), want: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			var response stringplanmodifier.RequiresReplaceIfFuncResponse
			expiryChanged(context.Background(), planmodifier.StringRequest{PlanValue: testCase.plan, StateValue: testCase.state}, &response)
			if response.RequiresReplace != testCase.want {
				t.Fatalf("RequiresReplace = %v, want %v", response.RequiresReplace, testCase.want)
			}
		})
	}
}

func TestDateTimeValidator(t *testing.T) {
	t.Parallel()

	for value, valid := range map[string]bool{
		"2027-01-01T00:00:00Z":        true,
		"2027-01-01T00:00:00.5+02:00": true,
		"2027-01-01":                  false,
		"tomorrow":                    false,
	} {
		var response validator.StringResponse
		dateTimeValidator{}.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("expires_at"), ConfigValue: types.StringValue(value)}, &response)
		if response.Diagnostics.HasError() == valid {
			t.Errorf("%q valid = %v, want %v", value, !response.Diagnostics.HasError(), valid)
		}
	}
}

func TestTeamAPITokenDeleteIgnoresMissingToken(t *testing.T) {
	t.Parallel()

	client, count := tokenAPIClient(t, tokenAPICall{
		method: http.MethodDelete, path: "/v1/team/api-tokens/" + testTeamTokenID, status: http.StatusNotFound,
		reply: `{"message":"Not found.","error_code":"RESOURCE_NOT_FOUND"}`,
	})
	underTest := &teamAPITokenResource{client: client}
	s := teamAPITokenResourceSchema()
	state := tfsdk.State{Schema: s}
	current := knownTeamTokenState()
	state.Set(context.Background(), &current)
	response := resource.DeleteResponse{State: state}
	underTest.Delete(context.Background(), resource.DeleteRequest{State: state}, &response)
	if response.Diagnostics.HasError() || *count != 1 {
		t.Fatalf("delete diagnostics = %v, request count = %d", response.Diagnostics, *count)
	}
}

func TestProjectAPITokenCreateStoresTokenOnce(t *testing.T) {
	t.Parallel()

	client, _ := tokenAPIClient(t, tokenAPICall{
		method: http.MethodPost, path: "/v1/projects/" + testProjectID + "/api-tokens", status: http.StatusCreated,
		body: map[string]any{"name": "Mailer", "short_token": true},
		reply: `{"message":"Project API token created.","smtp":null,"data":` + strings.TrimSuffix(projectTokenJSON(testProjectTokenID, "Mailer"), "}") +
			`,"token":"lm_project_secret"}}`,
	})
	underTest := &projectAPITokenResource{client: client}
	s := projectAPITokenResourceSchema()
	plan := tfsdk.Plan{Schema: s}
	if diags := plan.Set(context.Background(), &projectAPITokenResourceModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue(testProjectID), Name: types.StringValue("Mailer"), ShortToken: types.BoolValue(true),
		Token: types.StringUnknown(), AllowedIPs: types.ListUnknown(types.StringType), CreatedVia: types.StringUnknown(),
		LastUsedAt: types.StringUnknown(), CreatedAt: types.StringUnknown(),
	}); diags.HasError() {
		t.Fatalf("plan diagnostics = %v", diags)
	}
	response := resource.CreateResponse{State: tfsdk.State{Schema: s}}
	underTest.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("create diagnostics = %v", response.Diagnostics)
	}
	var state projectAPITokenResourceModel
	response.State.Get(context.Background(), &state)
	if state.ID.ValueString() != testProjectTokenID || state.Token.ValueString() != "lm_project_secret" || !state.ShortToken.ValueBool() {
		t.Fatalf("state = %#v", state)
	}
}

func TestProjectAPITokenRead(t *testing.T) {
	t.Parallel()

	known := projectAPITokenResourceModel{
		ID: types.StringValue(testProjectTokenID), ProjectID: types.StringValue(testProjectID), Name: types.StringValue("Mailer"),
		ShortToken: types.BoolValue(true), Token: types.StringValue("lm_project_secret"), AllowedIPs: stringListValue(nil),
		CreatedVia: types.StringValue("api"), LastUsedAt: types.StringNull(), CreatedAt: types.StringValue("2026-12-01T00:00:00.000000Z"),
	}
	listPath := "/v1/projects/" + testProjectID + "/api-tokens"
	for _, testCase := range []struct {
		name    string
		calls   []tokenAPICall
		removed bool
	}{
		{
			name: "found on a later page",
			calls: []tokenAPICall{
				{method: http.MethodGet, path: listPath, status: http.StatusOK, reply: page(projectTokenJSON("original", "Default"), "next-page")},
				{method: http.MethodGet, path: listPath, query: "page%5Bcursor%5D=next-page", status: http.StatusOK, reply: page(projectTokenJSON(testProjectTokenID, "Mailer"), "")},
			},
		},
		{
			name:    "token deleted",
			calls:   []tokenAPICall{{method: http.MethodGet, path: listPath, status: http.StatusOK, reply: page(projectTokenJSON("original", "Default"), "")}},
			removed: true,
		},
		{
			name:    "project deleted",
			calls:   []tokenAPICall{{method: http.MethodGet, path: listPath, status: http.StatusNotFound, reply: `{"message":"Not found.","error_code":"RESOURCE_NOT_FOUND"}`}},
			removed: true,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, count := tokenAPIClient(t, testCase.calls...)
			underTest := &projectAPITokenResource{client: client}
			s := projectAPITokenResourceSchema()
			state := tfsdk.State{Schema: s}
			state.Set(context.Background(), &known)
			response := resource.ReadResponse{State: state}
			underTest.Read(context.Background(), resource.ReadRequest{State: state}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("read diagnostics = %v", response.Diagnostics)
			}
			if *count != len(testCase.calls) {
				t.Fatalf("request count = %d, want %d", *count, len(testCase.calls))
			}
			if response.State.Raw.IsNull() != testCase.removed {
				t.Fatalf("removed = %v, want %v", response.State.Raw.IsNull(), testCase.removed)
			}
			if !testCase.removed {
				var got projectAPITokenResourceModel
				response.State.Get(context.Background(), &got)
				if got.Token.ValueString() != "lm_project_secret" || got.Name.ValueString() != "Mailer" {
					t.Fatalf("state = %#v", got)
				}
			}
		})
	}
}

func TestProjectAPITokenImportID(t *testing.T) {
	t.Parallel()

	s := projectAPITokenResourceSchema()
	for id, valid := range map[string]bool{
		testProjectID + "/" + testProjectTokenID: true,
		testProjectTokenID:                       false,
		"/" + testProjectTokenID:                 false,
		testProjectID + "/":                      false,
		testProjectID + "/a/b":                   false,
	} {
		response := resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)}}
		(&projectAPITokenResource{}).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &response)
		if response.Diagnostics.HasError() == valid {
			t.Errorf("%q valid = %v, want %v", id, !response.Diagnostics.HasError(), valid)
			continue
		}
		if !valid {
			continue
		}
		var projectID, tokenID types.String
		response.State.GetAttribute(context.Background(), path.Root("project_id"), &projectID)
		response.State.GetAttribute(context.Background(), path.Root("id"), &tokenID)
		if projectID.ValueString() != testProjectID || tokenID.ValueString() != testProjectTokenID {
			t.Errorf("import state = %q, %q", projectID.ValueString(), tokenID.ValueString())
		}
	}
}

func TestProjectAPITokenArgumentsRequireReplacement(t *testing.T) {
	t.Parallel()

	s := projectAPITokenResourceSchema()
	for name, attribute := range s.Attributes {
		if !attribute.IsRequired() && !attribute.IsOptional() {
			continue
		}
		replaces := false
		switch typed := attribute.(type) {
		case interface {
			StringPlanModifiers() []planmodifier.String
		}:
			replaces = len(typed.StringPlanModifiers()) > 0
		case interface{ BoolPlanModifiers() []planmodifier.Bool }:
			replaces = len(typed.BoolPlanModifiers()) > 0
		}
		if !replaces {
			t.Errorf("argument %q must require replacement", name)
		}
	}
	if !s.Attributes["token"].IsSensitive() {
		t.Error("token must be sensitive")
	}
	if !teamAPITokenResourceSchema().Attributes["token"].IsSensitive() {
		t.Error("team token must be sensitive")
	}
}

func TestAPITokenDataSourcesUseDocumentedQueriesAndPagination(t *testing.T) {
	t.Parallel()

	t.Run("team", func(t *testing.T) {
		t.Parallel()
		client, count := tokenAPIClient(t,
			tokenAPICall{method: http.MethodGet, path: "/v1/team/api-tokens", query: "page%5Bsize%5D=10&sort=name", status: http.StatusOK,
				reply: page(teamTokenJSON("one", "One", `["*"]`, `null`), "next-page")},
			tokenAPICall{method: http.MethodGet, path: "/v1/team/api-tokens", query: "page%5Bcursor%5D=next-page&page%5Bsize%5D=10&sort=name", status: http.StatusOK,
				reply: page(teamTokenJSON("two", "Two", `["read:projects"]`, `"2027-01-01T00:00:00.000000Z"`), "")},
		)
		underTest := &teamAPITokensDataSource{client: client}
		var schemaResponse datasource.SchemaResponse
		underTest.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResponse)
		if _, ok := schemaResponse.Schema.Attributes["tokens"]; !ok {
			t.Fatal("tokens attribute is absent")
		}
		config := teamAPITokensDataSourceModel{
			Sort: types.ListValueMust(types.StringType, []attr.Value{types.StringValue("name")}), PageSize: types.Int64Value(10),
		}
		response := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
		underTest.Read(context.Background(), datasource.ReadRequest{Config: dataSourceConfig(t, schemaResponse.Schema, &config)}, &response)
		if response.Diagnostics.HasError() {
			t.Fatalf("read diagnostics = %v", response.Diagnostics)
		}
		var state teamAPITokensDataSourceModel
		response.State.Get(context.Background(), &state)
		if *count != 2 || len(state.Tokens) != 2 || state.Tokens[1].ExpiresAt.ValueString() != "2027-01-01T00:00:00.000000Z" || !state.Tokens[0].ExpiresAt.IsNull() {
			t.Fatalf("tokens = %#v", state.Tokens)
		}
	})

	t.Run("project", func(t *testing.T) {
		t.Parallel()
		listPath := "/v1/projects/" + testProjectID + "/api-tokens"
		client, count := tokenAPIClient(t,
			tokenAPICall{method: http.MethodGet, path: listPath, status: http.StatusOK, reply: page(projectTokenJSON("one", "One"), "next-page")},
			tokenAPICall{method: http.MethodGet, path: listPath, query: "page%5Bcursor%5D=next-page", status: http.StatusOK, reply: page(projectTokenJSON("two", "Two"), "")},
		)
		underTest := &projectAPITokensDataSource{client: client}
		var schemaResponse datasource.SchemaResponse
		underTest.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResponse)
		config := projectAPITokensDataSourceModel{
			ProjectID: types.StringValue(testProjectID), Sort: types.ListNull(types.StringType), PageSize: types.Int64Null(),
		}
		response := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
		underTest.Read(context.Background(), datasource.ReadRequest{Config: dataSourceConfig(t, schemaResponse.Schema, &config)}, &response)
		if response.Diagnostics.HasError() {
			t.Fatalf("read diagnostics = %v", response.Diagnostics)
		}
		var state projectAPITokensDataSourceModel
		response.State.Get(context.Background(), &state)
		if *count != 2 || len(state.Tokens) != 2 || state.Tokens[0].ID.ValueString() != "one" || !state.Tokens[1].ShortToken.ValueBool() {
			t.Fatalf("tokens = %#v", state.Tokens)
		}
	})
}

func TestAPITokenDataSourcesDoNotExposeTokenValues(t *testing.T) {
	t.Parallel()

	for _, source := range []datasource.DataSource{&teamAPITokensDataSource{}, &projectAPITokensDataSource{}} {
		var response datasource.SchemaResponse
		source.Schema(context.Background(), datasource.SchemaRequest{}, &response)
		nested := response.Schema.Attributes["tokens"].GetType().(interface{ ElementType() attr.Type })
		object := nested.ElementType().(interface{ AttributeTypes() map[string]attr.Type })
		if _, ok := object.AttributeTypes()["token"]; ok {
			t.Error("data source must not expose a token value")
		}
	}
}
