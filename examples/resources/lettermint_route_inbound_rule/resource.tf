# Checked first: allow known partners past the spam threshold.
resource "lettermint_route_inbound_rule" "partners" {
  route_id = lettermint_route.inbound.id
  action   = "allow"
  senders  = ["partner.example", "ceo@client.example"]
  position = 1
}

# Checked second: reject a domain and its subdomains.
resource "lettermint_route_inbound_rule" "blocked" {
  route_id = lettermint_route.inbound.id
  action   = "reject"
  senders  = ["spam.example"]
  position = 2

  depends_on = [lettermint_route_inbound_rule.partners]
}
