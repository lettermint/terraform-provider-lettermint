---
page_title: "Custom tracking domain setup"
description: |-
  Set a custom tracking domain for a Lettermint project, configure its CNAME record, and verify the record.
---

# Custom tracking domain setup

Open and click tracking links use the Lettermint tracking domain by default. A custom tracking domain lets them use a subdomain that you control, such as `track.example.com`. Custom tracking domains require a plan that includes them.

## 1. Set the domain

Create a `lettermint_project_tracking_domain` resource. The computed `cname_target` is the host name that the domain must point to.

```terraform
resource "lettermint_project_tracking_domain" "application" {
  project_id = lettermint_project.application.id
  domain     = "track.example.com"
}
```

## 2. Create the CNAME record

Create a CNAME record with your selected DNS provider:

- Name: `lettermint_project_tracking_domain.application.domain`
- Target: `lettermint_project_tracking_domain.application.cname_target`

Both values are known after Lettermint saves the domain. Terraform can create the DNS record in the same apply.

## 3. Verify the record

Lettermint checks the record in the background and checks verified domains again every day. To check it now, declare the `lettermint_verify_project_tracking_domain` action:

```terraform
action "lettermint_verify_project_tracking_domain" "application" {
  config {
    project_id = lettermint_project_tracking_domain.application.project_id
  }
}
```

Invoke the action after the DNS change propagates:

```shell
terraform apply -invoke=action.lettermint_verify_project_tracking_domain.application
```

You can also add an `action_trigger` with `events = [after_create]` to the lifecycle of your DNS record resource. Terraform then invokes the action after it creates the record.

The action fails when the CNAME record is missing, points to another target, or the DNS lookup failed. The error shows the expected and the found CNAME target. When the DNS lookup failed, invoke the action again later.

Terraform actions require Terraform 1.14 or later.

## 4. Check the status

Tracking links keep using the Lettermint tracking domain until the domain is verified. After the next refresh, `verified` and `active` show the result. `active` is false when the domain is not verified or the plan does not include custom tracking domains.

The `lettermint_project` data source also returns the `tracking_domain` of a project.

## Change or remove the domain

A change to `domain` updates the resource in place. The new domain needs its own CNAME record and verification. When you destroy the resource, tracking links use the Lettermint tracking domain again.
