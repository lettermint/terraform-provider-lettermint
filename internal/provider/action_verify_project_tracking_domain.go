package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/action"
	actionschema "github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/lettermint/lettermint-go/v3"
)

var _ action.ActionWithConfigure = (*verifyProjectTrackingDomainAction)(nil)

type verifyProjectTrackingDomainAction struct{ client *clientData }

type verifyProjectTrackingDomainActionModel struct {
	ProjectID types.String `tfsdk:"project_id"`
}

func NewVerifyProjectTrackingDomainAction() action.Action {
	return &verifyProjectTrackingDomainAction{}
}

func (a *verifyProjectTrackingDomainAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_verify_project_tracking_domain"
}
func (a *verifyProjectTrackingDomainAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = actionschema.Schema{Description: "Verify the CNAME record of the custom tracking domain of a Lettermint project.", Attributes: map[string]actionschema.Attribute{
		"project_id": actionschema.StringAttribute{Required: true, Description: "Project ID."},
	}}
}
func (a *verifyProjectTrackingDomainAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	configureAction(req.ProviderData, &a.client, resp)
}
func (a *verifyProjectTrackingDomainAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var config verifyProjectTrackingDomainActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := a.client.Projects.TrackingDomain.Verify(ctx, config.ProjectID.ValueString())
	if err != nil {
		appendTrackingDomainVerificationDiagnostic(&resp.Diagnostics, err)
		return
	}
	if resp.SendProgress != nil {
		resp.SendProgress(action.InvokeProgressEvent{Message: result.Message})
	}
}

// appendTrackingDomainVerificationDiagnostic adds the CNAME check outcome that
// the API returns with HTTP 422 to the error, when the response contains it.
func appendTrackingDomainVerificationDiagnostic(diags *diag.Diagnostics, err error) {
	const summary = "Cannot verify project tracking domain"
	var validation *lettermint.ValidationError
	if !errors.As(err, &validation) || len(validation.Body) == 0 {
		appendClientDiagnostic(diags, summary, err)
		return
	}
	var outcome lettermint.ProjectTrackingDomainVerificationResponse
	if json.Unmarshal(validation.Body, &outcome) != nil || outcome.Data.ExpectedCname == "" {
		appendClientDiagnostic(diags, summary, err)
		return
	}

	var detail strings.Builder
	detail.WriteString(err.Error())
	fmt.Fprintf(&detail, "\n\nDomain: %s\nExpected CNAME: %s\n", outcome.Data.Domain, outcome.Data.ExpectedCname)
	if outcome.Data.FoundCname != nil {
		fmt.Fprintf(&detail, "Found CNAME: %s\n", *outcome.Data.FoundCname)
	} else {
		detail.WriteString("Found CNAME: none\n")
	}
	if outcome.Data.TemporaryError {
		detail.WriteString("\nThe DNS lookup failed. Invoke the action again later.")
	}
	diags.AddError(summary, strings.TrimRight(detail.String(), "\n"))
}
