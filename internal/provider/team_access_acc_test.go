package provider

import (
	"fmt"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/lettermint/lettermint-go/v3"
)

const (
	testAccOwnerRoleID  = "00000000-0000-4000-8000-000000000110"
	testAccMemberRoleID = "00000000-0000-4000-8000-000000000111"
	testAccCustomRoleID = "00000000-0000-4000-8000-000000000112"
)

// teamAccessAcceptanceAPI is a fake Team API for roles, invites, and members.
type teamAccessAcceptanceAPI struct {
	t       *testing.T
	mu      sync.Mutex
	role    map[string]any
	deletes []string
}

func newTeamAccessAcceptanceAPI(t *testing.T) *teamAccessAcceptanceAPI {
	return &teamAccessAcceptanceAPI{t: t}
}

func (a *teamAccessAcceptanceAPI) builtInRoles() []any {
	return []any{
		map[string]any{"id": testAccOwnerRoleID, "name": "Owner", "description": nil, "system_key": "owner", "permissions": []any{"team:manage"}, "assignable": false},
		map[string]any{"id": testAccMemberRoleID, "name": "Member", "description": nil, "system_key": "member", "permissions": []any{"projects:read"}, "assignable": true},
	}
}

func (a *teamAccessAcceptanceAPI) RoundTrip(request *http.Request) (*http.Response, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if request.Header.Get("Authorization") != "Bearer test-token" {
		return apiResponse(request, http.StatusUnauthorized, map[string]any{"message": "Unauthorized."})
	}
	path := request.URL.EscapedPath()
	if request.URL.RawQuery != "" && !(request.Method == http.MethodDelete && path == "/v1/team/roles/"+testAccCustomRoleID) {
		a.t.Errorf("unexpected query for %s %s: %s", request.Method, path, request.URL.RawQuery)
	}
	switch {
	case request.Method == http.MethodGet && path == "/v1/team/roles":
		roles := a.builtInRoles()
		if a.role != nil {
			roles = append(roles, a.role)
		}
		return apiResponse(request, http.StatusOK, map[string]any{"data": roles})
	case request.Method == http.MethodGet && path == "/v1/team/roles/"+testAccMemberRoleID:
		return apiResponse(request, http.StatusOK, a.builtInRoles()[1])
	case request.Method == http.MethodPost && path == "/v1/team/roles":
		body := requestJSON(request)
		a.expectBody(body, map[string]any{"name": "Deployers", "permissions": []any{"projects:read", "routes:read"}})
		a.role = map[string]any{"id": testAccCustomRoleID, "name": body["name"], "description": nil, "system_key": nil, "permissions": body["permissions"], "assignable": true}
		return apiResponse(request, http.StatusCreated, a.role)
	case request.Method == http.MethodGet && path == "/v1/team/roles/"+testAccCustomRoleID:
		if a.role == nil {
			return apiResponse(request, http.StatusNotFound, map[string]any{"message": "Not found."})
		}
		return apiResponse(request, http.StatusOK, a.role)
	case request.Method == http.MethodPut && path == "/v1/team/roles/"+testAccCustomRoleID:
		if a.role == nil {
			return apiResponse(request, http.StatusNotFound, map[string]any{"message": "Not found."})
		}
		body := requestJSON(request)
		a.expectBody(body, map[string]any{"name": "Deployers", "description": "Ship changes", "permissions": []any{"projects:read", "routes:manage", "routes:read"}})
		for key, value := range body {
			a.role[key] = value
		}
		return apiResponse(request, http.StatusOK, a.role)
	case request.Method == http.MethodDelete && path == "/v1/team/roles/"+testAccCustomRoleID:
		a.deletes = append(a.deletes, "role?"+request.URL.RawQuery)
		a.role = nil
		return apiResponse(request, http.StatusOK, map[string]any{"message": "Role deleted."})
	default:
		return apiResponse(request, http.StatusNotFound, map[string]any{"message": fmt.Sprintf("No acceptance fixture for %s %s", request.Method, path)})
	}
}

// expectBody compares a request body. It sorts permission lists, because the
// provider sends a set.
func (a *teamAccessAcceptanceAPI) expectBody(actual, expected map[string]any) {
	a.t.Helper()
	if permissions, ok := actual["permissions"].([]any); ok {
		sorted := slices.Clone(permissions)
		slices.SortFunc(sorted, func(left, right any) int { return strings.Compare(left.(string), right.(string)) })
		actual["permissions"] = sorted
	}
	if !reflect.DeepEqual(actual, expected) {
		a.t.Errorf("request body = %#v, want %#v", actual, expected)
	}
}

func (a *teamAccessAcceptanceAPI) empty() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.role == nil
}

func (a *teamAccessAcceptanceAPI) deleteRequests() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.deletes)
}

func teamAccessProviderFactories(transport http.RoundTripper) map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"lettermint": providerserver.NewProtocol6WithError(&lettermintProvider{
			version: "test",
			clientFactory: func(config clientConfig) (*lettermint.Client, error) {
				return lettermint.New(
					lettermint.WithTeamToken(config.Token),
					lettermint.WithBaseURL("https://api.example.test/v1"),
					lettermint.WithHTTPClient(&http.Client{Transport: transport}),
				)
			},
		}),
	}
}

func TestAccTeamAccess(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1 to run acceptance tests")
	}

	api := newTeamAccessAcceptanceAPI(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: teamAccessProviderFactories(api),
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		CheckDestroy: func(*terraform.State) error {
			if !api.empty() {
				return fmt.Errorf("team access resources remain")
			}
			if got, want := api.deleteRequests(), []string{"role?replacement_role_id=" + testAccMemberRoleID}; !reflect.DeepEqual(got, want) {
				return fmt.Errorf("delete requests = %v, want %v", got, want)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: teamAccessAcceptanceConfig(false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_team_role.test", "id", testAccCustomRoleID),
					resource.TestCheckResourceAttr("lettermint_team_role.test", "assignable", "true"),
					resource.TestCheckResourceAttr("lettermint_team_role.test", "replacement_role_id", testAccMemberRoleID),
				),
			},
			{
				Config: teamAccessAcceptanceConfig(true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_team_role.test", "description", "Ship changes"),
					resource.TestCheckResourceAttr("lettermint_team_role.test", "permissions.#", "3"),
				),
			},
			{
				ResourceName:            "lettermint_team_role.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"replacement_role_id"},
			},
			{
				ResourceName:  "lettermint_team_role.built_in",
				Config:        teamAccessAcceptanceConfig(true) + "\nresource \"lettermint_team_role\" \"built_in\" {\n  name        = \"Member\"\n  permissions = [\"projects:read\"]\n}\n",
				ImportState:   true,
				ImportStateId: testAccMemberRoleID,
				ExpectError:   regexp.MustCompile(`custom roles only`),
			},
		},
	})
}

func teamAccessAcceptanceConfig(updated bool) string {
	role := `
resource "lettermint_team_role" "test" {
  name                = "Deployers"
  permissions         = ["routes:read", "projects:read"]
  replacement_role_id = local.member_role_id
}
`
	if updated {
		role = `
resource "lettermint_team_role" "test" {
  name                = "Deployers"
  description         = "Ship changes"
  permissions         = ["routes:read", "routes:manage", "projects:read"]
  replacement_role_id = local.member_role_id
}
`
	}
	return strings.TrimSpace(`
provider "lettermint" {
  team_token = "test-token"
}

data "lettermint_team_roles" "all" {}

locals {
  member_role_id = one([for role in data.lettermint_team_roles.all.roles : role.id if role.system_key == "member"])
}
` + role)
}
