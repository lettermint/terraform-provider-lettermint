package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type routeInboundRulesDataSource struct{ client *clientData }

type routeInboundRulesDataSourceModel struct {
	RouteID types.String                `tfsdk:"route_id"`
	Rules   []routeInboundRuleListModel `tfsdk:"rules"`
}
type routeInboundRuleListModel struct {
	ID            types.String `tfsdk:"id"`
	Position      types.Int64  `tfsdk:"position"`
	Action        types.String `tfsdk:"action"`
	Senders       types.List   `tfsdk:"senders"`
	LastMatchedAt types.String `tfsdk:"last_matched_at"`
	CreatedAt     types.String `tfsdk:"created_at"`
}

func NewRouteInboundRulesDataSource() datasource.DataSource { return &routeInboundRulesDataSource{} }

func (d *routeInboundRulesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_route_inbound_rules"
}
func (d *routeInboundRulesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	configureDataSource(req.ProviderData, &d.client, resp)
}
func (d *routeInboundRulesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{Description: "List the inbound rules of a Lettermint inbound route, in the order they are checked.", Attributes: map[string]schema.Attribute{
		"route_id": schema.StringAttribute{Required: true, Description: "Inbound route ID."},
		"rules": schema.ListNestedAttribute{Computed: true, Description: "Inbound rules in the order they are checked. The first rule that matches the From address of a message decides it.", NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id":       schema.StringAttribute{Computed: true},
			"position": schema.Int64Attribute{Computed: true, Description: "Place of the rule in the order the rules are checked, from 1 (checked first)."},
			"action":   schema.StringAttribute{Computed: true, Description: "`allow`, `quarantine` or `reject`."},
			"senders": schema.ListNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
				"type":  schema.StringAttribute{Computed: true, Description: "`email` matches one address. `domain` matches the domain and all its subdomains."},
				"value": schema.StringAttribute{Computed: true, Description: "Email address or domain, in lowercase. A domain is in its ASCII (punycode) form."},
			}}},
			"last_matched_at": schema.StringAttribute{Computed: true, Description: "When the rule last matched an inbound message. Null when it has not matched yet."},
			"created_at":      schema.StringAttribute{Computed: true},
		}}},
	}}
}

// Read lists the rules of the route. The API returns every rule of a route
// in one response; the list is not paginated.
func (d *routeInboundRulesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config routeInboundRulesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := d.client.Routes.InboundRules.List(ctx, config.RouteID.ValueString())
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot list inbound rules", err)
		return
	}
	config.Rules = make([]routeInboundRuleListModel, 0, len(result.Data))
	for _, rule := range result.Data {
		config.Rules = append(config.Rules, routeInboundRuleListModel{
			ID:            stringValue(rule.ID),
			Position:      types.Int64Value(int64(rule.Position)),
			Action:        stringValue(string(rule.Action)),
			Senders:       inboundRuleSenderList(rule.Senders),
			LastMatchedAt: nullableString(rule.LastMatchedAt),
			CreatedAt:     stringValue(rule.CreatedAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
