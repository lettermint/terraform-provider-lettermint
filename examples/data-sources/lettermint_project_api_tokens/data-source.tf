data "lettermint_project_api_tokens" "application" {
  project_id = "00000000-0000-4000-8000-000000000000"
  sort       = ["-created_at"]
}
