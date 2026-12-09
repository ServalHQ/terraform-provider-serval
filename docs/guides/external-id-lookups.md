---
page_title: "External-ID lookups - Serval"
subcategory: ""
description: |-
  Resolve externally synced objects and link their roles without managing them.
---

# Link an externally synced group to a managed role

Use `serval_app_resource_lookup` to resolve an external object ID into a canonical
Serval resource ID. Then use `serval_app_resource_role_lookup` to resolve an exact
role name on that resource. The lookups are read-only: the integration continues
to own the synced resource and role.

For example, after defining an `okta_group.aws_admin` resource with the Okta
provider, this configuration creates a separate role on an AWS-facing Serval
resource and links its provisioning to the synced group's Member role:

```hcl
data "serval_app_resource_lookup" "okta_group" {
  app_instance_id = var.serval_okta_app_instance_id
  external_id     = okta_group.aws_admin.id

  timeouts {
    read = "5m"
  }
}

data "serval_app_resource_role_lookup" "okta_member" {
  resource_id = data.serval_app_resource_lookup.okta_group.id
  name        = "Member"

  timeouts {
    read = "5m"
  }
}

resource "serval_app_resource_role" "aws_admin" {
  resource_id       = var.serval_aws_resource_id
  name              = "AccountAdminLimited"
  access_policy_id  = var.access_policy_id
  requests_enabled = true

  provisioning_method = {
    linked_roles = {
      linked_role_ids = [data.serval_app_resource_role_lookup.okta_member.id]
    }
  }
}
```

Supply the two Serval app/resource IDs and access policy ID for your workspace.
Do not import the synced group or Member role into managed Terraform resources.
Destroying this configuration removes the separately managed role; data sources
never delete the objects they read.

A newly created Okta group's ID is unknown during planning, so Terraform defers
the dependent lookup until apply. When inputs are already known, Terraform reads
the data sources during its normal refresh/plan. No explicit dependency or fixed
sleep is needed. Subsequent plans refresh the same canonical Serval IDs.

The timeout is optional. Without it, each lookup reads all result pages once and
reports absence immediately. A positive `read` duration enables bounded polling
only while there is no exact match. Existing objects return as soon as all pages
establish one match. `5m` is an example budget, not a default or integration sync
SLA. Waiting does not trigger or speed up integration sync.

Selectors are exact and case-sensitive. Resource lookup always includes the app
instance and external ID in the API request. If the same external ID exists under
multiple resource types in an app instance, supply `resource_type` with the exact
resource type returned by that integration. Without a disambiguating selector,
multiple matches are an error; a lookup never chooses the first match.

Role lookup reads the roles for the selected resource and requires the exact name
`Member` in this example. If the integration has not synced or configured that
role, the lookup reports absence or reaches its configured timeout. It never
creates the missing role. Check the integration's resource/role configuration
before increasing a timeout.

Permission failures, malformed responses, and ambiguity fail immediately instead
of being treated as eventual sync. Transient HTTP failures use the provider's
bounded transport retries; that retry policy is separate from absence polling.
