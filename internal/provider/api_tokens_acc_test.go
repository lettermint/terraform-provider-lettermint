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

// tokenAcceptanceAPI is a fake Team API for Team and Project API tokens. It
// has no request that reads one token, like the real API.
type tokenAcceptanceAPI struct {
	t             *testing.T
	mu            sync.Mutex
	teamTokens    []map[string]any
	projectTokens []map[string]any
	creates       map[string]int
	updates       int
}

func newTokenAcceptanceAPI(t *testing.T) *tokenAcceptanceAPI {
	return &tokenAcceptanceAPI{
		t:       t,
		creates: map[string]int{},
		// The project's original token exists before Terraform runs.
		projectTokens: []map[string]any{{
			"id": "original", "project_id": testProjectID, "name": "Default", "short_token": false, "created_via": nil,
			"allowed_ips": []any{}, "last_used_at": nil, "created_at": "2026-12-01T00:00:00.000000Z",
		}},
	}
}

func (a *tokenAcceptanceAPI) RoundTrip(request *http.Request) (*http.Response, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if request.Header.Get("Authorization") != "Bearer test-token" {
		return apiResponse(request, http.StatusUnauthorized, map[string]any{"message": "Unauthorized."})
	}
	if request.URL.RawQuery != "" {
		a.t.Errorf("unexpected query for %s %s: %s", request.Method, request.URL.EscapedPath(), request.URL.RawQuery)
	}
	path := request.URL.EscapedPath()
	projectPath := "/v1/projects/" + testProjectID + "/api-tokens"
	switch {
	case request.Method == http.MethodGet && path == "/v1/team/api-tokens":
		return apiResponse(request, http.StatusOK, tokenPage(a.teamTokens))
	case request.Method == http.MethodPost && path == "/v1/team/api-tokens":
		body := requestJSON(request)
		a.creates["team"]++
		token := map[string]any{
			"id": fmt.Sprintf("team-token-%d", a.creates["team"]), "name": body["name"], "abilities": body["abilities"],
			"allowed_ips": []any{}, "created_via": "api", "expires_at": "2027-01-01T00:00:00.000000Z",
			"last_used_at": nil, "created_at": "2026-12-01T00:00:00.000000Z",
		}
		if body["expires_at"] != "2027-01-01T00:00:00Z" {
			a.t.Errorf("expires_at = %#v", body["expires_at"])
		}
		a.teamTokens = append(a.teamTokens, token)
		secret := cloneMap(token)
		secret["token"] = fmt.Sprintf("lm_team_test_%d", a.creates["team"])
		return apiResponse(request, http.StatusCreated, map[string]any{"data": secret, "message": "Team API token created."})
	case strings.HasPrefix(path, "/v1/team/api-tokens/"):
		index := tokenIndex(a.teamTokens, strings.TrimPrefix(path, "/v1/team/api-tokens/"))
		if index < 0 {
			return apiResponse(request, http.StatusNotFound, map[string]any{"message": "Not found."})
		}
		switch request.Method {
		case http.MethodPut:
			a.updates++
			body := requestJSON(request)
			a.expectTokenUpdate(body)
			for key, value := range body {
				a.teamTokens[index][key] = value
			}
			return apiResponse(request, http.StatusOK, a.teamTokens[index])
		case http.MethodDelete:
			a.teamTokens = append(a.teamTokens[:index], a.teamTokens[index+1:]...)
			return apiResponse(request, http.StatusOK, map[string]any{"message": "Team API token deleted."})
		}
	case request.Method == http.MethodGet && path == projectPath:
		return apiResponse(request, http.StatusOK, tokenPage(a.projectTokens))
	case request.Method == http.MethodPost && path == projectPath:
		body := requestJSON(request)
		a.creates["project"]++
		token := map[string]any{
			"id": fmt.Sprintf("project-token-%d", a.creates["project"]), "project_id": testProjectID, "name": body["name"],
			"short_token": body["short_token"], "created_via": "api", "allowed_ips": []any{},
			"last_used_at": nil, "created_at": "2026-12-01T00:00:00.000000Z",
		}
		a.projectTokens = append(a.projectTokens, token)
		secret := cloneMap(token)
		secret["token"] = fmt.Sprintf("lm_project_test_%d", a.creates["project"])
		return apiResponse(request, http.StatusCreated, map[string]any{"data": secret, "smtp": nil, "message": "Project API token created."})
	case request.Method == http.MethodDelete && strings.HasPrefix(path, projectPath+"/"):
		index := tokenIndex(a.projectTokens, strings.TrimPrefix(path, projectPath+"/"))
		if index < 0 {
			return apiResponse(request, http.StatusNotFound, map[string]any{"message": "Not found."})
		}
		a.projectTokens = append(a.projectTokens[:index], a.projectTokens[index+1:]...)
		return apiResponse(request, http.StatusOK, map[string]any{"message": "Project API token deleted."})
	}
	return apiResponse(request, http.StatusNotFound, map[string]any{"message": fmt.Sprintf("No acceptance fixture for %s %s", request.Method, path)})
}

