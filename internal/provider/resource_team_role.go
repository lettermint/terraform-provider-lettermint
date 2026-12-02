package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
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
	_ resource.Resource                = (*teamRoleResource)(nil)
	_ resource.ResourceWithConfigure   = (*teamRoleResource)(nil)
	_ resource.ResourceWithImportState = (*teamRoleResource)(nil)
)

// teamRolePermissions lists the RbacPermission values of the Team API.
var teamRolePermissions = []string{
	"team:manage", "billing:manage", "security:manage", "audit:read", "support:manage",
	"members:read", "members:manage", "roles:manage",
	"team_tokens:read", "team_tokens:manage", "team_tokens:rotate", "team_tokens:revoke",
	"projects:create", "team_suppressions:read", "team_suppressions:add", "team_suppressions:remove",
	"projects:read", "projects:manage", "projects:delete",
	"routes:read", "routes:manage", "routes:delete",
	"domains:read", "domains:manage", "domains:delete",
	"project_tokens:read", "project_tokens:manage", "project_tokens:rotate", "project_tokens:revoke",
	"webhooks:read", "webhooks:manage", "webhooks:delete", "webhooks:rotate_secret",
	"stats:read", "analytics:read", "messages:read", "messages:read_content", "messages:send",
	"suppressions:read", "suppressions:add", "suppressions:remove",
}

type teamRoleResource struct {
	client *clientData
}

type teamRoleResourceModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Description       types.String `tfsdk:"description"`
	Permissions       types.Set    `tfsdk:"permissions"`
	ReplacementRoleID types.String `tfsdk:"replacement_role_id"`
	Assignable        types.Bool   `tfsdk:"assignable"`
}

func NewTeamRoleResource() resource.Resource {
	return &teamRoleResource{}
}

func (r *teamRoleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_role"
}

func (r *teamRoleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage a custom Lettermint team role. Built-in roles cannot be managed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Lettermint resource ID.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "Role name. Role names are unique within the team.",
				Validators:  []validator.String{stringvalidator.LengthAtMost(100)},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Description: "Role description. Remove the argument to clear the description.",
				Validators:  []validator.String{stringvalidator.LengthAtMost(255)},
			},
			"permissions": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Complete permission set of the role. Include every permission that a chosen permission depends on. The API rejects permissions that the caller does not hold.",
				Validators: []validator.Set{
					setvalidator.SizeBetween(1, 100),
					setvalidator.ValueStringsAre(stringvalidator.OneOf(teamRolePermissions...)),
				},
			},
			"replacement_role_id": schema.StringAttribute{
				Optional:    true,
				Description: "ID of a non-Owner role in the same team that receives the members, invites, and SCIM groups of this role when Terraform destroys it. The API requires it only while the role is still assigned. The provider sends it only with the delete request.",
				Validators:  uuidValidators(),
			},
			"assignable": schema.BoolAttribute{
				Computed:      true,
				Description:   "Whether the role can be used for a new assignment under the current Lettermint plan of the team.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
		},
	}
}

func (r *teamRoleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	requireClient(req.ProviderData, &r.client, &resp.Diagnostics)
}

func (r *teamRoleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan teamRoleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	permissions := teamRolePermissionsFromPlan(ctx, plan.Permissions, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.client.Team.CreateRole(ctx, lettermint.CreateTeamRoleData{
		Name:        plan.Name.ValueString(),
		Description: knownString(plan.Description),
		Permissions: permissions,
	})
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot create team role", err)
		return
	}

	state := teamRoleModelFromAPI(*result, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *teamRoleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state teamRoleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.client.Team.RetrieveRole(ctx, state.ID.ValueString())
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot read team role", err)
		return
	}
	if result.SystemKey != nil {
		resp.Diagnostics.AddError(
			"Built-in team role",
			fmt.Sprintf("Role %s is the built-in %q role. lettermint_team_role manages custom roles only. Use the lettermint_team_roles data source to read built-in roles.", result.ID, *result.SystemKey),
		)
		return
	}

	state = teamRoleModelFromAPI(*result, state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *teamRoleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan teamRoleResourceModel
	var state teamRoleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID

	// replacement_role_id is used only on delete. A change to it alone needs no request.
	if plan.Name.Equal(state.Name) && plan.Description.Equal(state.Description) && plan.Permissions.Equal(state.Permissions) {
		plan.Assignable = state.Assignable
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}

	permissions := teamRolePermissionsFromPlan(ctx, plan.Permissions, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// The update replaces the role, so a removed description is sent as null.
	description := lettermint.Null[string]()
	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		description = lettermint.Value(plan.Description.ValueString())
	}
	result, err := r.client.Team.UpdateRole(ctx, state.ID.ValueString(), lettermint.UpdateTeamRoleData{
		Name:        plan.Name.ValueString(),
		Description: description,
		Permissions: permissions,
	})
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot update team role", err)
		return
	}

	plan = teamRoleModelFromAPI(*result, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *teamRoleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state teamRoleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var query *lettermint.DeleteTeamRoleQuery
	if replacement := queryString(state.ReplacementRoleID); replacement != "" {
		query = &lettermint.DeleteTeamRoleQuery{ReplacementRoleID: replacement}
	}
	_, err := r.client.Team.DeleteRole(ctx, state.ID.ValueString(), query)
	if err != nil && !isNotFound(err) {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot delete team role", err)
	}
}

func (r *teamRoleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func teamRoleModelFromAPI(role lettermint.TeamRoleData, previous teamRoleResourceModel) teamRoleResourceModel {
	previous.ID = stringValue(role.ID)
	previous.Name = stringValue(role.Name)
	previous.Description = optionalString(role.Description)
	previous.Permissions = teamRolePermissionSet(role.Permissions)
	previous.Assignable = types.BoolValue(role.Assignable)
	return previous
}

func teamRolePermissionsFromPlan(ctx context.Context, value types.Set, diags *diag.Diagnostics) []lettermint.RbacPermission {
	var values []string
	diags.Append(value.ElementsAs(ctx, &values, false)...)
	permissions := make([]lettermint.RbacPermission, 0, len(values))
	for _, permission := range values {
		permissions = append(permissions, lettermint.RbacPermission(permission))
	}
	return permissions
}

func teamRolePermissionSet(permissions []lettermint.RbacPermission) types.Set {
	elements := make([]attr.Value, 0, len(permissions))
	for _, permission := range permissions {
		elements = append(elements, types.StringValue(string(permission)))
	}
	return types.SetValueMust(types.StringType, elements)
}
