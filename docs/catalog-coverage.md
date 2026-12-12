# First-release catalog coverage

`terraform.yaml` generates 15 managed resources and 29 data sources: 18 known-ID
reads and 11 lists. Only catalog entries are registered. Version 1.0.0
is a breaking major release from the 0.x provider; review the
[migration guide](successor-lifecycle.md) before upgrading.

## Managed resources

Every resource uses its typed public Create/Get/Update/Delete operations. Grants
use Create/Get/Delete and replace when their parent or target changes.

| Resource | Contract choices |
| --- | --- |
| `app_instance` | Exactly one service or custom service. Workspace, service and external instance identity changes replace. Delete preserves an independently managed custom service. Omitted owners/default policy remain unmanaged; configured owners require explicit user and group sets. |
| `app_resource` | Parent app and resource type changes replace. Owners use the API's replacement wrapper. Empty description/external ID can be cleared. Manage authored resources; synced-object adoption needs ownership review. |
| `app_resource_role` | Typed provisioning variants, including linked roles. Parent/configured scoped-ID changes replace. Removing a policy override restores inheritance; explicit empty owners clear ownership. Reads exclude deleted previews. |
| `access_policy` | Named `approval_procedure_id`, canonical default gates/duration, empty description clearing. Omitted recommended duration remains unmanaged; the API has no clear-to-null operation for it. |
| `approval_procedure` | Named procedures, ordered steps, unordered approvers and one fallback. Use `ANY` for a single participant and `ALL` for multiple participants; the API canonicalizes single-participant `ALL` to `ANY`. |
| `workflow` | Writes always publish; reads use published configuration. Named approval references support detach. Package omission remains unmanaged. |
| `form` | Writes always publish; reads use published configuration. Description can be cleared. Enabled state is computed because creation cannot configure it. |
| `skill` | Help-desk and Catalyst skills use the same resource. Writes always publish; reads use published configuration. A configured kind change replaces the skill. Omitted kind defaults to help desk on creation and preserves an existing object's kind. |
| `schedule` | Workspace-scoped hours, blackout/work-hours kind, timezone source and holiday links. Delete refuses live dependencies. |
| `sla_definition` | Complete policy criteria, pause/stop conditions, workflow actions, schedule references and archival. Delete refuses active ticket instances. |
| `custom_service` | Nonempty domain required by the API; workspace changes replace. |
| `workspace` | Workspace terminology over the existing Team API. Omitted prefix uses server generation. |
| `group` | Native organization and workspace-owned groups. Set `manager_workspace_id` to create in a workspace; changing it replaces the group. Omitted membership remains unmanaged; explicit empty membership clears it. ID-only reads/imports with workspace keys require ACL-aware group reads in PAPI. |
| `access_profile` | Desired matching criteria replace existing criteria. Criteria explicitly supply condition groups and match values. Configured birthright/bundle settings require explicit nested values; omitted settings remain unmanaged. Inline grants are excluded. |
| `access_profile_grant` | Independent relationship with exactly one workflow, role, form or skill target. Knowledge-item grants remain read-only. |

Folders/placements, tags, approval delegations, workspace memberships, managed
users and legacy inline approval-procedure resources are outside this inventory.
Existing objects can still be referenced by ID. Export discovery and filtering
remain in the exporter, not this catalog.

## Data sources

Each managed kind also has an independent known-ID data source, alongside `user`,
`access_request` and `workflow_run`. Every read calls its typed Get operation and
returns computed attributes. Reads do not adopt, mutate, discover or export.
Read-only outputs can include fields that the managed resource cannot configure.
Eleven list data sources expose `items`: `app_instances`, `app_resources`,
`app_resource_roles`, `users`, `groups`, `workspaces`, `access_policies`,
`custom_services`, `workflows`, `schedules` and `sla_definitions`. The shared runtime follows every cursor with
the configured page size, or reads a declared complete single-page response,
and sorts the complete result by object ID. There is no silent
total-result cutoff. Page failures, repeated cursors and duplicate identities
return diagnostics instead of partial results.

Filters bind to the existing API query parameters. App resources require a
workspace or app instance; roles require a workspace, app instance or resource.
App instances, access policies, custom services and workflows require
`workspace_id`, matching server validation even where OpenAPI marks it optional.
Users support `emails` and `include_deactivated`; groups support `workspace_id`,
`user_id` and `omit_members`. Group-ID batch selection is excluded because its API
mode cannot be paginated. Workspace terminology maps to the existing Team API.
Synced objects remain available for read-only discovery. These reads do not adopt
objects or trigger sync.

List output follows the List response contract. Workflow lists are summaries and
do not expose the Get-only named approval, package or folder fields. Use the
known-ID workflow source for published configuration. The list runtime does not
fetch every object's Get response. External-ID search, single-result selector
lookups and bounded sync waiting remain separate extensions.

Workflow/form/skill reads select the published view. An existing unpublished
object returns its ID/scope with null configuration. A missing publication
envelope is an API compatibility error, never a fallback to draft content.
Known-ID skill reads support both help-desk and Catalyst skills.

