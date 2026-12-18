package provider

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/lettermint/lettermint-go/v3"
)

// dkimAcceptanceAPI is a fake Team API for one domain. It follows the
// documented behavior of the DKIM upgrade and key rotation endpoints.
type dkimAcceptanceAPI struct {
	t       *testing.T
	mu      sync.Mutex
	domain  map[string]any
	records []any
	invokes map[string]int
}

func newDKIMAcceptanceAPI(t *testing.T) *dkimAcceptanceAPI {
	return &dkimAcceptanceAPI{t: t, invokes: map[string]int{}}
}

func dkimAcceptanceRecord(id, recordType, hostname, content, purpose, scope string) map[string]any {
	return map[string]any{
		"id": id, "type": recordType, "hostname": hostname, "fqdn": hostname + ".example.com", "content": content,
		"status": "pending", "purpose": purpose, "verification_scope": scope, "required_for_verification": scope == "required",
		"verified_at": nil, "last_checked_at": nil,
	}
}

func (a *dkimAcceptanceAPI) RoundTrip(request *http.Request) (*http.Response, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if request.Header.Get("Authorization") != "Bearer test-token" {
		return apiResponse(request, http.StatusUnauthorized, map[string]any{"message": "Unauthorized."})
	}
	if request.Method == http.MethodGet && request.URL.EscapedPath() == "/v1/domains/"+testDomainID && request.URL.RawQuery == "include=dnsRecords" && a.domain != nil {
		return apiResponse(request, http.StatusOK, a.withRecords())
	}
	if request.URL.RawQuery != "" {
		a.t.Errorf("unexpected query for %s %s: %s", request.Method, request.URL.EscapedPath(), request.URL.RawQuery)
	}
	path := request.URL.EscapedPath()
	domainPath := "/v1/domains/" + testDomainID
	if request.Method == http.MethodPost && path == "/v1/domains" {
		a.domain = map[string]any{
			"id": testDomainID, "domain": "example.com", "dkim_mode": "legacy_txt", "rotation_ready": false,
			"dkim_transition": nil, "status_changed_at": nil, "created_at": "2026-09-29T00:00:00Z",
		}
		a.records = []any{dkimAcceptanceRecord(testRecordID, "TXT", "lm._domainkey", "v=DKIM1; k=rsa; p=key", "dkim_legacy", "required")}
		return apiResponse(request, http.StatusCreated, a.withRecords())
	}
	if a.domain == nil || !strings.HasPrefix(path, domainPath) {
		return apiResponse(request, http.StatusNotFound, map[string]any{"error": map[string]any{"code": "RESOURCE_NOT_FOUND", "message": "Not found."}})
	}

	transition, _ := a.domain["dkim_transition"].(map[string]any)
	switch {
	case request.Method == http.MethodGet && path == domainPath:
		// Without include=dnsRecords, the API leaves out the DNS records.
		return apiResponse(request, http.StatusOK, a.domain)
	case request.Method == http.MethodDelete && path == domainPath:
		a.domain = nil
		return apiResponse(request, http.StatusOK, map[string]any{"message": "Domain deleted successfully."})
	case request.Method == http.MethodPost && path == domainPath+"/dkim/upgrade":
		a.invokes["start"]++
		if a.domain["dkim_mode"] == "managed_cname" {
			return a.mutation(request, http.StatusOK, "The domain already uses managed DKIM.")
		}
		if transition == nil {
			a.domain["dkim_transition"] = map[string]any{"type": "legacy_upgrade", "state": "awaiting_dns", "completes_after": nil}
			a.records = append(a.records,
				dkimAcceptanceRecord("record-cname-1", "CNAME", "lm1._domainkey", "lm1.example.dkim.lettermint.co", "dkim_primary", "migration"),
				dkimAcceptanceRecord("record-cname-2", "CNAME", "lm2._domainkey", "lm2.example.dkim.lettermint.co", "dkim_secondary", "migration"),
			)
		}
		return a.mutation(request, http.StatusAccepted, "DKIM upgrade started.")
	case request.Method == http.MethodPost && path == domainPath+"/dkim/upgrade/activate":
		a.invokes["activate"]++
		switch {
		case transition == nil && a.domain["dkim_mode"] == "managed_cname":
			return a.mutation(request, http.StatusOK, "The domain already uses managed DKIM.")
		case transition == nil || transition["type"] != "legacy_upgrade":
			return apiError(request, "NO_DKIM_UPGRADE")
		case transition["state"] == "grace_period":
			return a.mutation(request, http.StatusOK, "DKIM upgrade already activated.")
		case transition["state"] != "ready_to_activate":
			return apiError(request, "DKIM_UPGRADE_NOT_READY")
		}
		transition["state"] = "grace_period"
		transition["completes_after"] = "2026-10-06T00:00:00Z"
		return a.mutation(request, http.StatusOK, "DKIM upgrade activated.")
	case request.Method == http.MethodDelete && path == domainPath+"/dkim/upgrade":
		a.invokes["cancel"]++
		if transition != nil && transition["type"] == "legacy_upgrade" {
			if transition["state"] == "grace_period" {
				return apiError(request, "DKIM_UPGRADE_IN_GRACE_PERIOD")
			}
			a.domain["dkim_transition"] = nil
			a.records = a.records[:1]
		}
		return a.mutation(request, http.StatusOK, "DKIM upgrade cancelled.")
	case request.Method == http.MethodPost && path == domainPath+"/dkim/rotate":
		a.invokes["rotate"]++
		if a.domain["dkim_mode"] != "managed_cname" {
			return apiError(request, "DKIM_ROTATION_UNAVAILABLE")
		}
		if transition == nil {
			a.domain["dkim_transition"] = map[string]any{"type": "rotation", "state": "preparing", "completes_after": nil}
		}
		return a.mutation(request, http.StatusAccepted, "DKIM key rotation started.")
	default:
		return apiResponse(request, http.StatusNotFound, map[string]any{"message": fmt.Sprintf("No acceptance fixture for %s %s", request.Method, path)})
	}
}

