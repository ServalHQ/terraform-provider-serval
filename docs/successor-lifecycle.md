# Successor lifecycle and migration

The generated `serval_custom_service` and `serval_app_resource_role` resources,
plus known-ID `serval_user` and `serval_app_resource_role` data sources, run through
the shared lifecycle runtime. Other registrations retain
their existing implementations. This is an implementation slice for the next
major provider version, not a compatible patch release of the existing provider.

## Custom services

Rename `team_id` to `workspace_id` in configuration and supply the existing
nonempty `domain`. The version-0 to version-1 state upgrade renames the state
attribute automatically without changing the resource's ID. It does not rewrite
HCL, invent missing domains or move a service between workspaces.

```hcl
resource "serval_custom_service" "internal" {
  workspace_id = "existing-workspace-id"
  name         = "Internal service"
  domain       = "internal.example.com"
}
```

Name/domain updates preserve identity. Changing `workspace_id` requires
replacement because the API cannot move a custom service. `scoped_id` is optional
and computed: omission lets the server assign it; it can also be configured.
Removing it from HCL leaves the server's value unmanaged. Import keeps the
existing single-ID format and reads the object immediately.

These rules, including schema version, state renames, field modes and replacement
rules, live in `terraform.yaml`. The runtime has no custom-service branches.

## User reads

```hcl
data "serval_user" "owner" {
  id = "existing-user-id"
}
```

This calls GetUser and exposes computed public response fields. It does not
create users or list/filter users. Legacy email/`find_one_by` lookup configuration
is not accepted by this schema. Selector-based compatibility must be resolved in
the planned lookup work before a customer rollout; no single-page lookup is
silently substituted.

## App resource roles

```hcl
data "serval_app_resource_role" "member" {
  id = "existing-synced-member-role-id"
}

resource "serval_app_resource_role" "aws_admin" {
  resource_id      = "existing-aws-resource-id"
  name             = "Account administrator"
  requests_enabled = true
  provisioning_method = {
    linked_roles = { linked_role_ids = [data.serval_app_resource_role.member.id] }
  }
}
```

The data source reads the synced role. Terraform owns the separate role and its
link. Provisioning variants are typed nested objects; switching variants uses
the same update operation and retains the role ID. The API validates connector
capabilities, references and ownership.

Omit `access_policy_id` to inherit the parent policy; removing an override clears
it. Remove `external_id` to clear it, use `description = ""` to clear the
description, and `owners = []` to remove direct owners. Omitting owners leaves
them unmanaged. Changing `resource_id` or a configured `scoped_id` replaces the
role; leaving `scoped_id` unconfigured lets the API assign it.

Version-0 state upgrades convert `builtin_workflow` from a JSON string to an
object and move manual `assignees` into `named_assignees.assignees`. Update HCL
to these current API shapes. State upgrades preserve the existing role ID and
make no API writes.

## Errors and release prerequisites

Resource refresh removes state only for an actual not-found response. Auth,
transport, server and malformed-response errors are diagnostics that preserve
state. Delete treats not-found as already deleted; a missing data-source object
is an error. Create retains a safely recovered identity before subsequent decode
or read-back errors, and ambiguous mutations are never automatically replayed.

The backend GetCustomService handler currently needs a separate fix so database
failures return an internal error rather than not-found. The provider cannot
distinguish those cases when both arrive as HTTP 404. That fix is a release
prerequisite; ordinary CRUD acceptance does not prove database-failure handling.

The broader catalog is not activated by this slice. Nested clear policies,
complex variants, selector lookups, remaining resource migrations and removal of
the legacy SDK remain separate implementation work. Export stays with the
existing exporter; this change does not rewrite its configuration format.
