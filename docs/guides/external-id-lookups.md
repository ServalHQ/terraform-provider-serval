---
page_title: "External-ID lookups - Serval"
subcategory: ""
description: |-
  Resolve externally synced objects and link their roles without managing them.
---

# Link an externally synced group to a managed role

Use `serval_app_resource` to resolve an external object ID into a canonical
Serval resource ID. Then use `serval_app_resource_role` to resolve an exact
role name on that resource. The lookups are read-only: the integration continues
to own the synced resource and role. Both data sources also accept an existing
canonical `id` instead of selectors, and both routes return the full object,
including `owners`:

```hcl
data "serval_app_resource" "existing" {
  id = var.serval_resource_id
}

data "serval_app_resource_role" "existing" {
  id = var.serval_role_id
}
```

Configure either `id` or the complete selector pair: `app_instance_id` plus
`external_id` for a resource, or `resource_id` plus `name` for a role. Do not
combine `id` with any selector, including `resource_type`. Incomplete pairs and
empty strings are errors. Omitted selector attributes are computed from the full
GET response; they do not filter a selector lookup.

For example, after defining an `okta_group.aws_admin` resource with the Okta
provider, this configuration creates a separate role on an AWS-facing Serval
resource and links its provisioning to the synced group's Member role:

```hcl
data "serval_app_resource" "okta_group" {
  app_instance_id = var.serval_okta_app_instance_id
  external_id     = okta_group.aws_admin.id

  timeouts {
    read = "5m"
  }
}

data "serval_app_resource_role" "okta_member" {
  resource_id = data.serval_app_resource.okta_group.id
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
      linked_role_ids = [data.serval_app_resource_role.okta_member.id]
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

The timeout is optional and absence polling applies only to the selector route.
Without it, each selector lookup reads all result pages once and
reports absence immediately. A positive `read` duration enables bounded polling
only while there is no exact match. Existing objects return as soon as all pages
establish one match and the full GET completes. `5m` is an example budget, not a default or integration sync
SLA. The budget includes pagination, retries, polling, and the final GET. An ID
lookup or final GET failure does not start absence polling. Waiting does not trigger or speed up integration sync.

Selectors are exact and case-sensitive. Resource lookup by selectors includes the app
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