func (a *tokenAcceptanceAPI) expectTokenUpdate(body map[string]any) {
	a.t.Helper()
	if len(body) == 0 {
		a.t.Error("update request without changes")
	}
	if _, ok := body["expires_at"]; ok {
		a.t.Error("update request must not send expires_at")
	}
}

func tokenPage(tokens []map[string]any) map[string]any {
	data := make([]any, 0, len(tokens))
	for _, token := range tokens {
		data = append(data, token)
	}
	return map[string]any{"data": data, "path": nil, "per_page": 30, "next_cursor": nil, "next_page_url": nil, "prev_cursor": nil, "prev_page_url": nil}
}

func tokenIndex(tokens []map[string]any, id string) int {
	for index, token := range tokens {
		if token["id"] == id {
			return index
		}
	}
	return -1
}

func (a *tokenAcceptanceAPI) deleteProjectTokens() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.projectTokens = a.projectTokens[:1]
}

func (a *tokenAcceptanceAPI) onlyOriginalTokenRemains() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.teamTokens) == 0 && len(a.projectTokens) == 1 && a.projectTokens[0]["id"] == "original"
}

func (a *tokenAcceptanceAPI) counts() (int, int, int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.creates["team"], a.creates["project"], a.updates
}

func tokenAcceptanceProviderFactories(api *tokenAcceptanceAPI) map[string]func() (tfprotov6.ProviderServer, error) {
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

func TestAccAPITokens(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1 to run acceptance tests")
	}

	api := newTokenAcceptanceAPI(t)
	expectCounts := func(team, project, updates int) func() {
		return func() {
			gotTeam, gotProject, gotUpdates := api.counts()
			if gotTeam != team || gotProject != project || gotUpdates != updates {
				t.Errorf("creates = %d team, %d project, updates = %d; want %d, %d, %d", gotTeam, gotProject, gotUpdates, team, project, updates)
			}
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: tokenAcceptanceProviderFactories(api),
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		CheckDestroy: func(*terraform.State) error {
			if !api.onlyOriginalTokenRemains() {
				return fmt.Errorf("acceptance tokens remain")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: tokenAcceptanceConfig("CI", `["read:projects"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_team_api_token.test", "id", "team-token-1"),
					resource.TestCheckResourceAttr("lettermint_team_api_token.test", "token", "lm_team_test_1"),
					resource.TestCheckResourceAttr("lettermint_team_api_token.test", "expires_at", "2027-01-01T00:00:00Z"),
					resource.TestCheckResourceAttr("lettermint_team_api_token.test", "created_via", "api"),
					resource.TestCheckResourceAttr("lettermint_project_api_token.test", "token", "lm_project_test_1"),
					resource.TestCheckResourceAttr("lettermint_project_api_token.test", "short_token", "false"),
				),
			},
			{
				// The data sources read after both tokens exist.
				Config: tokenAcceptanceConfig("CI", `["read:projects"]`) + tokenDataSourceConfig,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.lettermint_team_api_tokens.all", "tokens.#", "1"),
					resource.TestCheckNoResourceAttr("data.lettermint_team_api_tokens.all", "tokens.0.token"),
					resource.TestCheckResourceAttr("data.lettermint_project_api_tokens.all", "tokens.#", "2"),
					resource.TestCheckResourceAttr("data.lettermint_project_api_tokens.all", "tokens.0.id", "original"),
				),
			},
			{
				// A name or abilities change updates the token in place.
				PreConfig: expectCounts(1, 1, 0),
				Config:    tokenAcceptanceConfig("Deploy", `["read:projects", "write:projects"]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("lettermint_team_api_token.test", plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction("lettermint_project_api_token.test", plancheck.ResourceActionNoop),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_team_api_token.test", "id", "team-token-1"),
					resource.TestCheckResourceAttr("lettermint_team_api_token.test", "token", "lm_team_test_1"),
					resource.TestCheckResourceAttr("lettermint_team_api_token.test", "abilities.#", "2"),
				),
			},
			{
				// A token deleted outside Terraform is created again.
				PreConfig:          func() { expectCounts(1, 1, 1)(); api.deleteProjectTokens() },
				Config:             tokenAcceptanceConfig("Deploy", `["read:projects", "write:projects"]`),
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: tokenAcceptanceConfig("Deploy", `["read:projects", "write:projects"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_project_api_token.test", "id", "project-token-2"),
					resource.TestCheckResourceAttr("lettermint_project_api_token.test", "token", "lm_project_test_2"),
				),
			},
			{
				ResourceName:            "lettermint_project_api_token.test",
				ImportState:             true,
				ImportStateId:           testProjectID + "/project-token-2",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"token"},
			},
			{
				// The import stores the API spelling of expires_at.
				// TestAccTeamAPITokenImportBlock covers the plan after it.
				ResourceName:            "lettermint_team_api_token.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"token", "expires_at"},
			},
			{
				PreConfig: expectCounts(1, 2, 1),
				Config:    tokenAcceptanceConfig("Deploy", `["read:projects", "write:projects"]`),
				PlanOnly:  true,
			},
		},
	})
}

// TestAccTeamAPITokenImportBlock imports a token whose expiry the API spells
// in another RFC 3339 form than the configuration.
func TestAccTeamAPITokenImportBlock(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1 to run acceptance tests")
	}

	api := newTokenAcceptanceAPI(t)
	api.teamTokens = []map[string]any{{
		"id": "existing", "name": "Deploy", "abilities": []any{"read:projects", "write:projects"},
		"allowed_ips": []any{}, "created_via": "dashboard", "expires_at": "2027-01-01T00:00:00.000000Z",
		"last_used_at": nil, "created_at": "2026-12-01T00:00:00.000000Z",
	}}
	config := `
provider "lettermint" {
  team_token = "test-token"
}

import {
  to = lettermint_team_api_token.test
  id = "existing"
}

resource "lettermint_team_api_token" "test" {
  name       = "Deploy"
  abilities  = ["write:projects", "read:projects"]
  expires_at = "2027-01-01T00:00:00Z"
}
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: tokenAcceptanceProviderFactories(api),
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{
			{
				// The plan updates the stored spelling in place. It does not
				// replace the token, and the provider sends no request.
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("lettermint_team_api_token.test", plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_team_api_token.test", "id", "existing"),
					resource.TestCheckResourceAttr("lettermint_team_api_token.test", "expires_at", "2027-01-01T00:00:00Z"),
					resource.TestCheckNoResourceAttr("lettermint_team_api_token.test", "token"),
					func(*terraform.State) error {
						if team, project, updates := api.counts(); team != 0 || project != 0 || updates != 0 {
							return fmt.Errorf("creates = %d team, %d project, updates = %d; want none", team, project, updates)
						}
						return nil
					},
				),
			},
		},
	})
}

const tokenDataSourceConfig = `

data "lettermint_team_api_tokens" "all" {
  depends_on = [lettermint_team_api_token.test]
}

data "lettermint_project_api_tokens" "all" {
  project_id = lettermint_project_api_token.test.project_id
  depends_on = [lettermint_project_api_token.test]
}
`

func tokenAcceptanceConfig(name, abilities string) string {
	return fmt.Sprintf(`
provider "lettermint" {
  team_token = "test-token"
}

resource "lettermint_team_api_token" "test" {
  name       = %q
  abilities  = %s
  expires_at = "2027-01-01T00:00:00Z"
}

resource "lettermint_project_api_token" "test" {
  project_id = %q
  name       = "Mailer"
}
`, name, abilities, testProjectID)
}
