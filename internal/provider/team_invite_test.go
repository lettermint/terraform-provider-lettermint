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

func teamInviteResponse(email, scope, projects string) string {
	return `{"id":"` + testTeamInviteID + `","email":"` + email + `","role":{"id":"` + testTeamMemberRoleID + `","name":"Member"},` +
		`"project_access":{"scope":"` + scope + `","projects":` + projects + `},"created_at":"2026-09-29T00:00:00Z"}`
}

func knownTeamInviteState(pending types.Bool) teamInviteResourceModel {
	return teamInviteResourceModel{
		ID:           types.StringValue(testTeamInviteID),
		Email:        types.StringValue("Jane@Example.com"),
		RoleID:       types.StringValue(testTeamMemberRoleID),
		ProjectScope: types.StringValue("all"),
		ProjectIDs:   types.SetNull(types.StringType),
		RoleName:     types.StringValue("Member"),
		Pending:      pending,
		CreatedAt:    types.StringValue("2026-09-29T00:00:00Z"),
	}
}

func teamInviteState(t *testing.T, schemaResponse resource.SchemaResponse, value teamInviteResourceModel) tfsdk.State {
	t.Helper()

	state := tfsdk.State{Schema: schemaResponse.Schema}
	if diags := state.Set(context.Background(), value); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	return state
}

func TestTeamInviteCreateSendsProjectAccess(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name       string
		scope      string
		projectIDs types.Set
		response   string
		wantAccess map[string]any
		wantNull   bool
	}{
		{
			name:       "all projects",
			scope:      "all",
			projectIDs: types.SetNull(types.StringType),
			response:   teamInviteResponse("jane@example.com", "all", `[]`),
			wantAccess: map[string]any{"scope": "all"},
			wantNull:   true,
		},
		{
			name:       "selected projects",
			scope:      "selected",
			projectIDs: projectIDSet(testProjectA),
			response:   teamInviteResponse("jane@example.com", "selected", `[{"id":"`+testProjectA+`","name":"A"}]`),
			wantAccess: map[string]any{"scope": "selected", "project_ids": []any{testProjectA}},
		},
		{
			name:       "no selected projects",
			scope:      "selected",
			projectIDs: projectIDSet(),
			response:   teamInviteResponse("jane@example.com", "selected", `[]`),
			wantAccess: map[string]any{"scope": "selected", "project_ids": []any{}},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, calls := teamAccessTestClient(t, teamCreated(testCase.response))
			underTest := &teamInviteResource{client: client}
			schemaResponse := resourceSchemaOf(t, underTest)
			plan := tfsdk.Plan{Schema: schemaResponse.Schema}
			if diags := plan.Set(context.Background(), &teamInviteResourceModel{
				ID:           types.StringUnknown(),
				Email:        types.StringValue("jane@example.com"),
				RoleID:       types.StringValue(testTeamMemberRoleID),
				ProjectScope: types.StringValue(testCase.scope),
				ProjectIDs:   testCase.projectIDs,
				RoleName:     types.StringUnknown(),
				Pending:      types.BoolUnknown(),
				CreatedAt:    types.StringUnknown(),
			}); diags.HasError() {
				t.Fatalf("plan diagnostics = %v", diags)
			}

			response := resource.CreateResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
			underTest.Create(context.Background(), resource.CreateRequest{Plan: plan}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("create diagnostics = %v", response.Diagnostics)
			}
			expectCalls(t, *calls, "POST /v1/team/invites")
			want := map[string]any{"email": "jane@example.com", "role_id": testTeamMemberRoleID, "project_access": testCase.wantAccess}
			if !reflect.DeepEqual((*calls)[0].body, want) {
				t.Fatalf("body = %#v, want %#v", (*calls)[0].body, want)
			}

			var state teamInviteResourceModel
			if diags := response.State.Get(context.Background(), &state); diags.HasError() {
				t.Fatalf("state diagnostics = %v", diags)
			}
			if !state.Pending.ValueBool() || state.RoleName.ValueString() != "Member" || state.ProjectIDs.IsNull() != testCase.wantNull {
				t.Fatalf("state = %#v", state)
			}
		})
	}
}

