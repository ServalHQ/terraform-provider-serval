# Successor lifecycle and migration

The current source catalog registers only the resources and data sources in `terraform.yaml`:
14 managed resources, 17 known-ID data sources and 15 list data sources. The
legacy SDK, registrations and prefetch settings are removed. This is a breaking
major-version migration from v0.26.0; existing configuration needs review before
upgrading. Source coverage can include unreleased additions; use the
[Registry documentation](https://registry.terraform.io/providers/ServalHQ/serval/latest/docs)
for your installed version.

## Before upgrading

### Access-profile data sources after 1.0.0-rc.1

The `serval_access_profile` data source now uses `current_workspace` and
`workspace_roles` in both `matching_criteria` and
`birthright.matching_criteria`, matching the managed resource. This fixes direct
object assignments silently dropping the workspace condition during Terraform's
conversion to the resource schema:

```hcl
matching_criteria = data.serval_access_profile.source.matching_criteria
```

This is a breaking rename of the rc.1 data-source output fields. Update explicit
references from `.current_team.team_roles` to
`.current_workspace.workspace_roles`, and `.current_team.custom_roles` to
`.current_workspace.custom_roles`, under either criteria path. This also applies
to explicit translation workarounds. The old output names are not retained as
aliases. Refresh the data source and review the plan before applying; managed
resource field names and the public API's `currentTeam`/`teamRoles` fields are
unchanged.

### Upgrading from v0.26.0

Back up state with `terraform state pull`, record the remote IDs and review the
current configuration while still using v0.26.0. Update HCL field names and
record existing approval references and managed settings before changing the
provider version. Remove `prefetch_for_teams` and `prefetch_cache_path` from the
provider configuration.

These resource types are no longer registered:

| Previous type | Successor or migration decision |
| --- | --- |
| `serval_team` | Use `serval_workspace` with the same remote ID. |
| `serval_guidance` | Use `serval_skill` for the same help-desk skill. Set `publish = false` to manage editable content without publishing; the default manages published content. |
| `serval_access_policy_approval_procedure` | Create a named `serval_approval_procedure` and attach its ID to the policy. |
| `serval_workflow_approval_procedure` | Create a named `serval_approval_procedure` and attach its ID to the workflow. |
| `serval_user`, `serval_team_user`, `serval_tag`, `serval_approval_delegation` | No managed replacement is included. Decide how these objects will be managed before upgrading. Known-ID user reads remain available. |

There is no automatic cross-type state migration. For team and guidance
resources, first forget the old address with `terraform state rm` while still
using v0.26.0. Then upgrade the provider, change the configuration and import the
existing ID at the new address. Do not apply between forgetting and importing.
Forgetting an address does not delete its remote object. Do not leave both
addresses managing the same object, and inspect the plan before any apply.

Parent-bound approval procedures are not interchangeable with named procedures.
Preserve the existing gate while creating and attaching its named replacement;
do not destroy the old approval resource as an intermediate migration step.
Remove its obsolete state address without deleting the remote procedure before
using the successor provider. Apply the explicit named reference and verify the
resulting gate. Removing an approval procedure can allow requests to proceed
without approval.

For types with no replacement, removing only their HCL would ordinarily request
destruction under the old provider. If management is being handed off while the
object must remain, remove its state address explicitly and verify the handoff.
Complete these decisions before the successor's first plan.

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
create users. Legacy email/`find_one_by` configuration on a singular data source
is not accepted. Use an explicit ID or the generated `serval_users` list data
source and select the intended result in HCL. List data sources read every API
page before returning their collection; they do not choose a first match.

The other list data sources are `serval_groups`, `serval_workspaces`,
`serval_app_instances`, `serval_app_resources`, `serval_app_resource_roles`,
`serval_access_policies`, `serval_custom_services`, `serval_workflows`,
`serval_skills`, `serval_forms`, `serval_access_profiles`,
`serval_access_profile_grants` and `serval_approval_procedures`.
Legacy list names outside this set and the old `find_one_by` shape are removed.
Review each list's required scope and response fields when rewriting a lookup.
See [collection discovery](guides/collection-discovery.md) for skill-type filters,
published configuration and named approval procedures.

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
description. Parent `owners` fields are read-only; use
[`serval_access_relationship`](guides/access-relationships.md) resources to add
or remove individual owners. Changing `resource_id` or a configured `scoped_id`
replaces the role; leaving `scoped_id` unconfigured lets the API assign it.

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

Nested per-child clear policies and additional discovery endpoints remain outside
the catalog. Export discovery stays with the exporter.

## Published and editable configuration

Workflow, form and skill resources default to `publish = true`. Create/update
publishes the configured content and refresh reads the published configuration.
UI draft edits do not cause drift in this mode. Publishing different content
causes drift; an unpublished object retains its ID and the next apply publishes it.

Set `publish = false` to save changes to an unpublished draft. Editing published
content creates a separate draft; further edits can update that draft in place.
Refresh reads the existing editable Get response. Changing true to false leaves
any previous publication live; it does not unpublish. Changing false to true publishes the
configured content. Removing an explicit false restores the default true and
publishes on the next apply. The setting is retained in Terraform state even if
the object already has a publication.

```hcl
resource "serval_workflow" "draft" {
  workspace_id = var.workspace_id
  name         = "Employee onboarding"
  description  = "Prepare employee accounts."
  content      = file("${path.module}/workflows/onboarding.ts")
  publish      = false
  disabled     = true
}
```

Workflows and both skill kinds accept `disabled` independently of `publish`.
Set `disabled = true` to prevent new workflow runs or subsequent skill selection
while retaining the saved content and any publication. Existing runs or agent
turns are not cancelled. Set false to enable the object; enablement does not
itself publish a draft. A published object stays disabled when its content is republished.

`disabled` has no provider default. Omitting it on create uses the API's enabled
default; omitting or removing it on update preserves the live setting. Configure
it explicitly when Git must control activation. Reads and imports return the live
disabled setting in either content mode. Workflow `is_enabled` remains a read-only
output. Forms do not support configurable activation in this provider.

Use `disabled` only after activation support is fully deployed on the target API.
Older backends can ignore the field on updates and publish content without
applying the requested disable. Scoped keys need `workflows:activate` for workflows
or `skills:activate` for Help Desk skills, in addition to their read/write and
publication permissions. Catalyst activation uses the existing
`catalyst-skills:write` permission. Terraform uses the same typed create/update operation;
it does not publish and then make a separate disable request.

Import an editable object with its canonical ID followed by `/false`:

```shell
terraform import serval_workflow.draft '<workflow-id>/false'
```

The same format works in an import block and for forms and both skill kinds.
The suffix selects the initial read mode; the stored `id` remains the canonical
ID. Set `publish = false` in the corresponding HCL. Bare IDs keep the published
default. Import only reads; it never publishes or unpublishes.

Publication controls content writes, not all resource settings. Approval links,
catalog settings, skill channels and other unversioned settings retain their
existing immediate behavior. One Terraform resource owns one remote object;
do not create separate draft and published resources for the same ID. Draft mode
does not submit publishing approval requests or bypass server permissions.

Both modes reuse existing PAPI operations and serializers. Catalyst editable
reads require the accepted-version read fix so unaccepted AI suggestions do not
appear as managed configuration. Missing or malformed selected views are errors
that preserve state; published mode accepts an explicitly empty publication view.
Known-ID data sources and export continue to use published configuration.

When migrating old workflow HCL, replace `is_published = false` with
`publish = false`; the previous publication flag is not automatically a new
configuration choice. Existing v1 state without `publish` defaults to true.

Both help-desk and Catalyst skills use `serval_skill`:

```hcl
resource "serval_skill" "catalyst" {
  workspace_id      = "existing-shared-workspace-id"
  skill_type        = "SKILL_TYPE_CATALYST"
  name              = "Review workflow changes"
  description       = "Use when reviewing a workflow before deployment."
  content           = "Check permissions, references and error handling before publishing."
  should_always_use = false
}
```

Omitting `skill_type` creates a help-desk skill. For existing or imported skills,
omission preserves their kind. Changing an explicit kind replaces the object;
the API cannot convert an existing skill. Both kinds support `should_always_use`,
but Catalyst does not support channel restrictions. Catalyst API keys require
`catalyst-skills:read` and `catalyst-skills:write` on a shared workspace. The typed
Catalyst lifecycle API must be deployed before using this configuration.

Use names without surrounding whitespace. For Catalyst, also trim description
whitespace and omit leading blank lines in content: the API normalizes these
values, which otherwise causes Terraform's read-back consistency check to fail.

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

Migration tests retain frozen prior schemas and raw state without linking the
legacy SDK. They verify declared state upgrades, including actual Terraform
upgrades that preserve IDs and produce no-change plans after HCL is migrated.
They do not prove that unchanged v0.26.0 configuration is compatible.

See [catalog coverage](catalog-coverage.md) for required API behavior and the
remaining release boundaries. Local HTTP acceptance proves Terraform behavior
against those contracts; it does not establish that a target deployment has them.
