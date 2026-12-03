resource "lettermint_project_api_token" "mailer" {
  project_id = lettermint_project.application.id
  name       = "Production mailer"
}

output "mailer_token" {
  value     = lettermint_project_api_token.mailer.token
  sensitive = true
}
