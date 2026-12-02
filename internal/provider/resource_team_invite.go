package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/lettermint/lettermint-go/v3"
)

var (
	_ resource.Resource                = (*teamInviteResource)(nil)
	_ resource.ResourceWithConfigure   = (*teamInviteResource)(nil)
	_ resource.ResourceWithImportState = (*teamInviteResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*teamInviteResource)(nil)
)

type teamInviteResource struct {
	client *clientData
}

type teamInviteResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Email        types.String `tfsdk:"email"`
	RoleID       types.String `tfsdk:"role_id"`
	ProjectScope types.String `tfsdk:"project_scope"`
	ProjectIDs   types.Set    `tfsdk:"project_ids"`
	RoleName     types.String `tfsdk:"role_name"`
	Pending      types.Bool   `tfsdk:"pending"`
	CreatedAt    types.String `tfsdk:"created_at"`
}

func NewTeamInviteResource() resource.Resource {
	return &teamInviteResource{}
}

func (r *teamInviteResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_invite"
}

func (r *teamInviteResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Invite a person to the Lettermint team with a role and project access. Creating the resource sends the invitation email. After the invite is accepted or revoked, the resource stays in state with `pending = false`, and Terraform does not send a new invitation.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Lettermint resource ID.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"email": schema.StringAttribute{
				Required:    true,
				Description: "Email address of the person to invite. A change to the address sends a new invitation email to the new address.",
				Validators:  []validator.String{stringvalidator.LengthAtMost(255)},
			},
			"role_id": schema.StringAttribute{
				Required:    true,
				Description: "ID of the role that the person receives. The Owner role cannot be assigned through an invite.",
				Validators:  uuidValidators(),
			},
			"project_scope": projectScopeAttribute(),
			"project_ids":   projectAccessIDsAttribute(),
			"role_name":     schema.StringAttribute{Computed: true, Description: "Name of the role."},
			"pending": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the invite is still pending. The value changes to `false` when the API no longer returns the invite, because the person accepted it or someone revoked it.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"created_at": schema.StringAttribute{
				Computed:      true,
				Description:   "Creation time.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *teamInviteResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	requireClient(req.ProviderData, &r.client, &resp.Diagnostics)
}

// ModifyPlan rejects a change to an invite that is no longer pending. The API
// cannot change it, and a new invite must be an explicit replacement.
func (r *teamInviteResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan teamInviteResourceModel
	var state teamInviteResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || state.Pending.IsNull() || state.Pending.ValueBool() {
		return
	}
	if plan.Email.Equal(state.Email) && plan.RoleID.Equal(state.RoleID) && plan.ProjectScope.Equal(state.ProjectScope) && plan.ProjectIDs.Equal(state.ProjectIDs) {
		return
	}
	resp.Diagnostics.AddError("Team invite is no longer pending", teamInviteNotPendingDetail(state))
}

func (r *teamInviteResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan teamInviteResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectIDs := projectAccessIDs(ctx, plan.ProjectIDs, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.client.Team.Invites.Create(ctx, lettermint.CreateTeamInviteData{
		Email:  plan.Email.ValueString(),
		RoleID: plan.RoleID.ValueString(),
		ProjectAccess: lettermint.CreateTeamInviteDataProjectAccess{
			Scope:      lettermint.ProjectAccessScope(plan.ProjectScope.ValueString()),
			ProjectIDs: projectIDs,
		},
	})
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot create team invite", err)
		return
	}

	state := teamInviteModelFromAPI(*result, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *teamInviteResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state teamInviteResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// An invite that is no longer pending cannot come back. Keep it without a request.
	if !state.Pending.IsNull() && !state.Pending.ValueBool() {
		return
	}

	result, err := r.client.Team.Invites.Retrieve(ctx, state.ID.ValueString())
	if isNotFound(err) {
		if state.Email.IsNull() {
			// An import of an invite that does not exist.
			resp.State.RemoveResource(ctx)
			return
		}
		// Keep the invite in state. A removed resource would make Terraform
		// create it again and send another invitation email.
		state.Pending = types.BoolValue(false)
		resp.Diagnostics.AddWarning("Team invite is no longer pending", teamInviteNotPendingDetail(state))
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		return
	}
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot read team invite", err)
		return
	}

	state = teamInviteModelFromAPI(*result, state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *teamInviteResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan teamInviteResourceModel
	var state teamInviteResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !state.Pending.IsNull() && !state.Pending.ValueBool() {
		resp.Diagnostics.AddError("Team invite is no longer pending", teamInviteNotPendingDetail(state))
		return
	}
	projectIDs := projectAccessIDs(ctx, plan.ProjectIDs, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.client.Team.Invites.Update(ctx, state.ID.ValueString(), lettermint.UpdateTeamInviteData{
		Email:  plan.Email.ValueString(),
		RoleID: plan.RoleID.ValueString(),
		ProjectAccess: lettermint.UpdateTeamInviteDataProjectAccess{
			Scope:      lettermint.ProjectAccessScope(plan.ProjectScope.ValueString()),
			ProjectIDs: projectIDs,
		},
	})
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot update team invite", err)
		return
	}

	plan.ID = state.ID
	plan = teamInviteModelFromAPI(*result, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *teamInviteResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state teamInviteResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// An invite that is no longer pending has nothing to revoke. The member stays in the team.
	if !state.Pending.IsNull() && !state.Pending.ValueBool() {
		return
	}
	_, err := r.client.Team.Invites.Revoke(ctx, state.ID.ValueString())
	if err != nil && !isNotFound(err) {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot revoke team invite", err)
	}
}

func (r *teamInviteResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func teamInviteModelFromAPI(invite lettermint.TeamInviteData, previous teamInviteResourceModel) teamInviteResourceModel {
	previous.ID = stringValue(invite.ID)
	if !sameEmail(previous.Email, invite.Email) {
		previous.Email = stringValue(invite.Email)
	}
	previous.RoleID = stringValue(invite.Role.ID)
	previous.RoleName = stringValue(invite.Role.Name)
	previous.ProjectScope = stringValue(string(invite.ProjectAccess.Scope))
	previous.ProjectIDs = projectAccessIDsValue(invite.ProjectAccess, previous.ProjectIDs)
	previous.Pending = types.BoolValue(true)
	previous.CreatedAt = stringValue(invite.CreatedAt)
	return previous
}

func teamInviteNotPendingDetail(state teamInviteResourceModel) string {
	return fmt.Sprintf("Lettermint no longer returns invite %s for %s as pending. The person accepted it, or someone revoked it outside Terraform. "+
		"Terraform keeps the invite in state with pending = false and does not send a new invitation. A change to the invite is not possible.\n\n"+
		"Use lettermint_team_member to manage the role and project access of a person who joined. "+
		"Remove the resource from the configuration when you no longer need it. Destroy then sends no request. "+
		"To send a new invitation on purpose, replace the resource without other changes, for example with terraform apply -replace.",
		state.ID.ValueString(), state.Email.ValueString())
}
