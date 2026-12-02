data "lettermint_team_invites" "pending" {}

output "pending_invite_emails" {
  value = [for invite in data.lettermint_team_invites.pending.invites : invite.email]
}