func (a *dkimAcceptanceAPI) withRecords() map[string]any {
	response := cloneMap(a.domain)
	response["dns_records"] = a.records
	return response
}

// mutation answers like the DKIM endpoints, which return the DNS records.
func (a *dkimAcceptanceAPI) mutation(request *http.Request, status int, message string) (*http.Response, error) {
	return apiResponse(request, status, map[string]any{"message": message, "data": a.withRecords()})
}

func apiError(request *http.Request, code string) (*http.Response, error) {
	return apiResponse(request, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{"code": code, "message": "The DKIM request cannot be completed."}})
}

// setTransitionState changes the transition outside Terraform, for example
// when Lettermint verifies the DKIM CNAME records.
func (a *dkimAcceptanceAPI) setTransitionState(state string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if transition, ok := a.domain["dkim_transition"].(map[string]any); ok {
		transition["state"] = state
	}
}

// completeUpgrade ends the grace period of the upgrade.
func (a *dkimAcceptanceAPI) completeUpgrade() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.domain["dkim_mode"] = "managed_cname"
	a.records = a.records[1:]
	a.domain["dkim_transition"] = nil
}

func (a *dkimAcceptanceAPI) invokeCount(name string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.invokes[name]
}

func (a *dkimAcceptanceAPI) exists() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.domain != nil
}

func (a *dkimAcceptanceAPI) transitionType() any {
	a.mu.Lock()
	defer a.mu.Unlock()
	if transition, ok := a.domain["dkim_transition"].(map[string]any); ok {
		return transition["type"]
	}
	return nil
}

func dkimAcceptanceProviderFactories(api http.RoundTripper) map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"lettermint": providerserver.NewProtocol6WithError(&lettermintProvider{
			version: "test",
			clientFactory: func(config clientConfig) (*lettermint.Client, error) {
				return lettermint.New(
					lettermint.WithTeamToken(config.Token),
					lettermint.WithBaseURL("https://api.example.test/v1"),
					lettermint.WithHTTPClient(&http.Client{Transport: api}),
				)
			},
		}),
	}
}

