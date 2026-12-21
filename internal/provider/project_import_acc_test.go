package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

func TestAccProjectImportPlan(t *testing.T) {
	api := newAcceptanceAPI(t)
	api.project = map[string]any{
		"id": testProjectID, "name": "Existing", "smtp_enabled": true,
		"redact_email_content": false, "default_route_id": testRouteID, "delivery_mode": "live",
		"created_at": "2026-09-29T00:00:00Z", "updated_at": "2026-09-29T00:00:00Z",
	}

	step := func(name, extra string, action plancheck.ResourceActionType) resource.TestStep {
		return resource.TestStep{
			Config: fmt.Sprintf(`
provider "lettermint" {
  team_token = "test-token"
}
import {
  to = lettermint_project.test
  id = %q
}
resource "lettermint_project" "test" {
  name         = %q
  smtp_enabled = true
  %s
}
`, testProjectID, name, extra),
			PlanOnly:           true,
			ExpectNonEmptyPlan: action != plancheck.ResourceActionNoop,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PostApplyPreRefresh: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("lettermint_project.test", action),
				},
			},
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acceptanceProviderFactories(api),
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{
			step("Existing", "", plancheck.ResourceActionNoop),
			step("Renamed", "", plancheck.ResourceActionUpdate),
			step("Existing", `initial_routes = "broadcast"`, plancheck.ResourceActionReplace),
			step("Existing", "short_token = true", plancheck.ResourceActionReplace),
		},
	})
}

func TestAccProjectCreatePlan(t *testing.T) {
	step := func(extra, routes string, short bool) resource.TestStep {
		return resource.TestStep{
			Config: fmt.Sprintf(`
provider "lettermint" {
  team_token = "test-token"
}
resource "lettermint_project" "test" {
  name = "New"
  %s
}
`, extra),
			PlanOnly:           true,
			ExpectNonEmptyPlan: true,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PostApplyPreRefresh: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("lettermint_project.test", plancheck.ResourceActionCreate),
					plancheck.ExpectKnownValue("lettermint_project.test", tfjsonpath.New("initial_routes"), knownvalue.StringExact(routes)),
					plancheck.ExpectKnownValue("lettermint_project.test", tfjsonpath.New("short_token"), knownvalue.Bool(short)),
				},
			},
		}
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: acceptanceProviderFactories(newAcceptanceAPI(t)),
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{
			tfversion.SkipBelow(tfversion.Version1_14_0),
		},
		Steps: []resource.TestStep{
			step("", "both", false),
			step("initial_routes = \"transactional\"\n  short_token = true", "transactional", true),
		},
	})
}
