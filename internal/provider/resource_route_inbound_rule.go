package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/lettermint/lettermint-go/v3"
	"golang.org/x/net/idna"
)

var (
	_ resource.Resource                = (*routeInboundRuleResource)(nil)
	_ resource.ResourceWithConfigure   = (*routeInboundRuleResource)(nil)
	_ resource.ResourceWithImportState = (*routeInboundRuleResource)(nil)
)

type routeInboundRuleResource struct {
	client *clientData
}

type routeInboundRuleResourceModel struct {
	ID            types.String `tfsdk:"id"`
	RouteID       types.String `tfsdk:"route_id"`
	Action        types.String `tfsdk:"action"`
	Senders       types.Set    `tfsdk:"senders"`
	Position      types.Int64  `tfsdk:"position"`
	SenderDetails types.List   `tfsdk:"sender_details"`
	LastMatchedAt types.String `tfsdk:"last_matched_at"`
	CreatedAt     types.String `tfsdk:"created_at"`
}

func NewRouteInboundRuleResource() resource.Resource {
	return &routeInboundRuleResource{}
}

func (r *routeInboundRuleResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_route_inbound_rule"
}

func (r *routeInboundRuleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage an inbound rule of a Lettermint inbound route.",
		Attributes: map[string]schema.Attribute{
			"id":       computedIDAttribute(),
			"route_id": schema.StringAttribute{Required: true, Description: "Inbound route ID.", PlanModifiers: requiresReplace()},
			"action": schema.StringAttribute{
				Required:    true,
				Description: "What happens to a message whose From address matches a sender. `allow` skips the spam threshold, but only for senders that pass DMARC, or aligned DKIM or SPF; other senders fall through to the next rule. `quarantine` holds the message in quarantine. `reject` refuses the message during the SMTP transaction with a 550 reply; it is not stored or billed.",
				Validators:  enum(string(lettermint.InboundRuleActionAllow), string(lettermint.InboundRuleActionQuarantine), string(lettermint.InboundRuleActionReject)),
			},
			"senders": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "Email addresses or domains. A domain also covers its subdomains. The API stores each value in lowercase and each domain in its ASCII (punycode) form.",
				Validators: []validator.Set{
					setvalidator.SizeBetween(1, 1000),
					setvalidator.ValueStringsAre(stringvalidator.LengthAtMost(255)),
				},
			},
			"position": schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: "Place of the rule in the order the rules are checked, from 1 (checked first). Leave it unset to add the rule below the other rules and let its place follow changes to other rules. Set it to keep the rule at this place.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"sender_details": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Senders as the API stores them, with the type the API detected.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"type":  schema.StringAttribute{Computed: true, Description: "`email` matches one address. `domain` matches the domain and all its subdomains."},
					"value": schema.StringAttribute{Computed: true, Description: "Email address or domain, in lowercase. A domain is in its ASCII (punycode) form."},
				}},
			},
			"last_matched_at": schema.StringAttribute{Computed: true, Description: "When the rule last matched an inbound message. Null when it has not matched yet."},
			"created_at":      schema.StringAttribute{Computed: true, Description: "Creation time."},
		},
	}
}

func (r *routeInboundRuleResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	requireClient(req.ProviderData, &r.client, &resp.Diagnostics)
}

