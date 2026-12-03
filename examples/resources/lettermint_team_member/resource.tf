data "lettermint_team_members" "all" {}

resource "lettermint_team_member" "jane" {
  user_id = one([
    for member in data.lettermint_team_members.all.members : member.id if lower(member.email) == "jane@example.com"
  ])
  role_id       = lettermint_team_role.deployers.id
  project_scope = "selected"
  project_ids   = [lettermint_project.application.id]

  # Destroy removes the resource from state only. Set this to true and apply
  # before a destroy to remove Jane from the team.
  remove_on_destroy = false
}
