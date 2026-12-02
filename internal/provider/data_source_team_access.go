package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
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
