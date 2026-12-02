package provider

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func teamMemberResponse(roleID, roleName, scope, projects string) string {
	return `{"id":"` + testTeamUserID + `","name":"Jane","email":"jane@example.com","role":{"id":"` + roleID + `","name":"` + roleName + `"},` +
		`"project_access":{"scope":"` + scope + `","projects":` + projects + `},"joined_at":"2026-09-29T00:00:00Z"}`
}

func knownTeamMemberState(removeOnDestroy bool) teamMemberResourceModel {
	return teamMemberResourceModel{
		ID:              types.StringValue(testTeamUserID),
		UserID:          types.StringValue(testTeamUserID),
		RoleID:          types.StringValue(testTeamMemberRoleID),
		ProjectScope:    types.StringValue("all"),
		ProjectIDs:      types.SetNull(types.StringType),
		RemoveOnDestroy: types.BoolValue(removeOnDestroy),
		Name:            types.StringValue("Jane"),
		Email:           types.StringValue("jane@example.com"),
		RoleName:        types.StringValue("Member"),
		JoinedAt:        types.StringValue("2026-09-29T00:00:00Z"),
	}
}

func teamMemberState(t *testing.T, schemaResponse resource.SchemaResponse, value teamMemberResourceModel) tfsdk.State {
	t.Helper()

	state := tfsdk.State{Schema: schemaResponse.Schema}
	if diags := state.Set(context.Background(), value); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	return state
}

func TestTeamMemberCreateAdoptsTheMember(t *testing.T) {
	t.Parallel()

	client, calls := teamAccessTestClient(t, teamOK(teamMemberResponse(testTeamRoleID, "Deployers", "selected", `[{"id":"`+testProjectA+`","name":"A"}]`)))
	underTest := &teamMemberResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	plan := tfsdk.Plan{Schema: schemaResponse.Schema}
	if diags := plan.Set(context.Background(), &teamMemberResourceModel{
		ID:              types.StringUnknown(),
		UserID:          types.StringValue(testTeamUserID),
		RoleID:          types.StringValue(testTeamRoleID),
		ProjectScope:    types.StringValue("selected"),
		ProjectIDs:      projectIDSet(testProjectA),
		RemoveOnDestroy: types.BoolValue(false),
		Name:            types.StringUnknown(),
		Email:           types.StringUnknown(),
		RoleName:        types.StringUnknown(),
		JoinedAt:        types.StringUnknown(),
	}); diags.HasError() {
		t.Fatalf("plan diagnostics = %v", diags)
	}

	response := resource.CreateResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
	underTest.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("create diagnostics = %v", response.Diagnostics)
	}
	// The API has no request that adds a member. Create replaces the assignment.
	expectCalls(t, *calls, "PUT /v1/team/members/"+testTeamUserID+"/assignment")
	want := map[string]any{"role_id": testTeamRoleID, "project_access": map[string]any{"scope": "selected", "project_ids": []any{testProjectA}}}
	if !reflect.DeepEqual((*calls)[0].body, want) {
		t.Fatalf("body = %#v, want %#v", (*calls)[0].body, want)
	}
	var state teamMemberResourceModel
	if diags := response.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if state.ID.ValueString() != testTeamUserID || state.Email.ValueString() != "jane@example.com" || state.RoleName.ValueString() != "Deployers" {
		t.Fatalf("state = %#v", state)
	}
}

func TestTeamMemberCreateShowsOwnerConflict(t *testing.T) {
	t.Parallel()

	client, _ := teamAccessTestClient(t, teamAPIResponse{status: 409, body: `{"error":{"code":"owner_protected","message":"The Owner cannot be changed."}}`})
	underTest := &teamMemberResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	plan := tfsdk.Plan{Schema: schemaResponse.Schema}
	planned := knownTeamMemberState(false)
	planned.Name, planned.Email, planned.RoleName, planned.JoinedAt = types.StringUnknown(), types.StringUnknown(), types.StringUnknown(), types.StringUnknown()
	if diags := plan.Set(context.Background(), planned); diags.HasError() {
		t.Fatalf("plan diagnostics = %v", diags)
	}
	response := resource.CreateResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
	underTest.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
	if !response.Diagnostics.HasError() || !strings.Contains(response.Diagnostics.Errors()[0].Detail(), "owner_protected") {
		t.Fatalf("diagnostics = %v, want the owner_protected conflict", response.Diagnostics)
	}
}

