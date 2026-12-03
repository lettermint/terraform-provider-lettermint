package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/lettermint/lettermint-go/v3"
)

var (
	_ resource.Resource                = (*projectAPITokenResource)(nil)
	_ resource.ResourceWithConfigure   = (*projectAPITokenResource)(nil)
	_ resource.ResourceWithImportState = (*projectAPITokenResource)(nil)
)

type projectAPITokenResource struct {
	client *clientData
}

type projectAPITokenResourceModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Name       types.String `tfsdk:"name"`
	ShortToken types.Bool   `tfsdk:"short_token"`
	Token      types.String `tfsdk:"token"`
	AllowedIPs types.List   `tfsdk:"allowed_ips"`
	CreatedVia types.String `tfsdk:"created_via"`
	LastUsedAt types.String `tfsdk:"last_used_at"`
	CreatedAt  types.String `tfsdk:"created_at"`
}

func NewProjectAPITokenResource() resource.Resource {
	return &projectAPITokenResource{}
}

func (r *projectAPITokenResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_api_token"
}

func projectAPITokenResourceSchema() schema.Schema {
	keepState := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	return schema.Schema{
		Description: "Manage a Lettermint Project API token. The API cannot change a Project API token, so every argument change creates a new token.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Lettermint resource ID.",
				PlanModifiers: keepState,
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "Project ID.",
				PlanModifiers: requiresReplace(),
			},
			"name": schema.StringAttribute{
				Required:      true,
				Description:   "A name that identifies where the token is used.",
				Validators:    []validator.String{stringvalidator.LengthAtMost(255)},
				PlanModifiers: requiresReplace(),
			},
			"short_token": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Default:       booldefault.StaticBool(false),
				Description:   "Whether the API creates a shorter token for devices that limit password length.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.RequiresReplace()},
			},
			"token": schema.StringAttribute{
				Computed:      true,
				Sensitive:     true,
				Description:   "Project API token returned once when the token is created. Use it to send through the API, or as the SMTP password when SMTP is enabled for the project.",
				PlanModifiers: keepState,
			},
			"allowed_ips": schema.ListAttribute{
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "IP addresses and ranges allowed to use the token. Empty means any address.",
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

func (r *projectAPITokenResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = projectAPITokenResourceSchema()
}

func (r *projectAPITokenResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	requireClient(req.ProviderData, &r.client, &resp.Diagnostics)
}

func (r *projectAPITokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectAPITokenResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.client.Projects.APITokens.Create(ctx, plan.ProjectID.ValueString(), lettermint.StoreProjectApiTokenData{
		Name:       plan.Name.ValueString(),
		ShortToken: boolPointer(plan.ShortToken),
	})
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot create Project API token", err)
		return
	}

	state := projectAPITokenModelFromAPI(projectAPITokenFromSecret(result.Data), plan)
	state.Token = types.StringValue(result.Data.Token)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *projectAPITokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectAPITokenResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The API has no request that reads one Project API token, so the
	// provider lists the project's tokens and looks for the ID.
	token, found, err := findProjectAPIToken(ctx, r.client, state.ProjectID.ValueString(), state.ID.ValueString())
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot read Project API token", err)
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}

	state = projectAPITokenModelFromAPI(token, state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is not reachable through a configuration change, because every
// argument requires a new token. It keeps the state for completeness.
func (r *projectAPITokenResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan projectAPITokenResourceModel
	var state projectAPITokenResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	plan.Token = state.Token
	plan.AllowedIPs = state.AllowedIPs
	plan.CreatedVia = state.CreatedVia
	plan.LastUsedAt = state.LastUsedAt
	plan.CreatedAt = state.CreatedAt
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *projectAPITokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectAPITokenResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	_, err := r.client.Projects.APITokens.Delete(ctx, state.ProjectID.ValueString(), state.ID.ValueString())
	if err != nil && !isNotFound(err) {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot delete Project API token", err)
	}
}

// ImportState accepts "<project_id>/<token_id>", because the API reads
// Project API tokens through their project.
func (r *projectAPITokenResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	projectID, tokenID, ok := strings.Cut(req.ID, "/")
	if !ok || projectID == "" || tokenID == "" || strings.Contains(tokenID, "/") {
		resp.Diagnostics.AddError(
			"Invalid import ID",
			"Use the format <project_id>/<token_id>, for example 00000000-0000-4000-8000-000000000000/00000000-0000-4000-8000-000000000001.",
		)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), projectID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), tokenID)...)
}

// findProjectAPIToken lists the project's API tokens, follows every page, and
// returns the token with the ID.
func findProjectAPIToken(ctx context.Context, client *clientData, projectID, id string) (lettermint.ProjectApiToken, bool, error) {
	for token, err := range client.Projects.APITokens.Iterate(ctx, projectID, nil) {
		if err != nil {
			return lettermint.ProjectApiToken{}, false, err
		}
		if token.ID == id {
			return token, true, nil
		}
	}
	return lettermint.ProjectApiToken{}, false, nil
}

func projectAPITokenModelFromAPI(token lettermint.ProjectApiToken, previous projectAPITokenResourceModel) projectAPITokenResourceModel {
	previous.ID = stringValue(token.ID)
	previous.ProjectID = stringValue(token.ProjectID)
	previous.Name = stringValue(token.Name)
	previous.ShortToken = types.BoolValue(token.ShortToken)
	previous.AllowedIPs = stringListValue(token.AllowedIPs)
	previous.CreatedVia = apiTokenSource(token.CreatedVia)
	previous.LastUsedAt = nullableString(token.LastUsedAt)
	previous.CreatedAt = stringValue(token.CreatedAt)
	return previous
}

func projectAPITokenFromSecret(value lettermint.ProjectApiTokenSecret) lettermint.ProjectApiToken {
	return lettermint.ProjectApiToken{
		ID: value.ID, ProjectID: value.ProjectID, Name: value.Name, ShortToken: value.ShortToken,
		CreatedVia: value.CreatedVia, AllowedIPs: value.AllowedIPs, LastUsedAt: value.LastUsedAt, CreatedAt: value.CreatedAt,
	}
}
