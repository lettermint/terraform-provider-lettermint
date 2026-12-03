package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/lettermint/lettermint-go/v3"
)

var (
	_ resource.Resource                = (*teamAPITokenResource)(nil)
	_ resource.ResourceWithConfigure   = (*teamAPITokenResource)(nil)
	_ resource.ResourceWithImportState = (*teamAPITokenResource)(nil)
)

type teamAPITokenResource struct {
	client *clientData
}

type teamAPITokenResourceModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Abilities  types.Set    `tfsdk:"abilities"`
	ExpiresAt  types.String `tfsdk:"expires_at"`
	Token      types.String `tfsdk:"token"`
	AllowedIPs types.List   `tfsdk:"allowed_ips"`
	CreatedVia types.String `tfsdk:"created_via"`
	LastUsedAt types.String `tfsdk:"last_used_at"`
	CreatedAt  types.String `tfsdk:"created_at"`
}

func NewTeamAPITokenResource() resource.Resource {
	return &teamAPITokenResource{}
}

func (r *teamAPITokenResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_api_token"
}

func teamAPITokenResourceSchema() schema.Schema {
	keepState := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	return schema.Schema{
		Description: "Manage a Lettermint Team API token.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Lettermint resource ID.",
				PlanModifiers: keepState,
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "A name that identifies where the token is used. A change updates the token in place.",
				Validators:  []validator.String{stringvalidator.LengthAtMost(255)},
			},
			"abilities": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The token's complete set of abilities, for example `read:projects`. `*` grants every ability. The token that the provider uses must also hold each ability. A change replaces the abilities in place.",
			},
			"expires_at": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "When the token expires, as an RFC 3339 date-time. When this argument is not set, the API uses the expiry of the token that the provider uses, if it has one. The value can't be later than that expiry. A change creates a new token.",
				Validators:  []validator.String{dateTimeValidator{}},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIf(expiryChanged, "A different expiry creates a new token.", "A different expiry creates a new token."),
				},
			},
			"token": schema.StringAttribute{
				Computed:      true,
				Sensitive:     true,
				Description:   "Team API token returned once when the token is created.",
				PlanModifiers: keepState,
			},
			"allowed_ips": schema.ListAttribute{
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "IP addresses and ranges allowed to use the token, copied from the token that created it. Empty means any address.",
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"created_via": schema.StringAttribute{
				Computed:      true,
				Description:   "Where the token was created.",
				PlanModifiers: keepState,
			},
			"last_used_at": schema.StringAttribute{Computed: true, Description: "Last token use time."},
			"created_at": schema.StringAttribute{
				Computed:      true,
				Description:   "Creation time.",
				PlanModifiers: keepState,
			},
		},
	}
}

func (r *teamAPITokenResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = teamAPITokenResourceSchema()
}

func (r *teamAPITokenResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	requireClient(req.ProviderData, &r.client, &resp.Diagnostics)
}

