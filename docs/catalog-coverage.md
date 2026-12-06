# First-release catalog coverage

`terraform.yaml` declares the intended first-release inventory: 13 managed
resources and 16 known-ID data sources. It includes fields from the selected
public API schemas by default and records exclusions, renames and behavioral
overrides. Generated callbacks currently register custom-service and app-resource
role management, plus user and role known-ID reads; other registrations retain
legacy implementations. This
inventory does not mean every API prerequisite or lifecycle is complete.

## Managed resources

Each entry binds to the named public API's Create/Get/Update/Delete operations,
except grants, which have Create/Get/Delete only.

| Terraform resource | Public API family | Deliberate choices and remaining gaps |
| --- | --- | --- |
| `app_instance` | `AppInstance` | Workspace naming; service/custom-service selection requires replacement. Preserve the API's exclusive service variants. |
| `app_resource` | `AppResource` | Parent app requires replacement. Owners are read from the response envelope and written as owner targets. Synced-object adoption remains a lifecycle concern. |
| `app_resource_role` | `AppResourceRole` | Generated provisioning variants include linked roles, manual routing, custom workflows and built-in provisioning. Parent changes and configured scoped-identity changes require replacement. Omitted policy inherits the parent; removing an override clears it. External data is computed. |
| `access_policy` | `AccessPolicy` | Use `approval_procedure_id`; exclude the legacy inline approval procedure. |
| `approval_procedure` | `ApprovalProcedure` | First-class named procedures. Preserve ordered steps, alternative approvers and recursive fallback definitions. |
| `workflow` | `Workflow` | Send `isPublished: true` on create/update. The refreshed API supports named approval procedures and published configuration reads; activating those catalog bindings is part of the remaining coverage work. |
| `form` | `Form` | Send `isPublished: true` on create/update. Enabled state is currently computed because create cannot configure it. Published configuration reads remain a release prerequisite. |
| `skill` | `Skill` | One Terraform resource is intended to support help-desk and Catalyst skills. The pinned write API exposes only help-desk behavior; the kind is currently computed. Published configuration reads remain a release prerequisite. |
| `custom_service` | `CustomService` | Require a nonempty domain to match the handler. Workspace changes require replacement. |
| `workspace` | `Team` | Terraform uses workspace terminology while calling the existing typed Team API. |
| `group` | `Group` | Manage native organization groups. Membership is an optional computed set; explicit empty membership is preserved. Workspace ownership/access configuration is not yet mapped. |
| `access_profile` | `AccessProfile` | Exclude deprecated inline grants. Require matching criteria and send `replaceMatchingCriteria: true` on update so the desired criteria replace the previous criteria. |
| `access_profile_grant` | `AccessProfileGrant` | Separate relationship resource with exactly one workflow, role, form or skill target; changing a target replaces the grant. Additive role-grant semantics remain a prerequisite. |

Folders/placements, tags, approval delegations, workspace memberships, managed
users and legacy per-workflow/per-policy approval-procedure resources are
outside this release inventory. Their absence does not prevent references to
existing objects by ID.

## Data sources

All 13 resource kinds also have independent known-ID data sources. The
additional `user`, `access_request` and `workflow_run` data sources preserve
existing read-only use cases. Each calls its typed Get operation and returns
computed attributes; it does not adopt, mutate, discover or export objects.

Read-only outputs may include fields that cannot be configured by the managed
resource. Data sources do not inherit replacement rules or required create
inputs. List/search selectors, pagination and bounded waiting are separate
extensions. Other PAPI Get operations can be added through the same catalog
mechanism when their coverage is selected.

## API and lifecycle work still required

| Area | Required work |
| --- | --- |
| Published file configuration | Bind workflow/form/skill reads to the published view available in the refreshed snapshot. Current Get bindings must not be treated as publication-aware or released with draft-independent drift claims. Verify synchronous publish failures and authoritative readback. |
| Named workflow approval | Make `CreateWorkflow.approvalProcedureId` configurable using the refreshed snapshot. |
| Catalyst skills | Expose the skill kind on public creation and support both kinds consistently across lifecycle operations before claiming full skill coverage. |
| Independent grants | Verify the additive grant API behavior is deployed and test the declared exactly-one-target constraint. Knowledge-item grants remain read-only. |
| Optional fields | Shared lifecycle presence handling now covers omitted values, defaults, explicit empty values and declared root-field clearing. Verify each additional resource contract; arbitrary nested per-child clearing remains future work. |
| Groups and synced objects | Verify native ownership before adoption/writes; do not treat `externally_managed` or `is_ingested` outputs as enforcement. Complete workspace-owned group mappings before advertising that variant. |
| Compatibility | Custom-service `team_id` state now upgrades to `workspace_id`; HCL must be updated. Other workspace renames, group list-to-set migration and user lookup compatibility remain. Verify each with import/readback/no-change plans. |
| Not-found classification | Verify the GetCustomService error-classification fix is deployed before release. An operational failure must not remove Terraform state. |
| Role lifecycle API | Explicit empty create policy must select inheritance while omitted API policy retains its existing behavior. Role reads must opt out of deleted preview objects. The generated lifecycle depends on these additive API behaviors being deployed. |

The `domain` requirement is intentional: the current custom-service create
handler rejects an absent/empty domain, and update preserves the previous
domain when passed an empty string. Empty strings must not be described as a
supported domain-clearing operation.

Requiring `matching_criteria` is a deliberate Terraform ownership choice,
stricter than the API's optional create field. For example,
`matchingCriteria: {currentTeam: {}}` explicitly selects workspace members with
any role; group and attribute criteria provide narrower audiences. The API
continues to enforce valid criteria. The provider does not duplicate that
business validation.

## Shared generator requirements

The catalog retains composed and recursive API schemas, including app service
selection, role provisioning and approval fallbacks. Where a fixed Terraform
shape is unavailable, the compiler records a dynamic projection while retaining
the resolved OpenAPI schema. The next generator stage must implement and test
the corresponding Terraform models, codecs and validation; compiling a dynamic
projection alone is not evidence that its runtime conversion works.

Owners demonstrate another shared conversion requirement: a Get response can
return richer relationship records than Create/Update accept. The generic
codec must project the request schema's fields and preserve computed outputs
without sending the entire read record back. `response.root_fields` supplies
the response location. Explicit update mappings put the owner list inside the
API's `owners` replacement wrapper, preserving the distinction between an
omitted wrapper and an explicitly empty owner list. Neither mapping requires
resource-specific reconciliation code.

Export discovery, filtering and dependency handling stay with the exporter.
There is no export policy in this provider catalog.
