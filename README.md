# Lettermint Terraform Provider

[![Terraform Registry](https://img.shields.io/badge/Terraform%20Registry-lettermint%2Flettermint-7B42BC?logo=terraform&logoColor=white&style=flat-square)](https://registry.terraform.io/providers/lettermint/lettermint/latest)
[![GitHub Tests](https://img.shields.io/github/actions/workflow/status/lettermint/terraform-provider-lettermint/ci.yml?branch=main&label=tests&style=flat-square)](https://github.com/lettermint/terraform-provider-lettermint/actions/workflows/ci.yml)
[![GitHub Release](https://img.shields.io/github/v/release/lettermint/terraform-provider-lettermint?include_prereleases&style=flat-square)](https://github.com/lettermint/terraform-provider-lettermint/releases)
[![License](https://img.shields.io/github/license/lettermint/terraform-provider-lettermint?style=flat-square)](LICENSE)
[![Join our Discord server](https://img.shields.io/discord/1305510095588819035?logo=discord&logoColor=eee&label=Discord&labelColor=464ce5&color=0D0E28&cacheSeconds=43200)](https://lettermint.co/r/discord)

The official Terraform provider for [Lettermint](https://lettermint.co).

## Requirements

- Terraform 1.14 or later
- A Lettermint team token
- Go 1.25 or later for development

## Installation

Add the provider to your Terraform configuration:

```hcl
terraform {
  required_version = ">= 1.14.0"

  required_providers {
    lettermint = {
      source = "lettermint/lettermint"
    }
  }
}
```

Run `terraform init` to install the provider from the Terraform Registry.

## Usage

Set the team token in the environment:

```shell
export LETTERMINT_TEAM_TOKEN="your-team-token"
```

The provider also accepts `team_token` in its configuration. Terraform marks this value as sensitive.

When the API answers with `429 Too Many Requests`, the provider waits for the `Retry-After` duration and retries the request, up to 8 times by default. Set `max_retries` or `LETTERMINT_MAX_RETRIES` to change this. See [Rate Limits](docs/index.md#rate-limits).

```hcl
provider "lettermint" {}

resource "lettermint_project" "application" {
  name                 = "Application"
  smtp_enabled         = true
  initial_routes       = "both"
  short_token          = false
  redact_email_content = true
}

resource "lettermint_domain" "example" {
  domain = "example.com"
}
```

The project `api_token`, the webhook `secret`, and the `token` of `lettermint_team_api_token` and `lettermint_project_api_token` are sensitive values that the API returns only during creation. Store them securely. An import cannot recover them.

## Resources

- [`lettermint_project`](docs/resources/project.md) manages a project.
- [`lettermint_domain`](docs/resources/domain.md) manages a sending domain.
- [`lettermint_route`](docs/resources/route.md) manages a route and its inbound settings.
- [`lettermint_webhook`](docs/resources/webhook.md) manages a route-scoped webhook.
- [`lettermint_route_inbound_rule`](docs/resources/route_inbound_rule.md) manages an inbound rule of an inbound route.
- [`lettermint_project_tracking_domain`](docs/resources/project_tracking_domain.md) manages the custom tracking domain of a project. See the [tracking domain guide](docs/guides/tracking-domain.md).
- [`lettermint_team_role`](docs/resources/team_role.md) manages a custom team role.
- [`lettermint_team_invite`](docs/resources/team_invite.md) invites a person to the team and never sends the invitation again on its own.
- [`lettermint_team_member`](docs/resources/team_member.md) manages the role and project access of an existing team member. By default, destroy does not remove the person from the team.
- [`lettermint_team_api_token`](docs/resources/team_api_token.md) manages a Team API token.
- [`lettermint_project_api_token`](docs/resources/project_api_token.md) manages an additional Project API token.

## Data Sources

- [`lettermint_team`](docs/data-sources/team.md) reads the current team.
- [`lettermint_project`](docs/data-sources/project.md) and [`lettermint_projects`](docs/data-sources/projects.md) read projects.
- [`lettermint_domain`](docs/data-sources/domain.md) and [`lettermint_domains`](docs/data-sources/domains.md) read domains.
- [`lettermint_route`](docs/data-sources/route.md) and [`lettermint_routes`](docs/data-sources/routes.md) read routes.
- [`lettermint_webhook`](docs/data-sources/webhook.md) and [`lettermint_webhooks`](docs/data-sources/webhooks.md) read route-scoped webhooks.
- [`lettermint_route_inbound_rules`](docs/data-sources/route_inbound_rules.md) reads the inbound rules of an inbound route.
- [`lettermint_team_roles`](docs/data-sources/team_roles.md) reads the built-in and custom team roles.
- [`lettermint_team_invites`](docs/data-sources/team_invites.md) reads the pending team invites.
- [`lettermint_team_members`](docs/data-sources/team_members.md) reads the team members with their role and project access.
- [`lettermint_team_api_tokens`](docs/data-sources/team_api_tokens.md) and [`lettermint_project_api_tokens`](docs/data-sources/project_api_tokens.md) list API tokens without their values.

## Actions

- [`lettermint_verify_domain_dns`](docs/actions/verify_domain_dns.md) verifies all DNS records for a domain.
- [`lettermint_verify_domain_dns_record`](docs/actions/verify_domain_dns_record.md) verifies one DNS record.
- [`lettermint_verify_route_inbound_domain`](docs/actions/verify_route_inbound_domain.md) verifies a route inbound domain.
- [`lettermint_verify_project_tracking_domain`](docs/actions/verify_project_tracking_domain.md) verifies the CNAME record of a project tracking domain.
- [`lettermint_start_domain_dkim_upgrade`](docs/actions/start_domain_dkim_upgrade.md) starts the managed DKIM upgrade of a `legacy_txt` domain.
- [`lettermint_activate_domain_dkim_upgrade`](docs/actions/activate_domain_dkim_upgrade.md) activates a managed DKIM upgrade.
- [`lettermint_cancel_domain_dkim_upgrade`](docs/actions/cancel_domain_dkim_upgrade.md) cancels a managed DKIM upgrade.
- [`lettermint_rotate_domain_dkim_key`](docs/actions/rotate_domain_dkim_key.md) rotates a managed DKIM key.

Terraform actions require Terraform 1.14 or later.

## Domain DNS Records

The domain create response can contain computed `dns_records`. Use these records to configure your DNS provider. Then invoke `lettermint_verify_domain_dns` or `lettermint_verify_domain_dns_record`.

Terraform does not know the DNS record collection keys before Lettermint creates the domain. A DNS provider resource that uses these keys can require a second apply.

A later domain read can omit the optional DNS record relationship. The provider keeps the records that are already in state. It clears the records only when the API returns an empty array.

This provider does not recover DNS records on import. See the [domain DNS guide](docs/guides/domain-dns.md) for the complete flow.

The computed `dkim_transition` attribute shows a DKIM upgrade or key rotation in progress, also one that started outside Terraform. A domain read does not add the DKIM CNAME records of an upgrade to `dns_records`. See [DKIM upgrade and key rotation](docs/guides/domain-dns.md#dkim-upgrade-and-key-rotation).

## Provider Scope

This provider uses the Lettermint Go SDK v3 (`github.com/lettermint/lettermint-go/v3`). It creates one SDK client with the team token and does not use a second HTTP client. The client's HTTP transport retries requests that the API rejects with HTTP 429.

This provider supports webhook Basic Auth through write-only credentials. Projects support live and sandbox delivery. The provider does not include webhook delivery mode filters, expanded webhook scopes, relationship reads, sending, messages, statistics, suppressions, webhook deliveries, token or secret rotation, webhook tests, or team role duplication. These are provider exclusions, not limits of the current Go SDK. See [`contracts/coverage.json`](contracts/coverage.json) for the complete operation and field classification.

The `lettermint_webhooks` data source follows the documented `cursor` parameter of the webhook list API and returns the webhooks of every page.

## Development

<details>
<summary>Tests, generation, and contract checks</summary>

Install Go 1.25 or later, and run:

```shell
go generate ./...
go test -race ./...
go vet ./...
goreleaser release --snapshot --clean --skip=sign
```

Source OpenAPI specifications stay in the API repository. Do not copy them into this repository. The coverage report stores only source names, hashes, and classifications. See [CONTRIBUTING.md](CONTRIBUTING.md) for external contract checks.

</details>

## Changelog

See [CHANGELOG.md](CHANGELOG.md) for release changes.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for contribution instructions.

## Security

See [SECURITY.md](SECURITY.md) to report a security issue privately.

## Support

For help, join the [Lettermint Discord server](https://lettermint.co/r/discord).

## Credits

- [Bjarn Bronsveld](https://github.com/bjarn)

## License

The MIT License (MIT). See [LICENSE](LICENSE) for details.