func (r *teamAPITokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan teamAPITokenResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	abilities := stringSetElements(ctx, plan.Abilities, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.client.Team.APITokens.Create(ctx, lettermint.StoreTeamApiTokenData{
		Name:      plan.Name.ValueString(),
		Abilities: abilities,
		ExpiresAt: knownString(plan.ExpiresAt),
	})
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot create Team API token", err)
		return
	}

	state := teamAPITokenModelFromAPI(teamAPITokenFromSecret(result.Data), plan)
	state.Token = types.StringValue(result.Data.Token)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *teamAPITokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state teamAPITokenResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API has no request that reads one Team API token, so the provider
	// lists the tokens and looks for the ID.
	token, found, err := findTeamAPIToken(ctx, r.client, state.ID.ValueString())
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot read Team API token", err)
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	state = teamAPITokenModelFromAPI(token, state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *teamAPITokenResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan teamAPITokenResourceModel
	var state teamAPITokenResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Send only the changed fields. The API keeps the fields that a request
	// leaves out.
	var body lettermint.UpdateTeamApiTokenData
	if !plan.Name.Equal(state.Name) {
		body.Name = stringPointer(plan.Name)
	}
	if !plan.Abilities.Equal(state.Abilities) {
		body.Abilities = stringSetElements(ctx, plan.Abilities, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	plan.ID = state.ID
	plan.Token = state.Token
	if body.Name == nil && body.Abilities == nil {
		// Only the spelling of expires_at changed. The API has nothing to
		// update, so keep the values that the last read returned.
		plan.AllowedIPs = state.AllowedIPs
		plan.CreatedVia = state.CreatedVia
		plan.LastUsedAt = state.LastUsedAt
		plan.CreatedAt = state.CreatedAt
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}

	result, err := r.client.Team.APITokens.Update(ctx, state.ID.ValueString(), body)
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot update Team API token", err)
		return
	}

	plan = teamAPITokenModelFromAPI(*result, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *teamAPITokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state teamAPITokenResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.Team.APITokens.Delete(ctx, state.ID.ValueString())
	if err != nil && !isNotFound(err) {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot delete Team API token", err)
	}
}

func (r *teamAPITokenResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// findTeamAPIToken lists the Team API tokens, follows every page, and
// returns the token with the ID.
func findTeamAPIToken(ctx context.Context, client *clientData, id string) (lettermint.TeamApiToken, bool, error) {
	for token, err := range client.Team.APITokens.Iterate(ctx, nil) {
		if err != nil {
			return lettermint.TeamApiToken{}, false, err
		}
		if token.ID == id {
			return token, true, nil
		}
	}
	return lettermint.TeamApiToken{}, false, nil
}

func teamAPITokenModelFromAPI(token lettermint.TeamApiToken, previous teamAPITokenResourceModel) teamAPITokenResourceModel {
	previous.ID = stringValue(token.ID)
	previous.Name = stringValue(token.Name)
	previous.Abilities = stringSetValue(token.Abilities)
	previous.ExpiresAt = sameInstantString(previous.ExpiresAt, token.ExpiresAt)
	previous.AllowedIPs = stringListValue(token.AllowedIPs)
	previous.CreatedVia = apiTokenSource(token.CreatedVia)
	previous.LastUsedAt = nullableString(token.LastUsedAt)
	previous.CreatedAt = stringValue(token.CreatedAt)
	return previous
}

func teamAPITokenFromSecret(value lettermint.TeamApiTokenSecret) lettermint.TeamApiToken {
	return lettermint.TeamApiToken{
		ID: value.ID, Name: value.Name, Abilities: value.Abilities, AllowedIPs: value.AllowedIPs,
		CreatedVia: value.CreatedVia, ExpiresAt: value.ExpiresAt, LastUsedAt: value.LastUsedAt, CreatedAt: value.CreatedAt,
	}
}

func apiTokenSource(value *lettermint.ApiTokenSource) types.String {
	if value == nil {
		return types.StringNull()
	}
	return types.StringValue(string(*value))
}

func stringListValue(values []string) types.List {
	elements := make([]attr.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, types.StringValue(value))
	}
	return types.ListValueMust(types.StringType, elements)
}

func stringSetValue(values []string) types.Set {
	elements := make([]attr.Value, 0, len(values))
	for _, value := range values {
		elements = append(elements, types.StringValue(value))
	}
	return types.SetValueMust(types.StringType, elements)
}

// stringSetElements returns the strings of a set. A known empty set returns an
// empty, non-nil slice, so the request sends an empty array.
func stringSetElements(ctx context.Context, value types.Set, diags *diag.Diagnostics) []string {
	values := []string{}
	diags.Append(value.ElementsAs(ctx, &values, false)...)
	return values
}

// sameInstantString returns the previous value when it is the same instant as
// the API value. This keeps the configured spelling of a date-time, for
// example "2027-01-01T00:00:00Z" when the API returns another RFC 3339 form.
func sameInstantString(previous types.String, value *string) types.String {
	if value == nil {
		return types.StringNull()
	}
	if !previous.IsNull() && !previous.IsUnknown() && sameInstant(previous.ValueString(), *value) {
		return previous
	}
	return types.StringValue(*value)
}

func sameInstant(a, b string) bool {
	first, firstErr := time.Parse(time.RFC3339, a)
	second, secondErr := time.Parse(time.RFC3339, b)
	return firstErr == nil && secondErr == nil && first.Equal(second)
}

// expiryChanged replaces the token only when the planned expiry is another
// instant. Another RFC 3339 form of the same instant, for example after an
// import, updates the state without an API request.
func expiryChanged(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
	if req.PlanValue.IsUnknown() || req.PlanValue.IsNull() || req.StateValue.IsNull() {
		resp.RequiresReplace = true
		return
	}
	resp.RequiresReplace = !sameInstant(req.PlanValue.ValueString(), req.StateValue.ValueString())
}

type dateTimeValidator struct{}

func (dateTimeValidator) Description(context.Context) string {
	return "value must be an RFC 3339 date-time"
}

func (v dateTimeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (dateTimeValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid date-time", "The value must use the date-time format in the Lettermint OpenAPI document, for example 2027-01-01T00:00:00Z.")
	}
}
