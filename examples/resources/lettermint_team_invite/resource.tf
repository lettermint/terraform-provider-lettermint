data "lettermint_team_roles" "all" {}

resource "lettermint_team_invite" "jane" {
  email = "jane@example.com"
  role_id = one([
    for role in data.lettermint_team_roles.all.roles : role.id if role.system_key == "member"
  ])
  project_scope = "selected"
  project_ids   = [lettermint_project.application.id]
}
