---
page_title: "Domain DNS setup"
description: |-
  Create a Lettermint domain, configure its DNS records, and verify the records.
---

# Domain DNS setup

Create or import a `lettermint_domain` resource. The computed `dns_records` list contains the DNS records returned by Lettermint.

Use each returned record with your selected DNS provider. Use the record ID as a stable collection key when possible. Terraform does not know these keys before Lettermint creates the domain. A second apply can be necessary.

After DNS changes propagate, invoke one of these actions:

- `lettermint_verify_domain_dns` verifies all records for the domain.
- `lettermint_verify_domain_dns_record` verifies one record.

Terraform actions require Terraform 1.14 or later.

The domain read operation can omit the optional DNS record relationship. The provider keeps the records that are already in state. It clears them only when the API returns an empty array.

The domain resource requests `include=dnsRecords` on import and refresh. Existing imports pick up the records on the next refresh. This does not take ownership of records at your DNS provider. If you use `dns_records` to configure another provider, review the plan for changes to those resources before applying.

## DKIM upgrade and key rotation

The computed `dkim_transition` attribute of the `lettermint_domain` resource and data source shows the DKIM upgrade or key rotation that is in progress. It is null when there is none. It has these attributes:

- `type` is `legacy_upgrade` or `rotation`. A `legacy_upgrade` moves a `legacy_txt` domain to managed DKIM. A `rotation` replaces a managed DKIM key.
- `state` tells where the upgrade or rotation is:
  - `preparing`: Lettermint is publishing the new key.
  - `awaiting_dns`: add the DKIM CNAME records of the upgrade to your DNS.
  - `ready_to_activate`: both CNAME records are verified, so you can activate the upgrade.
  - `grace_period`: both keys are published. The change completes at `completes_after`.
  - `needs_attention`: the rotation is paused until a DKIM CNAME record verifies again.
- `completes_after` is when the grace period can end. It is null until the grace period starts.

Every refresh reads the current transition. This includes an upgrade or rotation that started outside Terraform, and a rotation that Lettermint starts on its schedule. The attribute is computed only, so a changed transition does not cause a planned change. The `lettermint_domains` data source does not have this attribute, because the domain list API does not return it.

The DKIM operations are Terraform actions. Each action takes only `domain_id`. Invoke an action from the command line when you need it, or trigger it from the lifecycle of another resource.

```terraform
resource "lettermint_domain" "example" {
  domain = "example.com"
}

action "lettermint_start_domain_dkim_upgrade" "example" {
  config {
    domain_id = lettermint_domain.example.id
  }
}

action "lettermint_activate_domain_dkim_upgrade" "example" {
  config {
    domain_id = lettermint_domain.example.id
  }
}

output "dkim_transition" {
  value = lettermint_domain.example.dkim_transition
}
```

### Upgrade a `legacy_txt` domain to managed DKIM

1. Start the upgrade of a domain whose `dkim_mode` is `legacy_txt`:

   ```shell
   terraform apply -invoke=action.lettermint_start_domain_dkim_upgrade.example
   ```

   Lettermint adds two DKIM CNAME records with the verification scope `migration`. The action shows each record, with its type, name, content, and ID, in its progress output. The current DKIM TXT record keeps signing until the upgrade completes. If you start the upgrade again, the action returns the upgrade that is already in progress. A domain that already uses managed DKIM does not change.
2. Add the two CNAME records to your DNS.
3. Run `terraform plan -refresh-only` until `dkim_transition.state` is `ready_to_activate`.
4. Activate the upgrade:

   ```shell
   terraform apply -invoke=action.lettermint_activate_domain_dkim_upgrade.example
   ```

   Lettermint checks both CNAME records again. Then it starts a grace period in which both keys are published. The API returns an error when the domain has no upgrade or when the upgrade is not ready. Activating again during the grace period, or after the upgrade completed, changes nothing.
5. After `completes_after`, `dkim_mode` changes to `managed_cname` and `dkim_transition` is null again. You can then remove the old DKIM TXT record from your DNS.

To stop an upgrade before its grace period, invoke `lettermint_cancel_domain_dkim_upgrade`. Lettermint removes the DKIM CNAME records of the upgrade, and the domain keeps its DKIM TXT record. You cannot cancel an upgrade after its grace period started. Without an upgrade in progress, the cancel action changes nothing, and it never cancels a key rotation.

### Rotate a managed DKIM key

Invoke `lettermint_rotate_domain_dkim_key` for a domain whose `dkim_mode` is `managed_cname`. The DKIM CNAME records stay the same, so you do not change DNS. Lettermint publishes the new key, then keeps both keys published during a grace period. Lettermint also rotates keys on a schedule, so you need this action only to replace a key early. If you invoke it again during a rotation, the action returns the rotation that is in progress.

### DNS records during a DKIM upgrade

DKIM actions report progress but cannot change the domain resource state directly. On the next refresh, `dns_records` reflects the records Lettermint returns, including migration CNAMEs during an upgrade.

Keep the legacy TXT record published until the upgrade completes. Review the DNS plan after an upgrade completes or is cancelled, as records that Lettermint no longer returns may be removed from dependent DNS resources.