func TestTeamInviteReadKeepsConfiguredEmailCase(t *testing.T) {
	t.Parallel()

	client, _ := teamAccessTestClient(t, teamOK(teamInviteResponse("jane@example.com", "all", `[]`)))
	underTest := &teamInviteResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	state := teamInviteState(t, schemaResponse, knownTeamInviteState(types.BoolValue(true)))
	response := resource.ReadResponse{State: state}
	underTest.Read(context.Background(), resource.ReadRequest{State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	var updated teamInviteResourceModel
	if diags := response.State.Get(context.Background(), &updated); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if updated.Email.ValueString() != "Jane@Example.com" || !updated.ProjectIDs.IsNull() {
		t.Fatalf("state = %#v", updated)
	}
}

func TestTeamInviteReadKeepsAnInviteThatIsNoLongerPending(t *testing.T) {
	t.Parallel()

	client, calls := teamAccessTestClient(t, teamNotFound())
	underTest := &teamInviteResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	state := teamInviteState(t, schemaResponse, knownTeamInviteState(types.BoolValue(true)))
	response := resource.ReadResponse{State: state}
	underTest.Read(context.Background(), resource.ReadRequest{State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	if response.Diagnostics.WarningsCount() != 1 || !strings.Contains(response.Diagnostics.Warnings()[0].Detail(), "does not send a new invitation") {
		t.Fatalf("diagnostics = %v, want one warning", response.Diagnostics)
	}
	expectCalls(t, *calls, "GET /v1/team/invites/"+testTeamInviteID)
	var updated teamInviteResourceModel
	if diags := response.State.Get(context.Background(), &updated); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if updated.Pending.ValueBool() || updated.Email.ValueString() != "Jane@Example.com" {
		t.Fatalf("state = %#v, want the invite kept with pending = false", updated)
	}

	// A later read sends no request and no warning.
	next := resource.ReadResponse{State: response.State}
	underTest.Read(context.Background(), resource.ReadRequest{State: response.State}, &next)
	if next.Diagnostics.HasError() || next.Diagnostics.WarningsCount() != 0 {
		t.Fatalf("diagnostics = %v", next.Diagnostics)
	}
	expectCalls(t, *calls, "GET /v1/team/invites/"+testTeamInviteID)
}

func TestTeamInviteImportOfMissingInviteFails(t *testing.T) {
	t.Parallel()

	client, _ := teamAccessTestClient(t, teamNotFound())
	underTest := &teamInviteResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	state := teamInviteState(t, schemaResponse, teamInviteResourceModel{
		ID: types.StringValue(testTeamInviteID), Email: types.StringNull(), RoleID: types.StringNull(), ProjectScope: types.StringNull(),
		ProjectIDs: types.SetNull(types.StringType), RoleName: types.StringNull(), Pending: types.BoolNull(), CreatedAt: types.StringNull(),
	})
	response := resource.ReadResponse{State: state}
	underTest.Read(context.Background(), resource.ReadRequest{State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	if !response.State.Raw.IsNull() {
		t.Fatal("an import of a missing invite must leave the state")
	}
}

func TestTeamInviteModifyPlanRejectsChangesAfterAcceptance(t *testing.T) {
	t.Parallel()

	underTest := &teamInviteResource{}
	schemaResponse := resourceSchemaOf(t, underTest)
	for _, testCase := range []struct {
		name      string
		pending   bool
		roleID    string
		wantError bool
	}{
		{name: "pending invite with a change", pending: true, roleID: testTeamRoleID},
		{name: "accepted invite without a change", pending: false, roleID: testTeamMemberRoleID},
		{name: "accepted invite with a change", pending: false, roleID: testTeamRoleID, wantError: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			state := teamInviteState(t, schemaResponse, knownTeamInviteState(types.BoolValue(testCase.pending)))
			planned := knownTeamInviteState(types.BoolValue(testCase.pending))
			planned.RoleID = types.StringValue(testCase.roleID)
			plan := tfsdk.Plan{Schema: schemaResponse.Schema}
			if diags := plan.Set(context.Background(), planned); diags.HasError() {
				t.Fatalf("plan diagnostics = %v", diags)
			}
			response := resource.ModifyPlanResponse{Plan: plan}
			underTest.ModifyPlan(context.Background(), resource.ModifyPlanRequest{State: state, Plan: plan}, &response)
			if response.Diagnostics.HasError() != testCase.wantError {
				t.Fatalf("diagnostics = %v, want error %t", response.Diagnostics, testCase.wantError)
			}
		})
	}
}

func TestTeamInviteUpdateReplacesTheInvite(t *testing.T) {
	t.Parallel()

	client, calls := teamAccessTestClient(t, teamOK(teamInviteResponse("jane@example.com", "selected", `[{"id":"`+testProjectA+`","name":"A"}]`)))
	underTest := &teamInviteResource{client: client}
	schemaResponse := resourceSchemaOf(t, underTest)
	state := teamInviteState(t, schemaResponse, knownTeamInviteState(types.BoolValue(true)))
	planned := knownTeamInviteState(types.BoolValue(true))
	planned.ProjectScope = types.StringValue("selected")
	planned.ProjectIDs = projectIDSet(testProjectA)
	plan := tfsdk.Plan{Schema: schemaResponse.Schema}
	if diags := plan.Set(context.Background(), planned); diags.HasError() {
		t.Fatalf("plan diagnostics = %v", diags)
	}

	response := resource.UpdateResponse{State: state}
	underTest.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: state}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("update diagnostics = %v", response.Diagnostics)
	}
	expectCalls(t, *calls, "PUT /v1/team/invites/"+testTeamInviteID)
	want := map[string]any{"email": "Jane@Example.com", "role_id": testTeamMemberRoleID, "project_access": map[string]any{"scope": "selected", "project_ids": []any{testProjectA}}}
	if !reflect.DeepEqual((*calls)[0].body, want) {
		t.Fatalf("body = %#v, want %#v", (*calls)[0].body, want)
	}
}

func TestTeamInviteDeleteRevokesOnlyPendingInvites(t *testing.T) {
	t.Parallel()

	for _, testCase := range []struct {
		name    string
		pending bool
		want    []string
	}{
		{name: "pending", pending: true, want: []string{"DELETE /v1/team/invites/" + testTeamInviteID}},
		{name: "no longer pending", pending: false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			client, calls := teamAccessTestClient(t, teamOK(`{"message":"Team invite revoked successfully."}`))
			underTest := &teamInviteResource{client: client}
			schemaResponse := resourceSchemaOf(t, underTest)
			state := teamInviteState(t, schemaResponse, knownTeamInviteState(types.BoolValue(testCase.pending)))
			response := resource.DeleteResponse{State: state}
			underTest.Delete(context.Background(), resource.DeleteRequest{State: state}, &response)
			if response.Diagnostics.HasError() {
				t.Fatalf("delete diagnostics = %v", response.Diagnostics)
			}
			expectCalls(t, *calls, testCase.want...)
		})
	}
}

func TestTeamInvitesDataSourceFollowsCursor(t *testing.T) {
	t.Parallel()

	client, calls := teamAccessTestClient(t,
		teamOK(`{"data":[`+teamInviteResponse("jane@example.com", "selected", `[{"id":"`+testProjectA+`","name":"A"}]`)+`],"path":null,"per_page":5,"next_cursor":"next-page","next_page_url":null,"prev_cursor":null,"prev_page_url":null}`),
		teamOK(`{"data":[],"path":null,"per_page":5,"next_cursor":null,"next_page_url":null,"prev_cursor":"previous-page","prev_page_url":null}`),
	)
	underTest := &teamInvitesDataSource{client: client}
	var schemaResponse datasource.SchemaResponse
	underTest.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResponse)
	config := teamInvitesDataSourceModel{PageSize: types.Int64Value(5)}
	response := datasource.ReadResponse{State: tfsdk.State{Schema: schemaResponse.Schema}}
	underTest.Read(context.Background(), datasource.ReadRequest{Config: dataSourceConfig(t, schemaResponse.Schema, &config)}, &response)
	if response.Diagnostics.HasError() {
		t.Fatalf("read diagnostics = %v", response.Diagnostics)
	}
	expectCalls(t, *calls, "GET /v1/team/invites?page%5Bsize%5D=5", "GET /v1/team/invites?page%5Bsize%5D=5&page%5Bcursor%5D=next-page")
	var state teamInvitesDataSourceModel
	if diags := response.State.Get(context.Background(), &state); diags.HasError() {
		t.Fatalf("state diagnostics = %v", diags)
	}
	if len(state.Invites) != 1 || state.Invites[0].RoleName.ValueString() != "Member" || len(state.Invites[0].Projects) != 1 || state.Invites[0].Projects[0].Name.ValueString() != "A" {
		t.Fatalf("invites = %#v", state.Invites)
	}
}
