package provider

import (
	"context"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func teamRoleResponse(description string, permissions ...string) string {
	descriptionJSON := "null"
	if description != "" {
		descriptionJSON = `"` + description + `"`
	}
	return `{"id":"` + testTeamRoleID + `","name":"Deployers","description":` + descriptionJSON + `,"system_key":null,"permissions":["` + strings.Join(permissions, `","`) + `"],"assignable":true}`
}

func permissionSet(values ...string) types.Set {
	elements := make([]attr.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, types.StringValue(value))
	}
	return types.SetValueMust(types.StringType, elements)
}

func knownTeamRoleState(description types.String, replacement types.String) teamRoleResourceModel {
	return teamRoleResourceModel{
		ID:                types.StringValue(testTeamRoleID),
		Name:              types.StringValue("Deployers"),
		Description:       description,
		Permissions:       permissionSet("projects:read", "routes:read"),
		ReplacementRoleID: replacement,
		Assignable:        types.BoolValue(true),
	}
}

func requestPermissions(t *testing.T, call teamAPICall) []string {
	t.Helper()

	raw, ok := call.body["permissions"].([]any)
	if !ok {
		t.Fatalf("body = %#v, want a permissions list", call.body)
	}
	values := make([]string, 0, len(raw))
	for _, value := range raw {
		values = append(values, value.(string))
	}
	slices.Sort(values)
	return values
}

func TestTeamRoleCreateSendsDocumentedBody(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name            string
		description     types.String
		wantDescription any
		wantKeys        int
	}{
		{name: "without description", description: types.StringNull(), wantKeys: 2},
		{name: "with description", description: types.StringValue("Ship changes"), wantDescription: "Ship changes", wantKeys: 3},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			description := ""
			if !testCase.description.IsNull() {
				description = testCase.description.ValueString()
			}
			client, calls := teamAccessTestClient(t, teamCreated(teamRoleResponse(description, "projects:read", "routes:read")))
			underTest := &teamRoleResource{client: client}
			schemaResponse := resourceSchemaOf(t, underTest)
			plan := tfsdk.Plan{Schema: schemaResponse.Schema}
			if diags := plan.Set(context.Background(), &teamRoleResourceModel{
				ID:                types.StringUnknown(),
				Name:              types.StringValue("Deployers"),
				Description:       testCase.description,
				Permissions:       permissionSet("routes:read", "projects:read"),
				ReplacementRoleID: types.StringNull(),
				Assignable:        types.BoolUnknown(),
			}); diags.HasError() {
				t.Fatalf("plan diagnostics = %v", diags)
			}

			response := resource.CreateResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
			underTest.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("create diagnostics = %v", response.Diagnostics)
			}
			expectCalls(t, *calls, "POST /v1/team/roles")
			call := (*calls)[0]
			if len(call.body) != testCase.wantKeys || call.body["name"] != "Deployers" || call.body["description"] != testCase.wantDescription {
				t.Fatalf("body = %#v", call.body)
			}
			if got := requestPermissions(t, call); !reflect.DeepEqual(got, []string{"projects:read", "routes:read"}) {
				t.Fatalf("permissions = %v", got)
			}

			var state teamRoleResourceModel
			if diags := response.State.Get(context.Background(), &state); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}
			if state.ID.ValueString() != testTeamRoleID || !state.Assignable.ValueBool() || !state.Description.Equal(testCase.description) {
				t.Fatalf("state = %#v", state)
			}
		})
	}
}

func TestTeamRoleUpdateReplacesTheRole(t *testing.T) {
	t.Parallel()

	client, calls := teamAccessTestClient(t, teamOK(teamRoleResponse("", "projects:read", "routes:read", "routes:manage")))
	underTest := &teamRoleResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	state := tfsdk.State{Schema: schemaResponse.Schema}
	if diags := state.Set(context.Background(), knownTeamRoleState(types.StringValue("Old"), types.StringNull())); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	planned := knownTeamRoleState(types.StringNull(), types.StringNull())
	planned.Permissions = permissionSet("projects:read", "routes:read", "routes:manage")
	plan := tfsdk.Plan{Schema: schemaResponse.Schema}
	if diags := plan.Set(context.Background(), planned); diags.HasError() {
		t.Fatalf("plan diagnostics = %v", diags)
	}

	response := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
	underTest.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("update diagnostics = %v", response.Diagnostics)
	}
	expectCalls(t, *calls, "PUT /v1/team/roles/"+testTeamRoleID)
	call := (*calls)[0]
	// A removed description is sent as null, because the update replaces the role.
	if description, ok := call.body["description"]; !ok || description != nil {
		t.Fatalf("body = %#v, want an explicit null description", call.body)
	}
	if got := requestPermissions(t, call); !reflect.DeepEqual(got, []string{"projects:read", "routes:manage", "routes:read"}) {
		t.Fatalf("permissions = %v", got)
	}
}

