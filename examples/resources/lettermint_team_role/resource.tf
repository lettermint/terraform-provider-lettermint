data "lettermint_team_roles" "all" {}

resource "lettermint_team_role" "deployers" {
  name        = "Deployers"
  description = "Change routes and webhooks in assigned projects."
  permissions = [
    "projects:read",
    "routes:read",
    "routes:manage",
    "webhooks:read",
    "webhooks:manage",
  ]

  # Members and invites that still hold this role move to the built-in
  # member role when Terraform destroys it.
  replacement_role_id = one([
    for role in data.lettermint_team_roles.all.roles : role.id if role.system_key == "member"
  ])
}
