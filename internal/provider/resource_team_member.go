package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/lettermint/lettermint-go/v3"
)

var (
	_ resource.Resource                = (*teamMemberResource)(nil)
	_ resource.ResourceWithConfigure   = (*teamMemberResource)(nil)
	_ resource.ResourceWithImportState = (*teamMemberResource)(nil)
)

type teamMemberResource struct {
	client *clientData
}

type teamMemberResourceModel struct {
	ID              types.String `tfsdk:"id"`
	UserID          types.String `tfsdk:"user_id"`
	RoleID          types.String `tfsdk:"role_id"`
	ProjectScope    types.String `tfsdk:"project_scope"`
	ProjectIDs      types.Set    `tfsdk:"project_ids"`
	RemoveOnDestroy types.Bool   `tfsdk:"remove_on_destroy"`
	Name            types.String `tfsdk:"name"`
	Email           types.String `tfsdk:"email"`
	RoleName        types.String `tfsdk:"role_name"`
	JoinedAt        types.String `tfsdk:"joined_at"`
}

func NewTeamMemberResource() resource.Resource {
	return &teamMemberResource{}
}

func (r *teamMemberResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_member"
}

func (r *teamMemberResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage the role and project access of an existing Lettermint team member. Creating the resource replaces the current assignment of the member. By default, destroy removes the resource from state only, and the person stays in the team.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "User ID of the member. It is the same as `user_id`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"user_id": schema.StringAttribute{
				Required:      true,
				Description:   "User ID of an existing team member, as the team member list returns it.",
				PlanModifiers: requiresReplace(),
			},
			"role_id": schema.StringAttribute{
				Required:    true,
				Description: "ID of the non-Owner role of the member.",
				Validators:  uuidValidators(),
			},
			"project_scope": projectScopeAttribute(),
			"project_ids":   projectAccessIDsAttribute(),
			"remove_on_destroy": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Whether destroy removes the person from the team. Defaults to `false`: destroy removes the resource from state only and leaves the member and its last assignment unchanged. When `true`, destroy removes the person from the team. Apply a change to this value before the destroy.",
			},
			"name":      schema.StringAttribute{Computed: true, Description: "Name of the member."},
			"email":     schema.StringAttribute{Computed: true, Description: "Email address of the member."},
			"role_name": schema.StringAttribute{Computed: true, Description: "Name of the role."},
			"joined_at": schema.StringAttribute{Computed: true, Description: "Time the member joined the team."},
		},
	}
}

func (r *teamMemberResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	requireClient(req.ProviderData, &r.client, &resp.Diagnostics)
}

// Create adopts an existing member. The API has no request that adds a member,
// so this replaces the current assignment of the member.
func (r *teamMemberResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan teamMemberResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	member, ok := r.updateAssignment(ctx, plan, "Cannot assign team member", &resp.Diagnostics)
	if !ok {
		return
	}
	state := teamMemberModelFromAPI(member, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *teamMemberResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state teamMemberResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.client.Team.Members.Retrieve(ctx, state.UserID.ValueString())
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot read team member", err)
		return
	}

	state = teamMemberModelFromAPI(*result, state)
	if state.RemoveOnDestroy.IsNull() {
		state.RemoveOnDestroy = types.BoolValue(false)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *teamMemberResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan teamMemberResourceModel
	var state teamMemberResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// remove_on_destroy is used only on delete. A change to it alone needs no request.
	if plan.RoleID.Equal(state.RoleID) && plan.ProjectScope.Equal(state.ProjectScope) && plan.ProjectIDs.Equal(state.ProjectIDs) {
		state.RemoveOnDestroy = plan.RemoveOnDestroy
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}

	member, ok := r.updateAssignment(ctx, plan, "Cannot update team member assignment", &resp.Diagnostics)
	if !ok {
		return
	}
	plan = teamMemberModelFromAPI(member, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *teamMemberResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state teamMemberResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !state.RemoveOnDestroy.ValueBool() {
		return
	}
	_, err := r.client.Team.Members.Remove(ctx, state.UserID.ValueString())
	if err != nil && !isNotFound(err) {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot remove team member", err)
	}
}

func (r *teamMemberResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("user_id"), req, resp)
}

func (r *teamMemberResource) updateAssignment(ctx context.Context, plan teamMemberResourceModel, summary string, diags *diag.Diagnostics) (lettermint.TeamMemberData, bool) {
	projectIDs := projectAccessIDs(ctx, plan.ProjectIDs, diags)
	if diags.HasError() {
		return lettermint.TeamMemberData{}, false
	}
	result, err := r.client.Team.Members.UpdateAssignment(ctx, plan.UserID.ValueString(), lettermint.UpdateTeamMemberAssignmentData{
		RoleID: plan.RoleID.ValueString(),
		ProjectAccess: lettermint.UpdateTeamMemberAssignmentDataProjectAccess{
			Scope:      lettermint.ProjectAccessScope(plan.ProjectScope.ValueString()),
			ProjectIDs: projectIDs,
		},
	})
	if err != nil {
		appendClientDiagnostic(diags, summary, err)
		return lettermint.TeamMemberData{}, false
	}
	return *result, true
}

func teamMemberModelFromAPI(member lettermint.TeamMemberData, previous teamMemberResourceModel) teamMemberResourceModel {
	previous.ID = stringValue(member.ID)
	previous.UserID = stringValue(member.ID)
	previous.RoleID = stringValue(member.Role.ID)
	previous.ProjectScope = stringValue(string(member.ProjectAccess.Scope))
	previous.ProjectIDs = projectAccessIDsValue(member.ProjectAccess, previous.ProjectIDs)
	previous.Name = stringValue(member.Name)
	previous.Email = stringValue(member.Email)
	previous.RoleName = stringValue(member.Role.Name)
	previous.JoinedAt = nullableString(member.JoinedAt)
	return previous
}