func TestTeamMemberRemoveOnDestroyChangeSendsNoRequest(t *testing.T) {
	t.Parallel()

	client, calls := teamAccessTestClient(t)
	underTest := &teamMemberResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	state := teamMemberState(t, schemaResponse, knownTeamMemberState(false))
	plan := tfsdk.Plan{Schema: schemaResponse.Schema}
	if diags := plan.Set(context.Background(), knownTeamMemberState(true)); diags.HasError() {
		t.Fatalf("plan diagnostics = %v", diags)
	}
	response := resource.UpdateResponse{State: state}
	underTest.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("update diagnostics = %v", response.Diagnostics)
	}
	expectCalls(t, *calls)
	var updated teamMemberResourceModel
	if diags := response.State.Get(context.Background(), &updated); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if !updated.RemoveOnDestroy.ValueBool() {
		t.Fatal("remove_on_destroy was not stored")
	}
}

func TestTeamMemberUpdateReplacesTheAssignment(t *testing.T) {
	t.Parallel()

	client, calls := teamAccessTestClient(t, teamOK(teamMemberResponse(testTeamRoleID, "Deployers", "all", `[]`)))
	underTest := &teamMemberResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	state := teamMemberState(t, schemaResponse, knownTeamMemberState(false))
	planned := knownTeamMemberState(false)
	planned.RoleID = types.StringValue(testTeamRoleID)
	plan := tfsdk.Plan{Schema: schemaResponse.Schema}
	if diags := plan.Set(context.Background(), planned); diags.HasError() {
		t.Fatalf("plan diagnostics = %v", diags)
	}
	response := resource.UpdateResponse{State: state}
	underTest.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("update diagnostics = %v", response.Diagnostics)
	}
	expectCalls(t, *calls, "PUT /v1/team/members/"+testTeamUserID+"/assignment")
	want := map[string]any{"role_id": testTeamRoleID, "project_access": map[string]any{"scope": "all"}}
	if !reflect.DeepEqual((*calls)[0].body, want) {
		t.Fatalf("body = %#v, want %#v", (*calls)[0].body, want)
	}
}

func TestTeamMemberDeleteRemovesOnlyOnRequest(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name            string
		removeOnDestroy bool
		want            []string
	}{
		{name: "default keeps the member", removeOnDestroy: false},
		{name: "remove_on_destroy removes the member", removeOnDestroy: true, want: []string{"DELETE /v1/team/members/" + testTeamUserID}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, calls := teamAccessTestClient(t, teamOK(`{"message":"Member removed."}`))
			underTest := &teamMemberResource{client: client}
			schemaResponse := resourceSchemaOf(t, underTest)
			state := teamMemberState(t, schemaResponse, knownTeamMemberState(testCase.removeOnDestroy))
			response := resource.DeleteResponse{State: state}
			underTest.Delete(context.Background(), resource.DeleteRequest{State: state}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("delete diagnostics = %v", response.Diagnostics)
			}
			expectCalls(t, *calls, testCase.want...)
		})
	}
}

func TestTeamMemberReadRemovesAFormerMember(t *testing.T) {
	t.Parallel()

	client, _ := teamAccessTestClient(t, teamNotFound())
	underTest := &teamMemberResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	state := teamMemberState(t, schemaResponse, knownTeamMemberState(false))
	response := resource.ReadResponse{State: state}
	underTest.Read(context.Background(), resource.ReadRequest{State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	if !response.State.Raw.IsNull() {
		t.Fatal("a former member must leave the state")
	}
}

func TestTeamMembersDataSourceFiltersByProject(t *testing.T) {
	t.Parallel()

	client, calls := teamAccessTestClient(t,
		teamOK(`{"data":[`+teamMemberResponse(testTeamMemberRoleID, "Member", "selected", `[{"id":"`+testProjectA+`","name":"A"}]`)+`],"path":null,"per_page":30,"next_cursor":null,"next_page_url":null,"prev_cursor":null,"prev_page_url":null}`),
	)
	underTest := &teamMembersDataSource{client: client}
	var schemaResponse datasource.SchemaResponse
	underTest.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResponse)
	config := teamMembersDataSourceModel{ProjectID: types.StringValue(testProjectA), PageSize: types.Int64Null()}
	response := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
	underTest.Read(context.Background(), datasource.ReadRequest{Config: dataSourceConfig(t, schemaResponse.Schema, &config)}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	expectCalls(t, *calls, "GET /v1/team/members?filter%5Bproject_id%5D="+testProjectA)
	var state teamMembersDataSourceModel
	if diags := response.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if len(state.Members) != 1 || state.Members[0].Email.ValueString() != "jane@example.com" || state.Members[0].JoinedAt.ValueString() != "2026-09-29T00:00:00Z" || len(state.Members[0].Projects) != 1 {
		t.Fatalf("members = %#v", state.Members)
	}
}
