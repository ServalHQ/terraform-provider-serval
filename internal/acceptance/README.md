# Terraform lifecycle acceptance

`TestTerraform*` runs the actual Terraform CLI against the production provider
factory and an in-process HTTP fixture. It needs no API credentials and cannot
write to a remote Serval deployment. It covers CRUD, import commands and import
blocks, empty plans, replacement, drift, disappearance, legacy state upgrades,
known-ID user reads, client-credentials authentication and failed refreshes.

Role cases cover all provisioning variants, links to a read-only synced role,
read-only owner projections, optional-field clearing, import, legacy-state migration,
unordered relationship responses, drift, scoped-ID and parent replacement, and
identity retention after failed read-back or malformed create responses. The
fixture models explicit-empty `accessPolicyId` on creation as inheritance and
`includeDeleted=false` reads as excluding soft-deleted roles. Those additive PAPI
behaviors must be deployed before the generated role resource is released.
These tests exercise the real Terraform CLI and provider, not a live backend
deployment.

Catalog cases connect workspaces, groups, custom services, apps, app resources
and policies through HCL references. They exercise replacement, imports,
default restoration, empty-value clearing and unordered relationships. Approval
cases cover mixed approvers, one fallback, workflow references and canonical
input validation. File-backed cases verify publishing on writes, draft-independent
refresh, publication drift, republishing externally unpublished objects without
replacing the ID, and failed-read state retention. All 17 known-ID reads have HTTP fixtures, including
operational records, exact int64 values and both skill kinds. Managed skill cases
cover explicit Catalyst creation, default help-desk creation, updates that omit
the immutable kind, import without a configured kind, omitted-kind retention,
republishing externally unpublished objects with the same ID, kind-change
replacement plans and propagation of API errors for restricted Catalyst channel filters. The corresponding typed
skill API behavior must be deployed; these fixtures do not establish live support.

List cases exercise all 15 generated list data sources through real Terraform
reads. They cover filters, opaque cursors, more than 1,000 results, stable ordering,
empty and intermediate pages, synced-object outputs and scope validation before
HTTP calls. Later-page failures, repeated cursors, duplicate identities and
malformed responses fail the read, followed by a successful recovery read.

Collection cases also cover default and explicit help-desk skill selection,
Catalyst selection, unpublished-form filters, profile/grant filters, consistent
workspace criteria names, and complete named approval lists without cursor
parameters. Form and skill list output deliberately omits source content.

External-ID lookup cases exercise both input routes of `serval_app_resource`
and `serval_app_resource_role`: a canonical Serval ID, or a complete scoped
selector. Both return the full GET attributes, including owners; ID-only reads
skip search. Tests compare all state attributes and switch the same blocks
between input routes to ensure current configuration chooses the route rather
than prior computed IDs or selectors. Partial and conflicting inputs fail before
HTTP calls. A final GET that no longer matches the configured selectors blocks
managed-role creation.

Terraform's built-in `terraform_data` resource supplies an initially unknown
external ID. The HTTP fixture returns an empty successful resource search, then
a synced resource, then an empty role list, then its Member role. The provider
polls only the missing lookup, reads the resolved objects in full, and creates a
separate linked role after both resolve. Native plan checks prove that unknown
inputs defer reads until apply, known inputs read during plan, the second plan
is empty, and a repeat apply keeps the managed role's ID. Destroy deletes only
that managed role. Exact-match tests span pages and distinguish app instances,
resource types, external IDs and case-sensitive role names. Missing and ambiguous
lookups block creation; a missing Member role on refresh blocks an update and
recovers without changing the managed role. These fixtures simulate upstream
sync; they do not create Okta groups or establish live Okta integration support.

External-role reference cases use the same role fixture and production provider.
They model initially unknown standalone group IDs with `terraform_data`, with no
application or assignment, then delay the role write while the fixture resolves
source roles. The fixture rejects application selector fields and the old
external-ID field, verifying the scoped `external_resource_id` contract. They cover
mixed direct/external references, computed canonical IDs, import, unordered
responses, selector replacement and clearing,
empty second plans and repeat applies. Plan and refresh checks assert zero new
writes. Rejected creates and updates preserve existing managed state; mutation
HTTP failures are not replayed automatically, and a later apply can retry.
Destroy retains the simulated source inventory. These are local backend-contract
simulations, not live Okta ingestion tests.

