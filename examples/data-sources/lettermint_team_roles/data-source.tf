data "lettermint_team_roles" "all" {}

locals {
  member_role_id = one([
    for role in data.lettermint_team_roles.all.roles : role.id if role.system_key == "member"
  ])
  custom_role_names = [
    for role in data.lettermint_team_roles.all.roles : role.name if role.system_key == null
  ]
}
