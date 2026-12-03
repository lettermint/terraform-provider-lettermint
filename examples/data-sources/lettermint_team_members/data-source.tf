data "lettermint_team_members" "application" {
  project_id = "00000000-0000-4000-8000-000000000000"
}

output "application_member_emails" {
  value = [for member in data.lettermint_team_members.application.members : member.email]
}
