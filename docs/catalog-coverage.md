# Catalog coverage

The current `terraform.yaml` generates 14 managed resources and 32 data sources:
17 known-ID reads and 15 collections (14 cursor lists and one complete list).
Only catalog entries are registered.
These counts describe the source catalog, which can include unreleased additions.
Version 1.0.0 is a breaking major release from the 0.x provider; review the
[migration guide](successor-lifecycle.md) before upgrading and use the
[Registry documentation](https://registry.terraform.io/providers/ServalHQ/serval/latest/docs)
for your installed version.

## Managed resources

Every resource uses its typed public Create/Get/Update/Delete operations. Grants
use Create/Get/Delete and replace when their parent or target changes.

| Resource | Contract choices |
| --- | --- |
| `access_relationship` | One owner assignment on an app, resource, role, workspace or knowledge item. User/group target changes update in place; subject changes replace. Delete preserves unrelated owners. This is the writable owner configuration. |
| `app_instance` | Exactly one service or custom service. Workspace, service and external instance identity changes replace. Delete preserves an independently managed custom service. Owners are read-only; an omitted default policy remains unmanaged. |
| `app_resource` | Parent app and resource type changes replace. Owners are read-only. Empty description/external ID can be cleared. Manage authored resources; synced-object adoption needs ownership review. |
| `app_resource_role` | Typed provisioning variants, including linked roles. Parent/configured scoped-ID changes replace. Removing a policy override restores inheritance. Owners are read-only. Reads exclude deleted previews. |
| `access_policy` | Named `approval_procedure_id`, canonical default gates/duration, empty description clearing. Omitted recommended duration remains unmanaged; the API has no clear-to-null operation for it. |
| `approval_procedure` | Named procedures, ordered steps, unordered approvers and one fallback. Use `ANY` for a single participant and `ALL` for multiple participants; the API canonicalizes single-participant `ALL` to `ANY`. |
| `workflow` | `publish` defaults to true; false saves and reads editable content without publishing. Optional `disabled` independently controls activation; omission preserves the live setting on update. Named approval references support detach. Package omission remains unmanaged. |
| `form` | `publish` defaults to true; false saves and reads editable content without publishing. Description can be cleared. Enabled state is computed because creation cannot configure it. |
| `skill` | Help-desk and Catalyst skills use the same resource. `publish` defaults to true; false saves and reads editable content without publishing. Optional `disabled` independently controls activation; omission preserves the live setting on update. A configured kind change replaces the skill. Omitted kind defaults to help desk on creation and preserves an existing object's kind. |
| `custom_service` | Nonempty domain required by the API; workspace changes replace. |
| `workspace` | Workspace terminology over the existing Team API. Omitted prefix uses server generation. |
| `group` | Native organization and workspace-owned groups. Set `manager_workspace_id` to create in a workspace; changing it replaces the group. Omitted membership remains unmanaged; explicit empty membership clears it. ID-only reads/imports with workspace keys require ACL-aware group reads in PAPI. |
| `access_profile` | Desired matching criteria replace existing criteria. Criteria explicitly supply condition groups and match values. Configured birthright/bundle settings require explicit nested values; omitted settings remain unmanaged. Birthright removal-failsafe thresholds remain unmanaged. Inline grants are excluded. |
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
Fifteen collection data sources expose `items`: `access_relationships`, `app_instances`, `app_resources`,
`app_resource_roles`, `users`, `groups`, `workspaces`, `access_policies`,
`custom_services`, `workflows`, `skills`, `forms`, `access_profiles`,
`access_profile_grants` and `approval_procedures`. Named approval procedures
are returned in one complete response; the other lists follow every cursor with
1,000-item pages. All collections sort the complete result by object ID. There
is no silent total-result cutoff. Page failures, repeated cursors and duplicate
identities return diagnostics instead of partial results.

Filters bind to the existing API query parameters. App resources require a
workspace or app instance; roles require a workspace, app instance or resource.
App instances, access policies, custom services and workflows require
`workspace_id`, matching server validation even where OpenAPI marks it optional.
Users support `emails` and `include_deactivated`; groups support `workspace_id`,
`user_id` and `omit_members`. Group-ID batch selection is excluded because its API
mode cannot be paginated. Workspace terminology maps to the existing Team API.
Access relationships require `subject_type` and `subject_id`, with optional
target ID/type and relationship-type filters. See the
[ownership guide](guides/access-relationships.md) for import and writer ownership.
Synced objects remain available for read-only discovery. These reads do not adopt
objects or trigger sync.

List output follows the List response contract. Workflow lists are summaries and
do not expose the Get-only named approval, package or folder fields. Use the
known-ID workflow source for published configuration. The list runtime does not
fetch every object's Get response. Skill and form lists omit source content;
use the singular sources to read published configuration. See
[collection discovery](guides/collection-discovery.md) for skill-type selection,
profile/grant filters and named approvals. The app-resource and role singular
sources also offer scoped selector lookups and optional bounded waiting.

Workflow/form/skill data sources and default managed-resource reads select the published view. An existing unpublished
object returns its ID/scope with null configuration. A missing publication
envelope is an API compatibility error, never a fallback to draft content.
Known-ID skill reads support both help-desk and Catalyst skills. Managed resources
can select editable content with `publish = false`; existing publications remain
live. Editable Catalyst reads require PAPI to select the accepted version.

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