func TestAccDomainDKIMUpgradeAndRotation(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1 to run acceptance tests")
	}

	api := newDKIMAcceptanceAPI(t)
	transitionChecks := func(transitionType, state string) resource.TestCheckFunc {
		recordChecks := resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("lettermint_domain.test", "dns_records.#", "3"),
			resource.TestCheckResourceAttr("lettermint_domain.test", "dns_records.0.id", testRecordID),
			resource.TestCheckResourceAttr("lettermint_domain.test", "dns_records.1.id", "record-cname-1"),
			resource.TestCheckResourceAttr("lettermint_domain.test", "dns_records.2.id", "record-cname-2"),
		)
		if transitionType == "rotation" {
			recordChecks = resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("lettermint_domain.test", "dns_records.#", "2"),
				resource.TestCheckResourceAttr("lettermint_domain.test", "dns_records.0.id", "record-cname-1"),
				resource.TestCheckResourceAttr("lettermint_domain.test", "dns_records.1.id", "record-cname-2"),
			)
		}
		return resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("lettermint_domain.test", "dkim_transition.type", transitionType),
			resource.TestCheckResourceAttr("lettermint_domain.test", "dkim_transition.state", state),
			resource.TestCheckResourceAttr("data.lettermint_domain.test", "dkim_transition.type", transitionType),
			resource.TestCheckResourceAttr("data.lettermint_domain.test", "dkim_transition.state", state),
			recordChecks,
		)
	}
	emptyPlan := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: dkimAcceptanceProviderFactories(api),
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		CheckDestroy: func(*terraform.State) error {
			if api.exists() {
				return fmt.Errorf("acceptance domain remains")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: dkimAcceptanceConfig(),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_domain.test", "dkim_mode", "legacy_txt"),
					resource.TestCheckNoResourceAttr("lettermint_domain.test", "dkim_transition.type"),
					resource.TestCheckNoResourceAttr("data.lettermint_domain.test", "dkim_transition.type"),
					resource.TestCheckResourceAttr("lettermint_domain.test", "dns_records.#", "1"),
				),
			},
			{
				Config: dkimAcceptanceConfig("start"),
				PostApplyFunc: func() {
					if api.invokeCount("start") != 1 {
						t.Errorf("start count = %d, want 1", api.invokeCount("start"))
					}
				},
			},
			{
				// The refresh shows the upgrade without a planned change.
				Config:           dkimAcceptanceConfig("start"),
				ConfigPlanChecks: emptyPlan,
				Check: resource.ComposeAggregateTestCheckFunc(
					transitionChecks("legacy_upgrade", "awaiting_dns"),
					resource.TestCheckNoResourceAttr("lettermint_domain.test", "dkim_transition.completes_after"),
				),
			},
			{
				PreConfig: func() { api.setTransitionState("ready_to_activate") },
				Config:    dkimAcceptanceConfig("start", "activate"),
				PostApplyFunc: func() {
					if api.invokeCount("activate") != 1 {
						t.Errorf("activate count = %d, want 1", api.invokeCount("activate"))
					}
				},
			},
			{
				Config:           dkimAcceptanceConfig("start", "activate"),
				ConfigPlanChecks: emptyPlan,
				Check: resource.ComposeAggregateTestCheckFunc(
					transitionChecks("legacy_upgrade", "grace_period"),
					resource.TestCheckResourceAttr("lettermint_domain.test", "dkim_transition.completes_after", "2026-10-06T00:00:00Z"),
				),
			},
			{
				// A cancel after the rotation changes nothing, because a key rotation is never cancelled.
				PreConfig: func() { api.completeUpgrade() },
				Config:    dkimAcceptanceConfig("start", "activate", "rotate"),
				Check:     resource.TestCheckResourceAttr("lettermint_domain.test", "dkim_mode", "managed_cname"),
				PostApplyFunc: func() {
					if api.invokeCount("rotate") != 1 || api.invokeCount("cancel") != 1 {
						t.Errorf("rotate count = %d, cancel count = %d, want 1 and 1", api.invokeCount("rotate"), api.invokeCount("cancel"))
					}
					if got := api.transitionType(); got != "rotation" {
						t.Errorf("transition type = %v, want rotation", got)
					}
				},
			},
			{
				Config:           dkimAcceptanceConfig("start", "activate", "rotate"),
				ConfigPlanChecks: emptyPlan,
				Check:            transitionChecks("rotation", "preparing"),
			},
		},
	})
}

// dkimAcceptanceConfig returns a domain, a data source, and one trigger
// resource for each named step. Each trigger invokes its actions once, when
// Terraform creates it.
func dkimAcceptanceConfig(steps ...string) string {
	actions := map[string][]string{
		"start":    {"lettermint_start_domain_dkim_upgrade"},
		"activate": {"lettermint_activate_domain_dkim_upgrade"},
		"rotate":   {"lettermint_rotate_domain_dkim_key", "lettermint_cancel_domain_dkim_upgrade"},
	}
	var config strings.Builder
	config.WriteString(`
provider "lettermint" {
  team_token = "test-token"
}

resource "lettermint_domain" "test" {
  domain = "example.com"
}

data "lettermint_domain" "test" {
  id = lettermint_domain.test.id
}
`)
	for _, step := range steps {
		var references []string
		for _, name := range actions[step] {
			fmt.Fprintf(&config, `
action %q "test" {
  config {
    domain_id = lettermint_domain.test.id
  }
}
`, name)
			references = append(references, fmt.Sprintf("action.%s.test", name))
		}
		fmt.Fprintf(&config, `
resource "terraform_data" %q {
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [%s]
    }
  }
}
`, step, strings.Join(references, ", "))
	}
	return config.String()
}