func TestTeamRoleReplacementChangeSendsNoRequest(t *testing.T) {
	t.Parallel()

	client, calls := teamAccessTestClient(t)
	underTest := &teamRoleResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	state := tfsdk.State{Schema: schemaResponse.Schema}
	if diags := state.Set(context.Background(), knownTeamRoleState(types.StringNull(), types.StringNull())); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	plan := tfsdk.Plan{Schema: schemaResponse.Schema}
	if diags := plan.Set(context.Background(), knownTeamRoleState(types.StringNull(), types.StringValue(testTeamReplacementID))); diags.HasError() {
		t.Fatalf("plan diagnostics = %v", diags)
	}

	response := resource.UpdateResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
	underTest.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("update diagnostics = %v", response.Diagnostics)
	}
	expectCalls(t, *calls)
	var updated teamRoleResourceModel
	if diags := response.State.Get(context.Background(), &updated); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if updated.ReplacementRoleID.ValueString() != testTeamReplacementID {
		t.Fatalf("replacement_role_id = %s", updated.ReplacementRoleID)
	}
}

func TestTeamRoleDeleteSendsReplacementOnlyWhenSet(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name        string
		replacement types.String
		want        string
	}{
		{name: "without replacement", replacement: types.StringNull(), want: "DELETE /v1/team/roles/" + testTeamRoleID},
		{name: "with replacement", replacement: types.StringValue(testTeamReplacementID), want: "DELETE /v1/team/roles/" + testTeamRoleID + "?" + url.Values{"replacement_role_id": {testTeamReplacementID}}.Encode()},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, calls := teamAccessTestClient(t, teamOK(`{"message":"Role deleted."}`))
			underTest := &teamRoleResource{client: client}
			schemaResponse := resourceSchemaOf(t, underTest)
			state := tfsdk.State{Schema: schemaResponse.Schema}
			if diags := state.Set(context.Background(), knownTeamRoleState(types.StringNull(), testCase.replacement)); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}
			response := resource.DeleteResponse{State: state}
			underTest.Delete(context.Background(), resource.DeleteRequest{State: state}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("delete diagnostics = %v", response.Diagnostics)
			}
			expectCalls(t, *calls, testCase.want)
		})
	}
}

func TestTeamRoleReadRejectsBuiltInRoles(t *testing.T) {
	t.Parallel()

	client, _ := teamAccessTestClient(t, teamOK(`{"id":"`+testTeamRoleID+`","name":"Admin","description":null,"system_key":"admin","permissions":["projects:read"],"assignable":true}`))
	underTest := &teamRoleResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	state := tfsdk.State{Schema: schemaResponse.Schema}
	if diags := state.Set(context.Background(), knownTeamRoleState(types.StringNull(), types.StringNull())); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	response := resource.ReadResponse{State: state}
	underTest.Read(context.Background(), resource.ReadRequest{State: state}, &response)
	if !response.Diagnostics.HasError() || !strings.Contains(response.Diagnostics.Errors()[0].Detail(), "custom roles only") {
		t.Fatalf("diagnostics = %v, want a built-in role error", response.Diagnostics)
	}
}

func TestTeamRoleReadRemovesDeletedRole(t *testing.T) {
	t.Parallel()

	client, _ := teamAccessTestClient(t, teamNotFound())
	underTest := &teamRoleResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	state := tfsdk.State{Schema: schemaResponse.Schema}
	if diags := state.Set(context.Background(), knownTeamRoleState(types.StringNull(), types.StringNull())); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	response := resource.ReadResponse{State: state}
	underTest.Read(context.Background(), resource.ReadRequest{State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	if !response.State.Raw.IsNull() {
		t.Fatal("a deleted role must leave the state")
	}
}

func TestTeamRolesDataSourceListsBuiltInAndCustomRoles(t *testing.T) {
	t.Parallel()

	client, calls := teamAccessTestClient(t, teamOK(`{"data":[`+
		`{"id":"owner-id","name":"Owner","description":null,"system_key":"owner","permissions":["team:manage"],"assignable":false},`+
		teamRoleResponse("Ship changes", "projects:read")+`]}`))
	underTest := &teamRolesDataSource{client: client}
	var schemaResponse datasource.SchemaResponse
	underTest.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResponse)
	response := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
	underTest.Read(context.Background(), datasource.ReadRequest{Config: dataSourceConfig(t, schemaResponse.Schema, &teamRolesDataSourceModel{})}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	expectCalls(t, *calls, "GET /v1/team/roles")
	var state teamRolesDataSourceModel
	if diags := response.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if len(state.Roles) != 2 || state.Roles[0].SystemKey.ValueString() != "owner" || state.Roles[0].Assignable.ValueBool() ||
		!state.Roles[1].SystemKey.IsNull() || state.Roles[1].Description.ValueString() != "Ship changes" {
		t.Fatalf("roles = %#v", state.Roles)
	}
}
