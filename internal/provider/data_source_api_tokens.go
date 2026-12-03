package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/lettermint/lettermint-go/v3"
)

type teamAPITokensDataSource struct{ client *clientData }
type projectAPITokensDataSource struct{ client *clientData }

type teamAPITokensDataSourceModel struct {
	Sort     types.List              `tfsdk:"sort"`
	PageSize types.Int64             `tfsdk:"page_size"`
	Tokens   []teamAPITokenListModel `tfsdk:"tokens"`
}
type teamAPITokenListModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Abilities  types.List   `tfsdk:"abilities"`
	AllowedIPs types.List   `tfsdk:"allowed_ips"`
	CreatedVia types.String `tfsdk:"created_via"`
	ExpiresAt  types.String `tfsdk:"expires_at"`
	LastUsedAt types.String `tfsdk:"last_used_at"`
	CreatedAt  types.String `tfsdk:"created_at"`
}

type projectAPITokensDataSourceModel struct {
	ProjectID types.String               `tfsdk:"project_id"`
	Sort      types.List                 `tfsdk:"sort"`
	PageSize  types.Int64                `tfsdk:"page_size"`
	Tokens    []projectAPITokenListModel `tfsdk:"tokens"`
}
type projectAPITokenListModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Name       types.String `tfsdk:"name"`
	ShortToken types.Bool   `tfsdk:"short_token"`
	AllowedIPs types.List   `tfsdk:"allowed_ips"`
	CreatedVia types.String `tfsdk:"created_via"`
	LastUsedAt types.String `tfsdk:"last_used_at"`
	CreatedAt  types.String `tfsdk:"created_at"`
}

func NewTeamAPITokensDataSource() datasource.DataSource    { return &teamAPITokensDataSource{} }
func NewProjectAPITokensDataSource() datasource.DataSource { return &projectAPITokensDataSource{} }

func (d *teamAPITokensDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_api_tokens"
}
func (d *teamAPITokensDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	configureDataSource(req.ProviderData, &d.client, resp)
}
func (d *teamAPITokensDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: "List the Team API tokens of the team. The API does not return token values.", Attributes: map[string]schema.Attribute{
		"sort": sortAttribute("name", "-name", "created_at", "-created_at"), "page_size": pageSizeAttribute(),
		"tokens": schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true}, "name": schema.StringAttribute{Computed: true},
			"abilities":    schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The token's abilities. `*` grants every ability."},
			"allowed_ips":  schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "IP addresses and ranges allowed to use the token. Empty means any address."},
			"created_via":  schema.StringAttribute{Computed: true, Description: "Where the token was created. Null for tokens created before this was recorded."},
			"expires_at":   schema.StringAttribute{Computed: true, Description: "Expiry time. Null when the token does not expire."},
			"last_used_at": schema.StringAttribute{Computed: true}, "created_at": schema.StringAttribute{Computed: true},
		}}},
	}}
}
func (d *teamAPITokensDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config teamAPITokensDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Tokens = []teamAPITokenListModel{}
	query := &lettermint.ListTeamApiTokensQuery{
		PageSize: queryInt(config.PageSize),
		Sort:     queryList[lettermint.ListTeamApiTokensQuerySortItem](ctx, config.Sort, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	for item, err := range d.client.Team.APITokens.Iterate(ctx, query) {
		if err != nil {
			appendClientDiagnostic(&resp.Diagnostics, "Cannot list Team API tokens", err)
			return
		}
		config.Tokens = append(config.Tokens, teamAPITokenListModel{
			ID: stringValue(item.ID), Name: stringValue(item.Name), Abilities: stringListValue(item.Abilities),
			AllowedIPs: stringListValue(item.AllowedIPs), CreatedVia: apiTokenSource(item.CreatedVia), ExpiresAt: nullableString(item.ExpiresAt),
			LastUsedAt: nullableString(item.LastUsedAt), CreatedAt: stringValue(item.CreatedAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

func (d *projectAPITokensDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_api_tokens"
}
func (d *projectAPITokensDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	configureDataSource(req.ProviderData, &d.client, resp)
}
func (d *projectAPITokensDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: "List the Project API tokens of one Lettermint project. The API does not return token values.", Attributes: map[string]schema.Attribute{
		"project_id": schema.StringAttribute{Required: true},
		"sort":       sortAttribute("name", "-name", "created_at", "-created_at"), "page_size": pageSizeAttribute(),
		"tokens": schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true}, "project_id": schema.StringAttribute{Computed: true}, "name": schema.StringAttribute{Computed: true},
			"short_token":  schema.BoolAttribute{Computed: true, Description: "Whether the token uses the shorter format for devices that limit password length."},
			"allowed_ips":  schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "IP addresses and ranges allowed to use the token. Empty means any address."},
			"created_via":  schema.StringAttribute{Computed: true, Description: "Where the token was created. Null for tokens created before this was recorded."},
			"last_used_at": schema.StringAttribute{Computed: true}, "created_at": schema.StringAttribute{Computed: true},
		}}},
	}}
}
func (d *projectAPITokensDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config projectAPITokensDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	config.Tokens = []projectAPITokenListModel{}
	query := &lettermint.ListProjectApiTokensQuery{
		PageSize: queryInt(config.PageSize),
		Sort:     queryList[lettermint.ListProjectApiTokensQuerySortItem](ctx, config.Sort, &resp.Diagnostics),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	for item, err := range d.client.Projects.APITokens.Iterate(ctx, config.ProjectID.ValueString(), query) {
		if err != nil {
			appendClientDiagnostic(&resp.Diagnostics, "Cannot list Project API tokens", err)
			return
		}
		config.Tokens = append(config.Tokens, projectAPITokenListModel{
			ID: stringValue(item.ID), ProjectID: stringValue(item.ProjectID), Name: stringValue(item.Name), ShortToken: types.BoolValue(item.ShortToken),
			AllowedIPs: stringListValue(item.AllowedIPs), CreatedVia: apiTokenSource(item.CreatedVia),
			LastUsedAt: nullableString(item.LastUsedAt), CreatedAt: stringValue(item.CreatedAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
