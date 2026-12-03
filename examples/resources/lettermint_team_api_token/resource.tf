resource "lettermint_team_api_token" "ci" {
  name       = "CI"
  abilities  = ["read:projects", "write:projects"]
  expires_at = "2027-01-01T00:00:00Z"
}

output "ci_team_token" {
  value     = lettermint_team_api_token.ci.token
  sensitive = true
}
