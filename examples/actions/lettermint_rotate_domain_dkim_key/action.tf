action "lettermint_rotate_domain_dkim_key" "example" {
  config {
    domain_id = lettermint_domain.example.id
  }
}