func (r *routeInboundRuleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan routeInboundRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	senders := inboundRuleSenders(ctx, plan.Senders, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.client.Routes.InboundRules.Create(ctx, plan.RouteID.ValueString(), lettermint.CreateInboundRuleRequest{
		Action:   lettermint.InboundRuleAction(plan.Action.ValueString()),
		Senders:  senders,
		Position: intPointer(plan.Position),
	})
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot create inbound rule", err)
		return
	}
	state := routeInboundRuleModelFromAPI(plan.RouteID.ValueString(), result.Data, plan)
	state.Position = appliedInboundRulePosition(plan.Position, result.Data.Position)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *routeInboundRuleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state routeInboundRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := r.client.Routes.InboundRules.List(ctx, state.RouteID.ValueString())
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot read inbound rule", err)
		return
	}
	for _, rule := range result.Data {
		if rule.ID == state.ID.ValueString() {
			state = routeInboundRuleModelFromAPI(state.RouteID.ValueString(), rule, state)
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *routeInboundRuleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan routeInboundRuleResourceModel
	var state routeInboundRuleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	request := routeInboundRuleUpdateRequest(ctx, plan, state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := r.client.Routes.InboundRules.Update(ctx, state.RouteID.ValueString(), state.ID.ValueString(), request)
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot update inbound rule", err)
		return
	}
	updated := routeInboundRuleModelFromAPI(state.RouteID.ValueString(), result.Data, plan)
	updated.Position = appliedInboundRulePosition(plan.Position, result.Data.Position)
	resp.Diagnostics.Append(resp.State.Set(ctx, &updated)...)
}

func (r *routeInboundRuleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state routeInboundRuleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.Routes.InboundRules.Delete(ctx, state.RouteID.ValueString(), state.ID.ValueString())
	if err != nil && !isNotFound(err) {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot delete inbound rule", err)
	}
}

// ImportState accepts an ID in the format route_id/rule_id. The API has no
// request that reads one rule, so the read needs the route ID too.
func (r *routeInboundRuleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	routeID, ruleID, ok := strings.Cut(req.ID, "/")
	if !ok || routeID == "" || ruleID == "" || strings.Contains(ruleID, "/") {
		resp.Diagnostics.AddError("Invalid import ID", fmt.Sprintf("Use the format route_id/rule_id. Got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("route_id"), routeID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), ruleID)...)
}

// routeInboundRuleUpdateRequest sends only the fields that change, as the API
// documents. Position is sent only when the configuration sets it and it
// differs from the position in state.
func routeInboundRuleUpdateRequest(ctx context.Context, plan, state routeInboundRuleResourceModel, diags *diag.Diagnostics) lettermint.UpdateInboundRuleRequest {
	var request lettermint.UpdateInboundRuleRequest
	if !plan.Action.Equal(state.Action) {
		action := lettermint.InboundRuleAction(plan.Action.ValueString())
		request.Action = &action
	}
	if !plan.Senders.Equal(state.Senders) {
		request.Senders = inboundRuleSenders(ctx, plan.Senders, diags)
	}
	if !plan.Position.IsNull() && !plan.Position.IsUnknown() && !plan.Position.Equal(state.Position) {
		request.Position = intPointer(plan.Position)
	}
	return request
}

// appliedInboundRulePosition returns the configured position after a create
// or update, so the state matches the plan. Without a configured position it
// returns the position from the API. The next read stores the position from
// the API, which shows a difference when other rules moved this rule.
func appliedInboundRulePosition(planned types.Int64, remote int) types.Int64 {
	if planned.IsNull() || planned.IsUnknown() {
		return types.Int64Value(int64(remote))
	}
	return planned
}

func routeInboundRuleModelFromAPI(routeID string, rule lettermint.InboundRule, previous routeInboundRuleResourceModel) routeInboundRuleResourceModel {
	previous.ID = stringValue(rule.ID)
	previous.RouteID = stringValue(routeID)
	previous.Action = stringValue(string(rule.Action))
	previous.Senders = inboundRuleSenderSet(rule.Senders, previous.Senders)
	previous.Position = types.Int64Value(int64(rule.Position))
	previous.SenderDetails = inboundRuleSenderList(rule.Senders)
	previous.LastMatchedAt = nullableString(rule.LastMatchedAt)
	previous.CreatedAt = stringValue(rule.CreatedAt)
	return previous
}

func inboundRuleSenders(ctx context.Context, value types.Set, diags *diag.Diagnostics) []string {
	var senders []string
	diags.Append(value.ElementsAs(ctx, &senders, false)...)
	return senders
}

// inboundRuleSenderSet maps the senders from the API to a set. The API stores
// each sender in lowercase and each domain in its ASCII (punycode) form. When
// a known sender in the previous value has the same stored form, the set keeps
// the previous spelling, so a configured value in another case does not show
// a difference.
func inboundRuleSenderSet(senders []lettermint.InboundRuleSender, previous types.Set) types.Set {
	spellings := map[string]string{}
	if !previous.IsNull() && !previous.IsUnknown() {
		for _, element := range previous.Elements() {
			value, ok := element.(types.String)
			if !ok || value.IsNull() || value.IsUnknown() {
				continue
			}
			spellings[inboundSenderForm(value.ValueString())] = value.ValueString()
		}
	}
	elements := make([]attr.Value, 0, len(senders))
	for _, sender := range senders {
		value := sender.Value
		if spelling, ok := spellings[inboundSenderForm(value)]; ok {
			value = spelling
		}
		elements = append(elements, types.StringValue(value))
	}
	return types.SetValueMust(types.StringType, elements)
}

// inboundSenderForm returns the documented stored form of a sender: lowercase,
// with the domain in its ASCII (punycode) form. A domain that cannot be
// converted stays in lowercase.
func inboundSenderForm(value string) string {
	value = strings.ToLower(value)
	at := strings.LastIndex(value, "@")
	local, domain := value[:at+1], value[at+1:]
	if ascii, err := idna.ToASCII(domain); err == nil {
		domain = ascii
	}
	return local + domain
}

func inboundRuleSenderObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{"type": types.StringType, "value": types.StringType}}
}

func inboundRuleSenderList(senders []lettermint.InboundRuleSender) types.List {
	elements := make([]attr.Value, 0, len(senders))
	for _, sender := range senders {
		elements = append(elements, types.ObjectValueMust(inboundRuleSenderObjectType().AttrTypes, map[string]attr.Value{
			"type":  stringValue(string(sender.Type)),
			"value": stringValue(sender.Value),
		}))
	}
	return types.ListValueMust(inboundRuleSenderObjectType(), elements)
}
