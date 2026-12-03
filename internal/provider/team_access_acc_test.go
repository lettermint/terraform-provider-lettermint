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
	testAccInviteID     = "00000000-0000-4000-8000-000000000210"
	testAccUserID       = "00000000-0000-4000-8000-000000000310"
)

// teamAccessAcceptanceAPI is a fake Team API for roles, invites, and members.
type teamAccessAcceptanceAPI struct {
	t           *testing.T
	mu          sync.Mutex
	role        map[string]any
	invite      map[string]any
	invitePosts int
	member      map[string]any
	memberPuts  int
	deletes     []string
}

func newTeamAccessAcceptanceAPI(t *testing.T) *teamAccessAcceptanceAPI {
	return &teamAccessAcceptanceAPI{t: t, member: map[string]any{
		"id": testAccUserID, "name": "Jane", "email": "jane@example.com",
		"role":           map[string]any{"id": testAccMemberRoleID, "name": "Member"},
		"project_access": map[string]any{"scope": "all", "projects": []any{}}, "joined_at": "2026-09-29T00:00:00Z",
	}}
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
	if request.URL.RawQuery != "" && !(request.Method == http.MethodDelete && path == "/v1/team/roles/"+testAccCustomRoleID) &&
		!(request.Method == http.MethodGet && path == "/v1/team/members" && request.URL.RawQuery == "filter%5Bproject_id%5D="+testProjectID) {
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

	case request.Method == http.MethodGet && path == "/v1/team/invites":
		invites := []any{}
		if a.invite != nil {
			invites = append(invites, a.invite)
		}
		return apiResponse(request, http.StatusOK, map[string]any{"data": invites, "path": nil, "per_page": 30, "next_cursor": nil, "next_page_url": nil, "prev_cursor": nil, "prev_page_url": nil})
	case request.Method == http.MethodPost && path == "/v1/team/invites":
		body := requestJSON(request)
		a.expectBody(body, map[string]any{"email": "jane@example.com", "role_id": testAccMemberRoleID, "project_access": map[string]any{"scope": "all"}})
		a.invitePosts++
		a.invite = map[string]any{
			"id": testAccInviteID, "email": body["email"], "role": map[string]any{"id": testAccMemberRoleID, "name": "Member"},
			"project_access": map[string]any{"scope": "all", "projects": []any{}}, "created_at": "2026-09-29T00:00:00Z",
		}
		return apiResponse(request, http.StatusCreated, a.invite)
	case request.Method == http.MethodGet && path == "/v1/team/invites/"+testAccInviteID:
		if a.invite == nil {
			return apiResponse(request, http.StatusNotFound, map[string]any{"message": "Not found."})
		}
		return apiResponse(request, http.StatusOK, a.invite)
	case request.Method == http.MethodDelete && path == "/v1/team/invites/"+testAccInviteID:
		a.deletes = append(a.deletes, "invite")
		a.invite = nil
		return apiResponse(request, http.StatusOK, map[string]any{"message": "Team invite revoked successfully."})

	case request.Method == http.MethodGet && path == "/v1/team/members":
		members := []any{}
		if a.member != nil {
			members = append(members, a.member)
		}
		return apiResponse(request, http.StatusOK, map[string]any{"data": members, "path": nil, "per_page": 30, "next_cursor": nil, "next_page_url": nil, "prev_cursor": nil, "prev_page_url": nil})
	case request.Method == http.MethodGet && path == "/v1/team/members/"+testAccUserID:
		if a.member == nil {
			return apiResponse(request, http.StatusNotFound, map[string]any{"message": "Not found."})
		}
		return apiResponse(request, http.StatusOK, a.member)
	case request.Method == http.MethodPut && path == "/v1/team/members/"+testAccUserID+"/assignment":
		if a.member == nil {
			return apiResponse(request, http.StatusNotFound, map[string]any{"message": "Not found."})
		}
		body := requestJSON(request)
		a.expectBody(body, map[string]any{"role_id": testAccMemberRoleID, "project_access": map[string]any{"scope": "selected", "project_ids": []any{testProjectID}}})
		a.memberPuts++
		a.member["role"] = map[string]any{"id": testAccMemberRoleID, "name": "Member"}
		a.member["project_access"] = map[string]any{"scope": "selected", "projects": []any{map[string]any{"id": testProjectID, "name": "Application"}}}
		return apiResponse(request, http.StatusOK, a.member)
	case request.Method == http.MethodDelete && path == "/v1/team/members/"+testAccUserID:
		a.deletes = append(a.deletes, "member")
		a.member = nil
		return apiResponse(request, http.StatusOK, map[string]any{"message": "Member removed."})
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

// acceptInvite removes the pending invite, as an accepted invitation does.
func (a *teamAccessAcceptanceAPI) acceptInvite() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.invite = nil
}

func (a *teamAccessAcceptanceAPI) assignmentUpdates() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.memberPuts
}

func (a *teamAccessAcceptanceAPI) invitationsSent() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.invitePosts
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
	return teamAccessAcceptanceProvider() + role
}

