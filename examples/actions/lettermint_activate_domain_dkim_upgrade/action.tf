action "lettermint_activate_domain_dkim_upgrade" "example" {
  config {
    domain_id = lettermint_domain.example.id
  }
}