Sparse-response cases create, import, add and clear external references while
the API omits or returns null for either the empty wrapper or its roles member.
Refresh and repeat applies must keep an empty plan, and clearing still sends an
explicit empty wrapper. The existing generated-export no-op cases also cover
older role responses that omit external references entirely.

Ownership regressions refresh externally changed omitted fields and assert
both an empty plan and omission from unrelated updates. Explicit nested-field
validation is exercised before HTTP calls. State-upgrade cases use the actual
legacy schemas and generated upgraders to verify identity and retained values;
they do not assert that unchanged legacy HCL adopts the new ownership contract.

```sh
go test -mod=readonly ./internal/acceptance -run '^TestTerraform' -count=1 -timeout=15m
```

Run only the external-ID lifecycle cases with an existing Terraform or OpenTofu
binary using the same harness:

```sh
TF_ACC_TERRAFORM_PATH=/path/to/terraform go test -mod=readonly ./internal/acceptance -run '^TestTerraformExternalIDLookup' -count=1 -timeout=5m
TF_ACC_PROVIDER_HOST=registry.opentofu.org TF_ACC_TERRAFORM_PATH=/path/to/tofu go test -mod=readonly ./internal/acceptance -run '^TestTerraformExternalIDLookup' -count=1 -timeout=5m
```

Use `-run '^TestTerraformExternalRoleReferences'` with the same commands to run
the external-role write cases.

The standard `terraform-plugin-testing` harness installs Terraform 1.13.5 by
default, verifying the release signature. Set `TF_ACC_TERRAFORM_PATH` to an
existing binary, or `TF_ACC_TERRAFORM_VERSION` to test another supported version.
CI installs the pinned binary once and supplies its path so individual test cases
do not repeat the download.
`go test -short` skips CLI acceptance. The pinned `hc-install` version contains
the renewed HashiCorp release-signing key.

`TestAccLiveLifecycle` uses the same provider against a disposable dev-cloud
deployment. It creates custom services, changes and deletes them through both
Terraform and PAPI, and verifies cleanup. The two workspaces and user must
already exist; the test does not create identity or membership fixtures.

Set these environment variables without committing credentials:

| Variable | Required value |
| --- | --- |
| `TF_ACC` | `1` |
| `SERVAL_TEST_LIVE` | `1` |
| `SERVAL_TEST_BASE_URL` | Explicit HTTPS URL under `*.devcloud.servaldev.com` |
| `SERVAL_TEST_WORKSPACE_ID` | Initial test workspace |
| `SERVAL_TEST_OTHER_WORKSPACE_ID` | Different workspace for replacement |
| `SERVAL_TEST_USER_ID` | Existing user to read |
| `SERVAL_TEST_BEARER_TOKEN` | Test API token, or use the client credentials below |
| `SERVAL_TEST_CLIENT_ID` / `SERVAL_TEST_CLIENT_SECRET` | Test client credentials when no bearer token is supplied |

```sh
go test -mod=readonly ./internal/acceptance -run '^TestAccLiveLifecycle$' -count=1 -v
```

Live testing has no default API URL and rejects production/staging hosts. It
uses only the explicitly supplied test credentials. A successful live run is
separate evidence from the local HTTP fixtures; neither mode substitutes for
the other.

`TestTerraformAccessRelationshipLifecycle` covers one independent owner assignment,
target changes with stable identity, both import modes, subject replacement,
external drift and disappearance, filtered singular/list reads, and preservation
of an unrelated owner. Enum validation rejects unspecified kinds before mutation.
Parent app instance, app resource and role tests reject inline `owners`
configuration and verify create/update requests omit owners. Imported parents
retain existing owner links through no-op plans and unrelated edits.

`TestAccLiveAccessRelationships` runs those lifecycle checks against real PAPI with
machine client credentials. It creates and removes temporary target groups and an
unrelated owner assignment, and verifies that Terraform deletes only its own
assignment. It uses the two workspace and user variables above and requires
`SERVAL_TEST_CLIENT_ID` and `SERVAL_TEST_CLIENT_SECRET` (not a user bearer token).

`TestAccLiveRoleOwnershipCoexistence` imports disposable app instances, app
resources and roles with existing owner links. It checks their read-only owner
projections and no-op plans, renames each parent without changing its links, then
updates and removes an independently managed role owner while preserving the
unrelated owners. This does not exercise an upstream integration sync.