func teamAccessAcceptanceProvider() string {
	return strings.TrimSpace(`
provider "lettermint" {
  team_token = "test-token"
}

data "lettermint_team_roles" "all" {}

locals {
  member_role_id = one([for role in data.lettermint_team_roles.all.roles : role.id if role.system_key == "member"])
  owner_role_id  = one([for role in data.lettermint_team_roles.all.roles : role.id if role.system_key == "owner"])
}
`) + "\n"
}

func TestAccTeamInviteIsNotSentAgainAfterAcceptance(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1 to run acceptance tests")
	}

	api := newTeamAccessAcceptanceAPI(t)
	inviteConfig := func(roleID string) string {
		return teamAccessAcceptanceProvider() + `
resource "lettermint_team_invite" "test" {
  email         = "jane@example.com"
  role_id       = ` + roleID + `
  project_scope = "all"
}

data "lettermint_team_invites" "pending" {
  depends_on = [lettermint_team_invite.test]
}
`
	}
	oneInvitation := func(*terraform.State) error {
		if sent := api.invitationsSent(); sent != 1 {
			return fmt.Errorf("invitations sent = %d, want 1", sent)
		}
		return nil
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: teamAccessProviderFactories(api),
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		CheckDestroy: func(state *terraform.State) error {
			if deletes := api.deleteRequests(); len(deletes) != 0 {
				return fmt.Errorf("delete requests = %v, want none for an accepted invite", deletes)
			}
			return oneInvitation(state)
		},
		Steps: []resource.TestStep{
			{
				Config: inviteConfig("local.member_role_id"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_team_invite.test", "id", testAccInviteID),
					resource.TestCheckResourceAttr("lettermint_team_invite.test", "pending", "true"),
					resource.TestCheckResourceAttr("lettermint_team_invite.test", "role_name", "Member"),
					resource.TestCheckNoResourceAttr("lettermint_team_invite.test", "project_ids"),
					resource.TestCheckResourceAttr("data.lettermint_team_invites.pending", "invites.0.email", "jane@example.com"),
					oneInvitation,
				),
			},
			{
				ResourceName:      "lettermint_team_invite.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				PreConfig: api.acceptInvite,
				Config:    inviteConfig("local.member_role_id"),
				PlanOnly:  true,
			},
			{
				Config: inviteConfig("local.member_role_id"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_team_invite.test", "pending", "false"),
					resource.TestCheckResourceAttr("lettermint_team_invite.test", "email", "jane@example.com"),
					oneInvitation,
				),
			},
			{
				Config:      inviteConfig("local.owner_role_id"),
				ExpectError: regexp.MustCompile(`no longer pending`),
			},
		},
	})
}

func TestAccTeamMemberAssignment(t *testing.T) {
	if os.Getenv("TF_ACC") != "1" {
		t.Skip("set TF_ACC=1 to run acceptance tests")
	}

	api := newTeamAccessAcceptanceAPI(t)
	memberConfig := func(removeOnDestroy bool) string {
		remove := ""
		if removeOnDestroy {
			remove = "\n  remove_on_destroy = true"
		}
		return teamAccessAcceptanceProvider() + `
data "lettermint_team_members" "all" {}

resource "lettermint_team_member" "jane" {
  user_id       = one([for member in data.lettermint_team_members.all.members : member.id if member.email == "jane@example.com"])
  role_id       = local.member_role_id
  project_scope = "selected"
  project_ids   = ["` + testProjectID + `"]` + remove + `
}

data "lettermint_team_members" "project" {
  project_id = "` + testProjectID + `"
  depends_on = [lettermint_team_member.jane]
}
`
	}
	oneAssignment := func(*terraform.State) error {
		if updates := api.assignmentUpdates(); updates != 1 {
			return fmt.Errorf("assignment updates = %d, want 1", updates)
		}
		return nil
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: teamAccessProviderFactories(api),
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		CheckDestroy: func(state *terraform.State) error {
			if got, want := api.deleteRequests(), []string{"member"}; !reflect.DeepEqual(got, want) {
				return fmt.Errorf("delete requests = %v, want %v", got, want)
			}
			return oneAssignment(state)
		},
		Steps: []resource.TestStep{
			{
				Config: memberConfig(false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_team_member.jane", "id", testAccUserID),
					resource.TestCheckResourceAttr("lettermint_team_member.jane", "role_name", "Member"),
					resource.TestCheckResourceAttr("lettermint_team_member.jane", "email", "jane@example.com"),
					resource.TestCheckResourceAttr("lettermint_team_member.jane", "remove_on_destroy", "false"),
					resource.TestCheckResourceAttr("data.lettermint_team_members.project", "members.0.projects.0.name", "Application"),
					oneAssignment,
				),
			},
			{
				ResourceName:                         "lettermint_team_member.jane",
				ImportState:                          true,
				ImportStateId:                        testAccUserID,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "user_id",
			},
			{
				Config: memberConfig(true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("lettermint_team_member.jane", "remove_on_destroy", "true"),
					oneAssignment,
				),
			},
		},
	})
}
