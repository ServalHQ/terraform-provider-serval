---
page_title: "External role references"
subcategory: ""
description: |-
  Link a managed role to an external group without waiting for scheduled ingestion.
---

# External role references

A managed `serval_app_resource_role` can link to an external group through
`provisioning_method.linked_roles.external_roles`. During create or update,
Serval fetches the specified group through an existing authorized connection,
verifies its assignment to the external application, and resolves the connector's
role before saving the managed role. For Okta groups, use `resource_type = "group"`
and `role_name = "Member"`.

The initial supported target is a native Okta `OKTA_GROUP` and its connector-defined
Member role using builtin provisioning. An existing Member role configured for
manual or custom-workflow provisioning is incompatible; this operation does not
replace that configuration. The application must be active and assigned to the
group. The source connection must belong to the same Serval workspace as the
managed destination role, and the API caller needs `SYNC_APP_INSTANCE` on that
connection in addition to permission to manage the destination role. A scoped API key needs both
`apps:write` and the explicit `apps:sync` scope for this write; existing
`apps:write` keys do not gain sync permission automatically. Normal provider
reads also require `apps:read`. Creating the example's approval, policy and
requester profile requires the corresponding `settings:read` and
`settings:write` scopes.

The source connection and external application are different identities:
`source_app_instance_id` is the existing Serval connection's ID;
`external_app_id` is the application's ID in Okta. The group and application
assignment must already exist when the role write runs. This operation does not
create Okta objects or assign groups to applications.

The [complete same-apply example](https://github.com/ServalHQ/terraform-provider-serval/tree/main/examples/scenarios/external-role-references)
creates an Okta OIDC application, group and assignment, then a Serval catalog app,
approval procedure, access policy, separate User role and requester audience.
The access profile and its grant determine which workspace members may request
the role; `requests_enabled` alone does not establish that audience. Choose
`requester_workspace_roles` for the intended employees, or adapt the profile's
matching criteria to existing groups or user attributes. This profile controls
request eligibility and does not automatically grant application access.
The example uses the app's automatically created `access` resource. Supply
provider credentials through the providers' environment configuration and an
existing authorized Serval Okta
connection; the example does not create connection credentials.

The upstream resource fields follow the Okta provider's
[OIDC app](https://registry.terraform.io/providers/okta/okta/latest/docs/resources/app_oauth),
[group](https://registry.terraform.io/providers/okta/okta/latest/docs/resources/group),
and [app-group assignment](https://registry.terraform.io/providers/okta/okta/latest/docs/resources/app_group_assignment)
interfaces. Adapt the application protocol and callback URL to the service being
configured. `external_service_instance_id` is the catalog service's own instance
key, not the Okta application ID.

```terraform
resource "serval_app_resource_role" "application_access" {
  resource_id      = var.catalog_app_access_resource_id
  name             = "Application access"
  access_policy_id = var.access_policy_id
  requests_enabled = true

  provisioning_method = {
    linked_roles = {
      external_roles = {
        roles = [{
          source_app_instance_id = var.serval_okta_connection_id
          external_app_id        = var.okta_app_id
          resource_type          = "group"
          external_id            = var.okta_group_id
          role_name              = "Member"
        }]
      }
    }
  }
}
```

When the same configuration creates the Okta objects, replace the external ID
variables with those resource attributes. Add an explicit `depends_on` reference
to the Okta application-group assignment resource: referencing the application
and group alone does not establish that the assignment has finished. Unknown
IDs remain unknown during planning and are resolved before the role is created.

`linked_role_ids` remains available for explicitly configured Serval role IDs
and can be combined with external references. Each external reference exposes
a computed `resolved_role_id`; its canonical ID is kept separate from the
configured `linked_role_ids`. External references are an unordered set, so
response ordering does not cause a plan change.

Terraform manages the configured external reference set. An empty
`external_roles = { roles = [] }`, or omitting `external_roles`, removes external
references when the linked-role configuration is written. Removing references
does not delete the source inventory. A linked role must retain a prerequisite;
keep a direct role/group link when clearing external references, or switch
provisioning methods. Import an existing managed role by its
canonical Serval ID and include its external references in the configuration.

Plan, refresh, and import read existing Serval state; they do not trigger targeted
ingestion. Create and update wait for the backend operation to finish. Missing
objects, missing assignments, unsupported roles, and authorization failures fail
the write. Each write revalidates the upstream objects and assignment. At most ten
external references are accepted, with a 50-second backend resolution budget;
this is not configurable polling or a synchronization SLA.
That budget includes waiting for a workflow worker. A cold or unavailable worker
can cause the write to time out before the upstream fetch begins.
The provider does not automatically retry mutation requests. A failed
write can leave successfully ingested source inventory, which a later apply can
reuse.

Background resource sync is optional and is not enabled by this operation. When
it is disabled, later upstream group changes or deletions are not automatically
reflected in Serval's stored resource inventory. Terraform refresh reads that
stored state. Writing the external reference configuration again revalidates the
upstream objects; missing objects fail the write without deleting existing source
inventory. Keep normal resource sync enabled for ongoing inventory reconciliation.

Destroying this Serval role does not delete the source group, its ingested Member
role, or upstream Okta objects. The source inventory remains owned by the
connection's ingestion lifecycle. Destroying the complete example also deletes
the upstream objects managed by the Okta provider; that lifecycle is independent
of the Serval role's deletion.

This feature requires backend support for external role references. The
[external-ID lookup data sources](external-id-lookups.md) remain read-only and
can wait for inventory to appear, but do not initiate ingestion.
