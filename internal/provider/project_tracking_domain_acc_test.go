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

// trackingDomainAcceptanceAPI is a fake Team API for the project tracking
// domain. The project always exists. Its tracking domain starts unset.
type trackingDomainAcceptanceAPI struct {
	t           *testing.T
	mu          sync.Mutex
	domain      *string
	verified    bool
	puts        []string
	verifyCalls int
}

func (a *trackingDomainAcceptanceAPI) trackingDomain() map[string]any {
	value := map[string]any{
		"domain": nil, "verified": false, "active": false, "verified_at": nil, "last_verification_at": nil,
		"cname_target": "custom.ltrmnt.com",
	}
	if a.domain != nil {
		value["domain"] = *a.domain
	}
	if a.verified {
		value["verified"], value["active"] = true, true
		value["verified_at"], value["last_verification_at"] = "2026-11-26T09:00:00Z", "2026-11-26T09:00:00Z"
	}
	return value
}

func (a *trackingDomainAcceptanceAPI) RoundTrip(request *http.Request) (*http.Response, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if request.Header.Get("Authorization") != "Bearer test-token" {
		return apiResponse(request, http.StatusUnauthorized, map[string]any{"message": "Unauthorized."})
	}
	if request.URL.RawQuery != "" {
		a.t.Errorf("unexpected query for %s %s: %s", request.Method, request.URL.EscapedPath(), request.URL.RawQuery)
	}
	trackingPath := "/v1/projects/" + testProjectID + "/tracking-domain"
	path := request.URL.EscapedPath()
	switch {
	case request.Method == http.MethodGet && path == "/v1/projects/"+testProjectID:
		return apiResponse(request, http.StatusOK, map[string]any{
			"id": testProjectID, "name": "Application", "delivery_mode": "live", "smtp_enabled": false, "redact_email_content": false,
			"default_route_id": nil, "token_generated_at": nil, "token_last_used_at": nil, "token_last_used_ip": nil,
			"created_at": "2026-09-29T00:00:00Z", "updated_at": "2026-09-29T00:00:00Z", "tracking_domain": a.trackingDomain(),
		})
	case request.Method == http.MethodGet && path == trackingPath:
		return apiResponse(request, http.StatusOK, a.trackingDomain())
	case request.Method == http.MethodPut && path == trackingPath:
		body := requestJSON(request)
		domain, _ := body["domain"].(string)
		if len(body) != 1 || domain == "" {
			a.t.Errorf("request body = %#v, want only a domain", body)
		}
		a.puts = append(a.puts, domain)
		// The API stores the domain in lower case. A new domain needs a new verification.
		domain = strings.ToLower(domain)
		if a.domain == nil || *a.domain != domain {
			a.verified = false
		}
		a.domain = &domain
		return apiResponse(request, http.StatusOK, map[string]any{"data": a.trackingDomain(), "message": "The tracking domain has been saved."})
	case request.Method == http.MethodDelete && path == trackingPath:
		a.domain, a.verified = nil, false
		return &http.Response{StatusCode: http.StatusNoContent, Header: http.Header{}, Body: http.NoBody, Request: request}, nil
	case request.Method == http.MethodPost && path == trackingPath+"/verify":
		a.verifyCalls++
		if a.domain == nil {
			return apiResponse(request, http.StatusUnprocessableEntity, map[string]any{"message": "The project has no custom tracking domain."})
		}
		a.verified = true
		return apiResponse(request, http.StatusOK, map[string]any{
			"data": map[string]any{
				"domain": *a.domain, "verified": true, "verified_at": "2026-11-26T09:00:00Z",
				"expected_cname": "custom.ltrmnt.com", "found_cname": "custom.ltrmnt.com", "temporary_error": false,
			},
			"message": "The tracking domain is verified.",
		})
	default:
		return apiResponse(request, http.StatusNotFound, map[string]any{"message": fmt.Sprintf("No acceptance fixture for %s %s", request.Method, path)})
	}
}

func (a *trackingDomainAcceptanceAPI) state() (puts []string, verifyCalls int, removed bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.puts...), a.verifyCalls, a.domain == nil
}

func TestAccProjectTrackingDomain(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1 to run acceptance tests")
	}

	api := &trackingDomainAcceptanceAPI{t: t}
	factories := map[string]func() (tfprotov6.ProviderServer, error){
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

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		CheckDestroy: func(*terraform.State) error {
			if _, _, removed := api.state(); !removed {
				return fmt.Errorf("the tracking domain remains")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: trackingDomainAcceptanceConfig("Track.Example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_project_tracking_domain.test", "id", testProjectID),
					resource.TestCheckResourceAttr("lettermint_project_tracking_domain.test", "domain", "Track.Example.com"),
					resource.TestCheckResourceAttr("lettermint_project_tracking_domain.test", "cname_target", "custom.ltrmnt.com"),
					resource.TestCheckResourceAttr("lettermint_project_tracking_domain.test", "verified", "false"),
					resource.TestCheckResourceAttr("terraform_data.dns", "input.content", "custom.ltrmnt.com"),
				),
				PostApplyFunc: func() {
					if _, calls, _ := api.state(); calls != 1 {
						t.Errorf("verification count = %d, want 1", calls)
					}
				},
			},
			{
				// The next refresh reads the verification and the lower-case domain without a diff.
				Config: trackingDomainAcceptanceConfig("Track.Example.com"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_project_tracking_domain.test", "verified", "true"),
					resource.TestCheckResourceAttr("lettermint_project_tracking_domain.test", "active", "true"),
					resource.TestCheckResourceAttr("data.lettermint_project.test", "tracking_domain.domain", "track.example.com"),
					resource.TestCheckResourceAttr("data.lettermint_project.test", "tracking_domain.verified", "true"),
				),
			},
			{
				Config: trackingDomainAcceptanceConfig("links.example.com"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("lettermint_project_tracking_domain.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_project_tracking_domain.test", "domain", "links.example.com"),
					resource.TestCheckResourceAttr("lettermint_project_tracking_domain.test", "verified", "false"),
				),
				PostApplyFunc: func() {
					puts, _, _ := api.state()
					if want := []string{"Track.Example.com", "links.example.com"}; strings.Join(puts, ",") != strings.Join(want, ",") {
						t.Errorf("PUT domains = %v, want %v", puts, want)
					}
				},
			},
			{
				ResourceName:      "lettermint_project_tracking_domain.test",
				ImportState:       true,
				ImportStateId:     testProjectID,
				ImportStateVerify: true,
			},
		},
	})
}

func trackingDomainAcceptanceConfig(domain string) string {
	return fmt.Sprintf(`
provider "lettermint" {
  team_token = "test-token"
}

resource "lettermint_project_tracking_domain" "test" {
  project_id = %[1]q
  domain     = %[2]q
}

action "lettermint_verify_project_tracking_domain" "test" {
  config {
    project_id = lettermint_project_tracking_domain.test.project_id
  }
}

resource "terraform_data" "dns" {
  input = {
    type    = "CNAME"
    name    = lettermint_project_tracking_domain.test.domain
    content = lettermint_project_tracking_domain.test.cname_target
  }

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.lettermint_verify_project_tracking_domain.test]
    }
  }
}

data "lettermint_project" "test" {
  id = %[1]q

  depends_on = [terraform_data.dns]
}
`, testProjectID, domain)
}