## API prerequisites and release boundaries

The pinned snapshot records required API shapes; it does not prove a target
deployment has the corresponding implementation. Before release, verify:

- **Lifecycle fixes:** app deletion can preserve its custom service; role reads
  exclude deleted previews; explicit empty create policy selects inheritance;
  policy and app-resource descriptions support empty-value updates; form
  description presence is preserved through publication; omitted workspace
  prefix is generated by the server.
- **Published reads and named references:** file-backed Get operations provide
  published views, writes publish synchronously, and workflows accept named
  approval references. Deleted objects return not-found while operational
  failures remain errors, including custom-service reads.
- **Independent grants and Catalyst skills:** additive grants and typed Catalyst
  lifecycle operations must be deployed. Catalyst API keys need the appropriate
  `catalyst-skills:read` and `catalyst-skills:write` permissions; personal workspaces
  are not available through API keys.
- **Ownership:** API ownership checks differ by resource and caller. Computed
  `externally_managed`/`is_ingested` fields are not write protection. Use data
  sources for synced objects and manage separate authored objects where possible.
- **Migration:** workspace field renames, group sets, workflow obsolete-field
  removals and role shape upgrades are declared. HCL renames, resource-type
  moves (`team`/`guidance`) and selector compatibility require the migration
  instructions in `successor-lifecycle.md`. Legacy registrations and the old SDK
  are removed; deferred types are not silently preserved in the release.

Requiring `matching_criteria` is a Terraform ownership choice stricter than the
API's optional create field. The owning service continues to validate audiences,
references and permissions; the provider does not duplicate that business logic.
Optional-computed fields without defaults accept API state when omitted. Clearing
requires the API's supported explicit value, rather than an inferred reset.
Birthright keeps its complete policy shape when disabled with `enabled = false`;
omitting its optional workspace filter clears that filter when the policy is
configured. Stable read fields use the Framework's standard state-retention
modifier, including known null classification values.

## Verification boundary

Local acceptance uses the actual Terraform CLI and registered provider against
HTTP fixtures derived from the public contracts. It covers lifecycle ordering,
state, import, drift, publication views, failures and known-ID reads. Owning-service
tests separately verify API fixes. Real customer scenarios against a deployed
workspace remain a separate test plan; neither fixture success nor generation
establishes live readiness.

The shared generator supports typed variants and explicit finite projections of
recursive schemas. Approval fallbacks stop at the API-supported single level.
Terraform can discard extra nested HCL keys during object conversion; exclusions
remove schema/state/wire fields but cannot promise rejection of extra keys.

## Schedules and SLA policies

Schedules and SLA definitions have managed resources, ID data sources and list
data sources. Schedule lists follow API cursors. SLA lists return the complete
single-page response and can include archived policies.

`weekly_hours` defaults to the API's documented Monday-Friday 09:00-17:00 hours.
Omitting it or assigning null selects that Terraform default, including after a
custom schedule was configured. An explicitly configured object closes omitted
days; `weekly_hours = {}` closes every day. Reads and imports retain the actual
remote hours. When importing a custom schedule, configure those hours to avoid
planning a reset to the default. Timezone, kind and timezone source are accepted
from the API when omitted. Holiday-window IDs refer to existing windows in the
same workspace; that resource is not managed by this catalog. Set the ID set to
`[]` to clear holiday links.

SLA schedule references can be removed when calendar time is selected. Set
`attachment_criteria`, `pause_conditions`, `stop_conditions` or
`action_definitions` to `[]` to clear that collection; omitting these fields
preserves the API state. Removing `policy_group` selects the default group.
Condition lists retain their written order. Workflow actions are lists that retain
duplicate workflow/offset pairs. Reads align actions to the prior configured order
while preserving additions and removals. Imports and exports without prior state
use the API's offset order; match that order in HCL to avoid an ordering-only update.
Empty timezone and scoped ID strings are rejected; omit them for defaults.
An omitted, null, or empty `schedule_id` selects the API's empty-string absence
value and clears a previously configured schedule when calendar time is selected.
When importing a linked SLA, configure its schedule reference to retain that link.
Policy groups must be nonempty without leading or trailing whitespace.
Workflow actions must reference a saved workflow in the same workspace. The API
owns condition validation, schedule resolution, workflow reference checks and
deletion guards. Schedules in use and SLA policies with active ticket instances
cannot be deleted. Archiving a policy prevents new attachments while existing
instances continue.

SLA support requires the API deployment from
[mono PR #58357](https://github.com/ServalHQ/mono/pull/58357), including presence-aware
schedule/criteria updates, grouped condition responses, and authorized
deleted-policy reads. That API always returns
explicit `archived` state for live and staged policies. Older API response formats
that expose only `archived_at` are unsupported; the provider consumes the explicit
boolean without deriving backend state. Provider support is separate from
automatic export; this change does not extend backend export.
