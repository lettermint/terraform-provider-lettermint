resource "lettermint_project" "application" {
  name = "Application"
}

resource "lettermint_project_tracking_domain" "application" {
  project_id = lettermint_project.application.id
  domain     = "track.example.com"
}

# Create this CNAME record with your DNS provider.
output "tracking_domain_cname" {
  value = {
    name   = lettermint_project_tracking_domain.application.domain
    target = lettermint_project_tracking_domain.application.cname_target
  }
}
