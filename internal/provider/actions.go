package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/action"
	actionschema "github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/lettermint/lettermint-go/v3"
)

var (
	_ action.ActionWithConfigure = (*verifyDomainDNSAction)(nil)
	_ action.ActionWithConfigure = (*verifyDomainDNSRecordAction)(nil)
	_ action.ActionWithConfigure = (*verifyRouteInboundDomainAction)(nil)
	_ action.ActionWithConfigure = (*startDomainDKIMUpgradeAction)(nil)
	_ action.ActionWithConfigure = (*activateDomainDKIMUpgradeAction)(nil)
	_ action.ActionWithConfigure = (*cancelDomainDKIMUpgradeAction)(nil)
	_ action.ActionWithConfigure = (*rotateDomainDKIMKeyAction)(nil)
)

type verifyDomainDNSAction struct{ client *clientData }
type verifyDomainDNSRecordAction struct{ client *clientData }
type verifyRouteInboundDomainAction struct{ client *clientData }
type startDomainDKIMUpgradeAction struct{ client *clientData }
type activateDomainDKIMUpgradeAction struct{ client *clientData }
type cancelDomainDKIMUpgradeAction struct{ client *clientData }
type rotateDomainDKIMKeyAction struct{ client *clientData }

type verifyDomainDNSActionModel struct {
	DomainID types.String `tfsdk:"domain_id"`
}
type verifyDomainDNSRecordActionModel struct {
	DomainID types.String `tfsdk:"domain_id"`
	RecordID types.String `tfsdk:"record_id"`
}
type verifyRouteInboundDomainActionModel struct {
	RouteID types.String `tfsdk:"route_id"`
}
type domainDKIMActionModel struct {
	DomainID types.String `tfsdk:"domain_id"`
}

func NewVerifyDomainDNSAction() action.Action          { return &verifyDomainDNSAction{} }
func NewVerifyDomainDNSRecordAction() action.Action    { return &verifyDomainDNSRecordAction{} }
func NewVerifyRouteInboundDomainAction() action.Action { return &verifyRouteInboundDomainAction{} }

func NewStartDomainDKIMUpgradeAction() action.Action    { return &startDomainDKIMUpgradeAction{} }
func NewActivateDomainDKIMUpgradeAction() action.Action { return &activateDomainDKIMUpgradeAction{} }
func NewCancelDomainDKIMUpgradeAction() action.Action   { return &cancelDomainDKIMUpgradeAction{} }
func NewRotateDomainDKIMKeyAction() action.Action       { return &rotateDomainDKIMKeyAction{} }

func configureAction(data any, target **clientData, resp *action.ConfigureResponse) {
	requireClient(data, target, &resp.Diagnostics)
}

func (a *verifyDomainDNSAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_verify_domain_dns"
}
func (a *verifyDomainDNSAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = actionschema.Schema{Description: "Verify all DNS records for a Lettermint domain.", Attributes: map[string]actionschema.Attribute{
		"domain_id": actionschema.StringAttribute{Required: true, Description: "Domain ID."},
	}}
}
func (a *verifyDomainDNSAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	configureAction(req.ProviderData, &a.client, resp)
}
func (a *verifyDomainDNSAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var config verifyDomainDNSActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := a.client.Domains.VerifyDNSRecords(ctx, config.DomainID.ValueString())
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot verify domain DNS records", err)
		return
	}
	if resp.SendProgress != nil {
		resp.SendProgress(action.InvokeProgressEvent{Message: result.Message})
	}
	if len(result.RecommendedFailedRecords) > 0 {
		resp.Diagnostics.AddWarning("Recommended DNS records did not verify", fmt.Sprintf("Lettermint reported %d recommended DNS record(s) that did not verify.", len(result.RecommendedFailedRecords)))
	}
}

func (a *verifyDomainDNSRecordAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_verify_domain_dns_record"
}
func (a *verifyDomainDNSRecordAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = actionschema.Schema{Description: "Verify one DNS record for a Lettermint domain.", Attributes: map[string]actionschema.Attribute{
		"domain_id": actionschema.StringAttribute{Required: true, Description: "Domain ID."},
		"record_id": actionschema.StringAttribute{Required: true, Description: "DNS record ID."},
	}}
}
func (a *verifyDomainDNSRecordAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	configureAction(req.ProviderData, &a.client, resp)
}
func (a *verifyDomainDNSRecordAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var config verifyDomainDNSRecordActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := a.client.Domains.VerifyDNSRecord(ctx, config.DomainID.ValueString(), config.RecordID.ValueString())
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot verify domain DNS record", err)
		return
	}
	if resp.SendProgress != nil {
		resp.SendProgress(action.InvokeProgressEvent{Message: result.Message})
	}
}

func (a *verifyRouteInboundDomainAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_verify_route_inbound_domain"
}
func (a *verifyRouteInboundDomainAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = actionschema.Schema{Description: "Verify the inbound domain for a Lettermint route.", Attributes: map[string]actionschema.Attribute{
		"route_id": actionschema.StringAttribute{Required: true, Description: "Route ID."},
	}}
}
func (a *verifyRouteInboundDomainAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	configureAction(req.ProviderData, &a.client, resp)
}
func (a *verifyRouteInboundDomainAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	var config verifyRouteInboundDomainActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := a.client.Routes.VerifyInboundDomain(ctx, config.RouteID.ValueString())
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, "Cannot verify route inbound domain", err)
		return
	}
	if resp.SendProgress != nil {
		resp.SendProgress(action.InvokeProgressEvent{Message: result.Data.Message})
	}
}

func domainDKIMActionSchema(description string) actionschema.Schema {
	return actionschema.Schema{Description: description, Attributes: map[string]actionschema.Attribute{
		"domain_id": actionschema.StringAttribute{Required: true, Description: "Domain ID."},
	}}
}

// invokeDomainDKIMAction reads the domain ID, calls one DKIM endpoint, and
// reports the API message and the DKIM transition that the response returns.
// With listMigrationRecords, it also reports the DNS records with the
// verification scope migration, which a DKIM upgrade adds.
func invokeDomainDKIMAction(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse, summary string, listMigrationRecords bool, call func(context.Context, string) (*lettermint.DomainMutationResponse, error)) {
	var config domainDKIMActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	result, err := call(ctx, config.DomainID.ValueString())
	if err != nil {
		appendClientDiagnostic(&resp.Diagnostics, summary, err)
		return
	}
	if resp.SendProgress == nil {
		return
	}
	for _, message := range domainDKIMProgress(result, listMigrationRecords) {
		resp.SendProgress(action.InvokeProgressEvent{Message: message})
	}
}

func domainDKIMProgress(result *lettermint.DomainMutationResponse, listMigrationRecords bool) []string {
	messages := []string{result.Message}
	domain := result.Data
	if transition, ok := domain.DkimTransition.Get(); ok {
		message := fmt.Sprintf("DKIM transition %s of %s is in state %s.", transition.Type, domain.Domain, transition.State)
		if transition.CompletesAfter != nil {
			message = fmt.Sprintf("DKIM transition %s of %s is in state %s and completes after %s.", transition.Type, domain.Domain, transition.State, *transition.CompletesAfter)
		}
		messages = append(messages, message)
	} else {
		messages = append(messages, fmt.Sprintf("%s has no DKIM transition in progress. DKIM mode: %s.", domain.Domain, domain.DkimMode))
	}
	if listMigrationRecords {
		for _, record := range domain.DNSRecords {
			if record.VerificationScope != lettermint.DnsVerificationScopeMigration {
				continue
			}
			messages = append(messages, fmt.Sprintf("Add DNS record %s %s with content %s (record ID %s, status %s).", record.Type, record.Fqdn, record.Content, record.ID, record.Status))
		}
	}
	return messages
}

func (a *startDomainDKIMUpgradeAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_start_domain_dkim_upgrade"
}
func (a *startDomainDKIMUpgradeAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = domainDKIMActionSchema("Start the managed DKIM upgrade of a Lettermint domain that uses a `legacy_txt` DKIM record. " +
		"Lettermint adds two DKIM CNAME records with the verification scope `migration`. The action shows them in its progress output. Add them to your DNS. " +
		"The current DKIM TXT record keeps signing until the upgrade completes. " +
		"When `dkim_transition.state` is `ready_to_activate`, invoke `lettermint_activate_domain_dkim_upgrade`. " +
		"Invoking this action again returns the upgrade that is already in progress. A domain that already uses managed DKIM does not change.")
}
func (a *startDomainDKIMUpgradeAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	configureAction(req.ProviderData, &a.client, resp)
}
func (a *startDomainDKIMUpgradeAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	invokeDomainDKIMAction(ctx, req, resp, "Cannot start domain DKIM upgrade", true, func(ctx context.Context, domainID string) (*lettermint.DomainMutationResponse, error) {
		return a.client.Domains.StartDkimUpgrade(ctx, domainID)
	})
}

func (a *activateDomainDKIMUpgradeAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_activate_domain_dkim_upgrade"
}
func (a *activateDomainDKIMUpgradeAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = domainDKIMActionSchema("Activate the managed DKIM upgrade of a Lettermint domain. " +
		"Lettermint checks both DKIM CNAME records again, then starts a grace period in which both keys are published. " +
		"The upgrade completes at `dkim_transition.completes_after`, and `dkim_mode` then changes to `managed_cname`. After that you can remove the old DKIM TXT record. " +
		"Invoking this action again during the grace period, or after the upgrade completed, changes nothing. " +
		"The API returns an error when the domain has no upgrade or the upgrade is not ready.")
}
func (a *activateDomainDKIMUpgradeAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	configureAction(req.ProviderData, &a.client, resp)
}
func (a *activateDomainDKIMUpgradeAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	invokeDomainDKIMAction(ctx, req, resp, "Cannot activate domain DKIM upgrade", false, func(ctx context.Context, domainID string) (*lettermint.DomainMutationResponse, error) {
		return a.client.Domains.ActivateDkimUpgrade(ctx, domainID)
	})
}

func (a *cancelDomainDKIMUpgradeAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cancel_domain_dkim_upgrade"
}
func (a *cancelDomainDKIMUpgradeAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = domainDKIMActionSchema("Cancel the managed DKIM upgrade of a Lettermint domain. " +
		"Lettermint removes the DKIM CNAME records of the upgrade. The domain keeps its DKIM TXT record. " +
		"An upgrade cannot be cancelled after its grace period started. " +
		"Without an upgrade in progress nothing changes, and a key rotation is never cancelled.")
}
func (a *cancelDomainDKIMUpgradeAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	configureAction(req.ProviderData, &a.client, resp)
}
func (a *cancelDomainDKIMUpgradeAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	invokeDomainDKIMAction(ctx, req, resp, "Cannot cancel domain DKIM upgrade", false, func(ctx context.Context, domainID string) (*lettermint.DomainMutationResponse, error) {
		return a.client.Domains.CancelDkimUpgrade(ctx, domainID)
	})
}

func (a *rotateDomainDKIMKeyAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_rotate_domain_dkim_key"
}
func (a *rotateDomainDKIMKeyAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = domainDKIMActionSchema("Start a DKIM key rotation for a Lettermint domain that uses managed DKIM. " +
		"The DKIM CNAME records stay the same, so no DNS change is needed. " +
		"Lettermint publishes the new key, then keeps both keys published during a grace period. " +
		"Lettermint also rotates keys on a schedule, so you only need this action to replace a key early. " +
		"Invoking this action again during a rotation returns the rotation that is in progress.")
}
func (a *rotateDomainDKIMKeyAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	configureAction(req.ProviderData, &a.client, resp)
}
func (a *rotateDomainDKIMKeyAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	invokeDomainDKIMAction(ctx, req, resp, "Cannot rotate domain DKIM key", false, func(ctx context.Context, domainID string) (*lettermint.DomainMutationResponse, error) {
		return a.client.Domains.RotateDkimKey(ctx, domainID)
	})
}
