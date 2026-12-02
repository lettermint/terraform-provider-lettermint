resource "lettermint_route" "inbound" {
  project_id                 = lettermint_project.application.id
  name                       = "Support"
  route_type                 = "inbound"
  inbound_domain             = "support.example.com"
  inbound_spam_threshold     = 5
  inbound_unmatched_action   = "spam_filter"
  inbound_quarantine_malware = true
  attachment_delivery        = "url"
}

# Use the computed MX hostname as the target of the MX record for the inbound domain.
output "inbound_mx_hostname" {
  value = lettermint_route.inbound.inbound_mx_hostname
}