```sh
go test -mod=readonly ./internal/acceptance -run '^TestAccLive(AccessRelationships|RoleOwnershipCoexistence)$' -count=1 -v
```

`TestAccLiveCollectionDataSources` requires the same base URL, two workspace IDs,
user ID and client credentials above. It specifically uses machine credentials,
not a bearer-token override. The key must read/write help-desk and Catalyst skills,
forms, named approval procedures and access profiles/grants in the shared test
workspace, and read skills in the second workspace. The user must be a valid
approval participant. It seeds isolated objects through the typed PAPI client,
reads all five collection types through Terraform, verifies type/scope isolation,
filters and empty results, repeats plan/apply, and checks that discovery did not
mutate the fixtures. Cleanup deletes and verifies every seeded object. Pagination
and authorization failure recovery are covered by local HTTP fixture tests.

```sh
go test -mod=readonly ./internal/acceptance -run '^TestAccLiveCollectionDataSources$' -count=1 -v -timeout=10m
```

`TestAccLiveDraftLifecycle` uses the same live URL/authentication variables and
`SERVAL_TEST_WORKSPACE_ID`. It manages a workflow, a form, a help-desk skill and
a Catalyst skill through draft saves, publication and subsequent draft changes.
It reads both PAPI views to verify publication isolation, imports draft state,
checks repeated plans and deletes its fixtures. Run `./scripts/test-acceptance
live-drafts`; `live-all` includes this suite. The target must include the Catalyst
accepted-read fix. Offline `TestTerraformDraft*` cases also exercise partial
failures, read recovery and upgrade from state without a publication input.

`TestAccLiveActivationLifecycle` uses the same setup for workflows and both skill
kinds. It creates disabled objects, edits and publishes them while disabled,
toggles activation, checks drift and imports, and verifies that omitting
`disabled` preserves the live setting. Workflow and Help Desk version-history
checks prove that saving published content with `publish = false` creates a new
unpublished draft while preserving published version IDs. The public history
endpoint does not support Catalyst skills: their live checks compare current and
published content, while backend database tests verify version identities. Run
`./scripts/test-acceptance live-activation`; `live-all` includes this suite. The
target must support the public `disabled` field. The credential needs workflow
read/write, deployment and run permissions, plus read/write permissions for both
skill kinds. Add `workflows:activate` and `skills:activate` for workflow and
Help Desk activation; `catalyst-skills:write` covers Catalyst activation.
Offline `TestTerraformActivation*` cases cover response
failures and upgrade from state without an activation field.

`TestAccLiveExternalIDLookupLinkedRole` uses the same native Terraform harness
against an explicitly supplied dev-cloud deployment. Prepare a source app
resource and role marked as ingested test fixtures, plus a separate destination
resource and access policy. The test compares all attributes from ID and selector
reads of the same source objects, creates a separate linked role, verifies refresh
and a no-change second plan, repeats apply, and destroys its managed role. It
compares source snapshots, including owners, before and after to verify that both
remain unchanged. This validates PAPI behavior with fixture
data; it is not a live Okta sync test. Delayed availability is covered by the local
HTTP fixture cases described above.

Use the same live URL/authentication variables above and supply:

| Variable | Required value |
| --- | --- |
| `SERVAL_TEST_LOOKUP_APP_INSTANCE_ID` | App instance containing the ingested source resource |
| `SERVAL_TEST_LOOKUP_EXTERNAL_ID` | External ID of that source resource |
| `SERVAL_TEST_LOOKUP_RESOURCE_TYPE` | Exact type of that source resource |
| `SERVAL_TEST_LOOKUP_RESOURCE_ID` | Expected canonical source resource ID |
| `SERVAL_TEST_LOOKUP_ROLE_ID` | Expected canonical source role ID |
| `SERVAL_TEST_LOOKUP_ROLE_NAME` | Exact role name; defaults to `Member` |
| `SERVAL_TEST_LOOKUP_DESTINATION_RESOURCE_ID` | Separate resource on which to create the managed role |
| `SERVAL_TEST_LOOKUP_ACCESS_POLICY_ID` | Access policy for the managed role |

```sh
go test -mod=readonly ./internal/acceptance -run '^TestAccLiveExternalIDLookupLinkedRole$' -count=1 -v -timeout=10m
```
