package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/lettermint/lettermint-go/v3"
)

type teamRolesDataSource struct{ client *clientData }

type teamRolesDataSourceModel struct {
	Roles []teamRoleListModel `tfsdk:"roles"`
}
type teamRoleListModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	SystemKey   types.String `tfsdk:"system_key"`
	Permissions types.List   `tfsdk:"permissions"`
	Assignable  types.Bool   `tfsdk:"assignable"`
}

func NewTeamRolesDataSource() datasource.DataSource { return &teamRolesDataSource{} }

func (d *teamRolesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_roles"
}
func (d *teamRolesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	configureDataSource(req.ProviderData, &d.client, resp)
}
func (d *teamRolesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: "List the built-in and custom roles of the Lettermint team.", Attributes: map[string]schema.Attribute{
		"roles": schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true}, "name": schema.StringAttribute{Computed: true}, "description": schema.StringAttribute{Computed: true},
			"system_key":  schema.StringAttribute{Computed: true, Description: "Built-in role key: owner, admin, or member. Null for a custom role."},
			"permissions": schema.ListAttribute{Computed: true, ElementType: types.StringType},
			"assignable":  schema.BoolAttribute{Computed: true, Description: "Whether the role can be used for a new assignment under the current Lettermint plan of the team. The Owner role is listed but cannot be assigned through the Team API."},
		}}},
	}}
}
func (d *teamRolesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	result, err := d.client.Team.Roles(ctx)
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot list team roles", err)
		return
	}
	config := teamRolesDataSourceModel{Roles: make([]teamRoleListModel, 0, len(result.Data))}
	for _, role := range result.Data {
		permissions := make([]attr.Value, 0, len(role.Permissions))
		for _, permission := range role.Permissions {
			permissions = append(permissions, types.StringValue(string(permission)))
		}
		systemKey := types.StringNull()
		if role.SystemKey != nil {
			systemKey = types.StringValue(string(*role.SystemKey))
		}
		config.Roles = append(config.Roles, teamRoleListModel{ID: stringValue(role.ID), Name: stringValue(role.Name), Description: optionalString(role.Description), SystemKey: systemKey, Permissions: types.ListValueMust(types.StringType, permissions), Assignable: types.BoolValue(role.Assignable)})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

type teamInvitesDataSource struct{ client *clientData }

type teamInvitesDataSourceModel struct {
	PageSize types.Int64           `tfsdk:"page_size"`
	Invites  []teamInviteListModel `tfsdk:"invites"`
}
type teamInviteListModel struct {
	ID           types.String             `tfsdk:"id"`
	Email        types.String             `tfsdk:"email"`
	RoleID       types.String             `tfsdk:"role_id"`
	RoleName     types.String             `tfsdk:"role_name"`
	ProjectScope types.String             `tfsdk:"project_scope"`
	Projects     []teamAccessProjectModel `tfsdk:"projects"`
	CreatedAt    types.String             `tfsdk:"created_at"`
}

func NewTeamInvitesDataSource() datasource.DataSource { return &teamInvitesDataSource{} }

func teamAccessProjectsAttribute() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{Computed: true, Description: "Projects selected for the `selected` scope.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
		"id": schema.StringAttribute{Computed: true}, "name": schema.StringAttribute{Computed: true},
	}}}
}

func (d *teamInvitesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_invites"
}
func (d *teamInvitesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	configureDataSource(req.ProviderData, &d.client, resp)
}
func (d *teamInvitesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: "List the pending invitations of the Lettermint team. Accepted and revoked invites are not listed.", Attributes: map[string]schema.Attribute{
		"page_size": pageSizeAttribute(),
		"invites": schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true}, "email": schema.StringAttribute{Computed: true}, "role_id": schema.StringAttribute{Computed: true}, "role_name": schema.StringAttribute{Computed: true},
			"project_scope": schema.StringAttribute{Computed: true, Description: "Project access scope: all or selected."}, "projects": teamAccessProjectsAttribute(), "created_at": schema.StringAttribute{Computed: true},
		}}},
	}}
}
func (d *teamInvitesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config teamInvitesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Invites = []teamInviteListModel{}
	for item, err := range d.client.Team.Invites.Iterate(ctx, &lettermint.ListTeamInvitesQuery{PageSize: queryInt(config.PageSize)}) {
		if err != nil {
			appendClientDiagnostic(&resp.Diagnostics, "Cannot list team invites", err)
			return
		}
		config.Invites = append(config.Invites, teamInviteListModel{ID: stringValue(item.ID), Email: stringValue(item.Email), RoleID: stringValue(item.Role.ID), RoleName: stringValue(item.Role.Name), ProjectScope: stringValue(string(item.ProjectAccess.Scope)), Projects: teamAccessProjects(item.ProjectAccess), CreatedAt: stringValue(item.CreatedAt)})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

type teamMembersDataSource struct{ client *clientData }

type teamMembersDataSourceModel struct {
	ProjectID types.String          `tfsdk:"project_id"`
	PageSize  types.Int64           `tfsdk:"page_size"`
	Members   []teamMemberListModel `tfsdk:"members"`
}
type teamMemberListModel struct {
	ID           types.String             `tfsdk:"id"`
	Name         types.String             `tfsdk:"name"`
	Email        types.String             `tfsdk:"email"`
	RoleID       types.String             `tfsdk:"role_id"`
	RoleName     types.String             `tfsdk:"role_name"`
	ProjectScope types.String             `tfsdk:"project_scope"`
	Projects     []teamAccessProjectModel `tfsdk:"projects"`
	JoinedAt     types.String             `tfsdk:"joined_at"`
}

func NewTeamMembersDataSource() datasource.DataSource { return &teamMembersDataSource{} }

func (d *teamMembersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_members"
}
func (d *teamMembersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	configureDataSource(req.ProviderData, &d.client, resp)
}
func (d *teamMembersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: "List the members of the Lettermint team with their role and project access.", Attributes: map[string]schema.Attribute{
		"project_id": schema.StringAttribute{Optional: true, Description: "List only the members who can access this project: members with access to all projects and members selected for it. An unknown project returns an empty list.", Validators: uuidValidators()},
		"page_size":  pageSizeAttribute(),
		"members": schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "User ID of the member."}, "name": schema.StringAttribute{Computed: true}, "email": schema.StringAttribute{Computed: true},
			"role_id": schema.StringAttribute{Computed: true}, "role_name": schema.StringAttribute{Computed: true},
			"project_scope": schema.StringAttribute{Computed: true, Description: "Project access scope: all or selected."}, "projects": teamAccessProjectsAttribute(), "joined_at": schema.StringAttribute{Computed: true},
		}}},
	}}
}
func (d *teamMembersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config teamMembersDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Members = []teamMemberListModel{}
	query := &lettermint.ListTeamMembersQuery{FilterProjectID: queryString(config.ProjectID), PageSize: queryInt(config.PageSize)}
	for item, err := range d.client.Team.Members.Iterate(ctx, query) {
		if err != nil {
			appendClientDiagnostic(&resp.Diagnostics, "Cannot list team members", err)
			return
		}
		config.Members = append(config.Members, teamMemberListModel{ID: stringValue(item.ID), Name: stringValue(item.Name), Email: stringValue(item.Email), RoleID: stringValue(item.Role.ID), RoleName: stringValue(item.Role.Name), ProjectScope: stringValue(string(item.ProjectAccess.Scope)), Projects: teamAccessProjects(item.ProjectAccess), JoinedAt: nullableString(item.JoinedAt)})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
