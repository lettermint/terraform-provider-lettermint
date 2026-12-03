package provider

import (
	"context"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/lettermint/lettermint-go/v3"
)

var (
	_ resource.Resource                = (*projectTrackingDomainResource)(nil)
	_ resource.ResourceWithConfigure   = (*projectTrackingDomainResource)(nil)
	_ resource.ResourceWithImportState = (*projectTrackingDomainResource)(nil)
)

// trackingDomainPattern is the domain pattern of UpdateProjectTrackingDomainData
// in the Lettermint OpenAPI document.
var trackingDomainPattern = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]*[a-zA-Z0-9])?)+$`)

type projectTrackingDomainResource struct {
	client *clientData
}

type projectTrackingDomainResourceModel struct {
	ID                 types.String `tfsdk:"id"`
	ProjectID          types.String `tfsdk:"project_id"`
	Domain             types.String `tfsdk:"domain"`
	CNAMETarget        types.String `tfsdk:"cname_target"`
	Verified           types.Bool   `tfsdk:"verified"`
	Active             types.Bool   `tfsdk:"active"`
	VerifiedAt         types.String `tfsdk:"verified_at"`
	LastVerificationAt types.String `tfsdk:"last_verification_at"`
}

func NewProjectTrackingDomainResource() resource.Resource {
	return &projectTrackingDomainResource{}
}

func (r *projectTrackingDomainResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_project_tracking_domain"
}

func (r *projectTrackingDomainResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage the custom tracking domain of a Lettermint project. Open and click tracking links use this domain after its CNAME record is verified.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "Project ID. A project has at most one custom tracking domain.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"project_id": schema.StringAttribute{
				Required:      true,
				Description:   "Project ID.",
				PlanModifiers: requiresReplace(),
			},
			"domain": schema.StringAttribute{
				Required:    true,
				Description: "A subdomain you control, such as `track.example.com`. Lettermint stores the domain in lower case. A change updates the resource in place.",
				Validators: []validator.String{
					stringvalidator.LengthAtMost(255),
					stringvalidator.RegexMatches(trackingDomainPattern, "must match the tracking domain format in the Lettermint OpenAPI document"),
				},
			},
			"cname_target": schema.StringAttribute{
				Computed:    true,
				Description: "The host name that `domain` must have a CNAME record for.",
			},
			"verified": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the CNAME record of the domain points to `cname_target`.",
			},
			"active": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether tracking links use the domain. False when the domain is not verified or the plan does not include custom tracking domains.",
			},
			"verified_at": schema.StringAttribute{
				Computed:    true,
				Description: "Verification time.",
			},
			"last_verification_at": schema.StringAttribute{
				Computed:    true,
				Description: "When Lettermint last checked the CNAME record. Lettermint checks verified domains again every day.",
			},
		},
	}
}

func (r *projectTrackingDomainResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	requireClient(req.ProviderData, &r.client, &resp.Diagnostics)
}

func (r *projectTrackingDomainResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectTrackingDomainResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.client.Projects.TrackingDomain.Update(ctx, plan.ProjectID.ValueString(), lettermint.UpdateProjectTrackingDomainData{Domain: plan.Domain.ValueString()})
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot set project tracking domain", err)
		return
	}

	plan.ID = plan.ProjectID
	state := projectTrackingDomainModelFromAPI(result.Data, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *projectTrackingDomainResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectTrackingDomainResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	result, err := r.client.Projects.TrackingDomain.Retrieve(ctx, state.ProjectID.ValueString())
	if isNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot read project tracking domain", err)
		return
	}
	// A null domain means that the project uses the Lettermint tracking domain,
	// so the custom tracking domain no longer exists.
	if result.Domain == nil {
		resp.State.RemoveResource(ctx)
		return
	}

	state = projectTrackingDomainModelFromAPI(*result, state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *projectTrackingDomainResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan projectTrackingDomainResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// domain is the only argument that changes in place. The API replaces the domain of the project.
	result, err := r.client.Projects.TrackingDomain.Update(ctx, plan.ProjectID.ValueString(), lettermint.UpdateProjectTrackingDomainData{Domain: plan.Domain.ValueString()})
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot update project tracking domain", err)
		return
	}

	plan.ID = plan.ProjectID
	state := projectTrackingDomainModelFromAPI(result.Data, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *projectTrackingDomainResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectTrackingDomainResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.client.Projects.TrackingDomain.Delete(ctx, state.ProjectID.ValueString())
	if err != nil && !isNotFound(err) {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot remove project tracking domain", err)
	}
}

// ImportState imports the custom tracking domain of the project with the given ID.
func (r *projectTrackingDomainResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("project_id"), req.ID)...)
}

func projectTrackingDomainModelFromAPI(domain lettermint.ProjectTrackingDomain, previous projectTrackingDomainResourceModel) projectTrackingDomainResourceModel {
	previous.Domain = trackingDomainValue(domain.Domain, previous.Domain)
	previous.CNAMETarget = stringValue(domain.CnameTarget)
	previous.Verified = types.BoolValue(domain.Verified)
	previous.Active = types.BoolValue(domain.Active)
	previous.VerifiedAt = nullableString(domain.VerifiedAt)
	previous.LastVerificationAt = nullableString(domain.LastVerificationAt)
	return previous
}

// trackingDomainValue keeps the configured spelling of the domain when the API
// returns the same domain in lower case, because the API stores it in lower case.
func trackingDomainValue(domain *string, previous types.String) types.String {
	if domain == nil {
		return types.StringNull()
	}
	if !previous.IsNull() && !previous.IsUnknown() && strings.EqualFold(previous.ValueString(), *domain) {
		return previous
	}
	return types.StringValue(*domain)
}

func projectTrackingDomainObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"domain":               types.StringType,
		"cname_target":         types.StringType,
		"verified":             types.BoolType,
		"active":               types.BoolType,
		"verified_at":          types.StringType,
		"last_verification_at": types.StringType,
	}}
}

// projectTrackingDomainObject maps the optional tracking_domain of a project.
// An absent value is null.
func projectTrackingDomainObject(domain *lettermint.ProjectTrackingDomain) types.Object {
	if domain == nil {
		return types.ObjectNull(projectTrackingDomainObjectType().AttrTypes)
	}
	return types.ObjectValueMust(projectTrackingDomainObjectType().AttrTypes, map[string]attr.Value{
		"domain":               nullableString(domain.Domain),
		"cname_target":         stringValue(domain.CnameTarget),
		"verified":             types.BoolValue(domain.Verified),
		"active":               types.BoolValue(domain.Active),
		"verified_at":          nullableString(domain.VerifiedAt),
		"last_verification_at": nullableString(domain.LastVerificationAt),
	})
}
