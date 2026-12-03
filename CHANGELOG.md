# Changelog

## v1.4.0 - 2026-12-03

### What's Changed

* deps: bump lettermint-go to v3.4.0 and refresh the Team API spec by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/19
* feat(routes): expose the inbound MX hostname and inbound mail settings by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/20
* feat(routes): manage inbound rules by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/21
* feat(projects): manage the custom tracking domain by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/22
* feat(domains): upgrade and rotate DKIM keys with actions by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/23
* feat(team): manage custom team roles by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/24
* feat(team): manage team invites by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/25
* feat(team): manage team member assignments by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/26
* feat(tokens): manage Team and project API tokens by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/27

**Full Changelog**: https://github.com/lettermint/terraform-provider-lettermint/compare/v1.3.1...v1.4.0

## v1.3.1 - 2026-12-02

### What's Changed

* ci: bump stefanzweifel/changelog-updater-action from 1.12.0 to 1.13.3 by @dependabot[bot] in https://github.com/lettermint/terraform-provider-lettermint/pull/16
* ci: bump actions/setup-go from 7.0.0 to 7.1.0 by @dependabot[bot] in https://github.com/lettermint/terraform-provider-lettermint/pull/15
* deps: bump github.com/lettermint/lettermint-go/v3 from 3.1.0 to 3.3.0 by @dependabot[bot] in https://github.com/lettermint/terraform-provider-lettermint/pull/13

**Full Changelog**: https://github.com/lettermint/terraform-provider-lettermint/compare/v1.3.0...v1.4.0

## v1.2.0 - 2026-10-14

### What's Changed

* feat(provider): retry requests that hit the API rate limit by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/8

**Full Changelog**: https://github.com/lettermint/terraform-provider-lettermint/compare/v1.1.0...v1.2.0

## v1.1.0 - 2026-10-04

### What's Changed

* feat(webhooks): manage write-only Basic Auth credentials by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/5
* feat: build on the Lettermint Go SDK v3 by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/6

**Full Changelog**: https://github.com/lettermint/terraform-provider-lettermint/compare/v1.0.0...v1.1.0

## v1.0.0 - 2026-10-01

### What's Changed

* docs: align provider repository with SDKs by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/1
* chore(contracts): remove bundled specs and retain sandbox coverage by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/2
* chore(contracts): classify analytics and report forwarding by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/3
* chore(contract): refresh verified public specification hashes by @bjarn in https://github.com/lettermint/terraform-provider-lettermint/pull/4

### New Contributors

* @bjarn made their first contribution in https://github.com/lettermint/terraform-provider-lettermint/pull/1

**Full Changelog**: https://github.com/lettermint/terraform-provider-lettermint/compare/v0.1.0-rc1...v1.0.0

## v0.1.0-rc1 - 2026-09-29

## Unreleased

- Add the initial Lettermint Terraform provider.
