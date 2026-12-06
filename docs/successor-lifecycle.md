# Successor lifecycle and migration

All 13 managed resources and 16 known-ID data sources in `terraform.yaml` run
through the shared lifecycle runtime. Legacy registrations outside that catalog
remain pending release cleanup. This targets the next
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

GetCustomService must distinguish database failures from not-found responses.
The owning-service fix is implemented; verify it is deployed to the target
environment. The provider cannot distinguish those cases when both arrive as
HTTP 404, and ordinary CRUD acceptance does not prove database-failure handling.

Nested per-child clear policies, selector lookups, complete legacy migration and
removal of the legacy SDK remain separate implementation work. Export stays with the
existing exporter; this change does not rewrite its configuration format.

Workflow, form and skill create/update calls always publish. Reads use the
published configuration: UI draft edits do not cause drift, publishing different
content does, and unpublishing an existing object retains its ID so the next
apply republishes it. A missing published-view envelope is an API compatibility
error. The generated skill write contract currently supports help-desk skills;
Catalyst lifecycle support still needs the public API change and snapshot refresh.

State upgrades rename `team_id` for app instances, access policies and workflows,
convert group membership to a set, and remove workflow's obsolete execution-scope,
tag and publication flags. They preserve remote IDs. The `team` to `workspace`
and `guidance` to `skill` type changes require an explicit customer migration;
this change does not automatically move state between resource types.

An existing state upgrade is not necessarily a no-change plan. Newly exposed
named approval references must be added to HCL to retain them; omission means
no named gate under the new managed contract. New defaults can also replace
previously unmanaged values, including policy justification/confirmation flags
and workflow catalog settings. Record the intended live values explicitly and
review the successor plan before applying. Workflow description is now required
and nonempty to match the create API. State migration preserves identities and
representation; it cannot infer these configuration choices.

See [catalog coverage](catalog-coverage.md) for required API behavior and the
remaining release boundaries. Local HTTP acceptance proves Terraform behavior
against those contracts; it does not establish that a target deployment has them.
