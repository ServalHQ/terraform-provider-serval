# Terraform catalog compiler

The root `terraform.yaml` selects Terraform resources and data sources and binds
them to the checked-in `spec/openapi.yaml`. The compiler infers fields and emits
validated descriptions for Terraform generation. It does not call Serval or
change the running provider's resource registration and callbacks.

## Validate and inspect

```sh
go run -mod=readonly ./cmd/catalog validate
go run -mod=readonly ./cmd/catalog inspect --json
go test -mod=readonly ./internal/catalog/... ./cmd/catalog/...
```

Both commands accept `-catalog path/to/terraform.yaml` and an optional
`-spec path/to/openapi.yaml`. The catalog's spec path is relative to its file;
a CLI override is relative to the working directory. Diagnostics identify the
catalog location and return a nonzero exit status. Inspection is deterministic
for the same inputs and is a diagnostic view, not another authored catalog.

## Inputs and library reuse

`yaml.v3` decodes strict, single-document YAML and rejects unknown settings and
duplicate keys. The small source-location index supplies catalog diagnostics;
anchors, aliases and merge keys are outside the catalog syntax.

`kin-openapi`, also used by the pinned oapi-codegen tool, loads and resolves the
OpenAPI document, validates its structure and parameter serialization, and
validates constants/defaults/clear values. OpenAPI 3.1 values use its JSON Schema
2020 validation. External file and URL references are disabled: public builds
consume only the pinned local inputs.

Compiled bindings retain the library's `openapi3.Schema` objects. Inspection
uses the library's JSON serialization; there is no second API constraint model.
The compiler adds Terraform names, shapes, field modes and operation bindings.
It does not import oapi-codegen's Go-specific schema-generation internals.

## Catalog structure

```yaml
version: 1
spec: spec/openapi.yaml
resources:
  custom_service:
    schema_version: 1
    state_upgrades:
      - from_version: 0
        renames: {team_id: workspace_id}
    identity: {attribute: id, import: [id]}
    fields:
      teamId: {name: workspace_id, requires_replace: true}
      domain: {mode: required}
      scopedId: {mode: optional_computed}
    operations:
      create:
        operation_id: svrelay.publicv2.PublicAPIServiceV2.CreateCustomService
        response: {status: "200", path: [data]}
      read:
        operation_id: svrelay.publicv2.PublicAPIServiceV2.GetCustomService
        response: {status: "200", path: [data]}
      update:
        operation_id: svrelay.publicv2.PublicAPIServiceV2.UpdateCustomService
        response: {status: "200", path: [data]}
      delete:
        operation_id: svrelay.publicv2.PublicAPIServiceV2.DeleteCustomService
```

Resource selection is explicit. Field inclusion is inferred from the selected
read and request schemas; `fields` contains overrides, not an exhaustive list.
A new API field therefore appears in inspection/generated changes and must be
reviewed when updating the snapshot. Excluded fields do not appear in the
Terraform schema or inferred request/response bindings.

| Setting | Responsibility |
| --- | --- |
| `identity.attribute` / `identity.import` | Canonical string ID and ordered import fields; import segments are URL-encoded and separated by `/` |
| `identity.import_optional` | One optional preserved boolean input after the ID, using the existing URL-segment parser; omitted values use its default |
| `schema_version` / `state_upgrades` | Terraform state version and declarative upgrades from previous versions |
| `fields` | Overrides keyed by exact API property name, or an explicitly mapped field |
| `operations` | Exact create/read/update/delete operation IDs and response views |
| `example.values` | Optional example literals keyed by final Terraform attribute names; required inputs are otherwise inferred from the built schema and API metadata |
| `constraints` | Cross-field Terraform rules: `exactly_one_of` or `at_least_one_of` |
| `data_sources` | Independent known-ID or paginated list read contracts |

There is no `scope` or `export` setting. Required API parameters are represented
by operation inputs, and the compiler checks which identifiers import needs.
PAPI owns authorization. Export discovery, exclusions and dependency handling
remain in the monorepo exporter; provider schemas/codecs describe how selected
objects are represented.

For scoped APIs, `identity: {attribute: id, import: [workspace_id, id]}` imports
`<workspace_id>/<id>` while keeping `id` as the canonical resource ID. Every
additional import field must be a required string that requires replacement.
It must bind a required read input; that input can supply its type when the API
does not repeat the scope in its response. Direct export omits resources whose
required configuration cannot be reconstructed from a read response alone.
The runtime validates all segments before reading the object and retains the
scope alongside the canonical ID if create read-back fails.

## State upgrades

`schema_version` defaults to zero. A higher version requires one direct upgrade
from each earlier version to the current schema. Each `state_upgrades` entry
declares `from_version`. `renames` moves root attributes; `moves` maps
dot-separated nested attribute paths; `json_decodes` converts legacy JSON
strings at explicit paths into typed values. `removals` explicitly drops obsolete
root attributes, such as publication flags that are no longer configurable.
Empty mappings allow schema
additions. The compiler rejects missing version coverage, unknown targets,
ambiguous paths and changes to the identity attribute.

The generated upgrader preserves identity and rejects collisions, malformed
values and unmapped old attributes. Framework fills missing new attributes with
null and validates the resulting state. Upgrades change stored state, not HCL
or remote objects. Customers must update renamed configuration arguments
separately. Arbitrary transformations and nested field removals are unsupported.
Removal of identity or a current field is rejected; undeclared old fields remain
errors rather than being silently discarded.

## Field inference and overrides

Names default to snake case. Fields accepted by create/update become
configurable; required create inputs default to required, other writable fields
to optional, and response-only fields to computed. A response's `readOnly`
annotation does not override a separate writable request field. Data sources
infer required read inputs and computed outputs.

| Field override | Meaning |
| --- | --- |
| `name` | Terraform name, such as `teamId` to `workspace_id` |
| `exclude: true` | Omit this field; cannot be combined with field behavior |
| `mode` | Override required, optional, computed or optional_computed behavior |
| `requires_replace: true` | A configuration change replaces the resource |
| `collection: list` / `set` | Terraform ordering semantics; arrays default to lists |
| `reference.resource_types` / `reference.parent` | Target catalog kinds for ID references; optional primary parent used for module placement. Nested collection paths are generated automatically. |
| `artifact.path_pattern` | Relative content file path with a single `{slug}` placeholder, such as `workflow_content/{slug}/src/index.ts`; at most one top-level string field per kind |
| `sensitive: true` | Terraform sensitivity metadata, not encryption or inspection redaction |
| `default` | Typed default for optional_computed fields, validated against API inputs |
| `response_default: true` | For a nested optional-computed field with a non-null default, decode an absent or null API field using that default |
| `allowed_values` | Explicit subset of API-valid string values, enforced by Framework's enum validator |
| `minimum` | Integer lower bound, enforced by Framework's range validator |
| `require_configuration: true` | Nested optional-computed field must be explicitly configured when its parent object is configured; no default is applied |
| `use_state_for_unknown: true` | Root computed or optional-computed resource field retains known state during planning; use only when the API leaves it unchanged on unrelated updates |

A configurable field without an update mapping must explicitly require
replacement. A configurable field also needs a create mapping and a readback
mapping. Unknown overrides, name collisions, excluded required inputs and
incompatible field shapes fail compilation. Cross-field constraints reference
Terraform names and generate Framework validators.

## Operation overrides

The compiler infers matching top-level body properties and required URL/query
parameters. Explicit `inputs` override those mappings. A nested body mapping
suppresses the overlapping automatic wrapper mapping. Constants supply fixed
API options without exposing another configurable attribute.

```yaml
inputs:
  - in: body
    path: [members, userIds]
    attribute: user_ids
    presence: {omitted: omit, "null": reject, empty: send}
```

This group binding uses the existing API's nested membership update; it does
not introduce provider-side group reconciliation. Omission must omit the
wrapper; an explicit empty membership produces `members: {userIds: []}`.

`response.path` selects the object whose properties are inferred. Optional
`response.fields` overrides individual paths relative to that object.
`response.root_fields` adds attributes located elsewhere in the full response:

```yaml
response:
  status: "200"
  path: [data]
  root_fields:
    owners: [owners]
```

Paths are arrays of exact JSON property names, not expressions. API request
schemas remain attached to operations, including cross-field compositions;
per-field mappings are not a substitute for validating complete requests.

`response.null_view: empty` treats a missing/null terminal view as an empty
object only when its containing envelope exists. Published configuration uses
this with `[publishedConfiguration, data]` and root identity mappings. An absent
envelope still errors, so an unsupported endpoint cannot silently return drafts.

Root fields can set `preserve_input: true` to retain a configurable request value
independently of the API response. Its schema is inferred from the existing write
input. The compiler rejects response mappings for it and requires a non-null
default for optional preserved inputs. Generated decoders initialize that default
for prior state, bare-ID import and export; configured false remains false.
`description` overrides the root field's generated documentation.

A boolean input can select another response path without a resource-specific
runtime branch:

```yaml
fields:
  isPublished:
    name: publish
    mode: optional_computed
    default: true
    preserve_input: true
operations:
  read:
    operation_id: svrelay.publicv2.PublicAPIServiceV2.GetWorkflow
    inputs:
      - {in: query, name: includePublished, constant: true}
    response:
      status: "200"
      path: [publishedConfiguration, data]
      null_view: empty
      path_when: {attribute: publish, value: false, path: [data]}
      root_fields: {id: [data, id], workspace_id: [data, teamId]}
```

`path_when` requires a preserved boolean with a default. Both object views and
all shared field mappings are checked against OpenAPI. The alternate view has
its own optional `null_view`; omission means missing/null content is an error.
There is no expression language or additional HTTP operation. Export keeps the
default view. `identity: {attribute: id, import: [id], import_optional: [publish]}`
adds `<id>/false` imports while preserving existing `<id>` imports. Generated
import examples use the value selected by `example.values`.

## Presence and readback

Nested `fields` use API property names and support `name`, `exclude`, `mode`,
`default`, `response_default`, `collection`, `allowed_values`, `minimum`, `require_configuration` and further `fields`. On
arrays or maps, nested fields apply to properties inside each object element.
Nested replacement and sensitivity settings currently fail explicitly. Required
API inputs and exclusive variant members cannot be excluded. For example, unordered linked-role IDs use
`provisioningMethod.fields.linkedRoles.fields.linkedRoleIds.collection: set`.
Writable nested fields cannot be changed to computed-only. Nested
`optional_computed` overrides require either an explicit non-null default or
`require_configuration: true` without a default. These limits
avoid accepting metadata that the current request conversion cannot honor.
Exclusions can terminate recursive API schemas at an explicit supported boundary.
They remove fields from generated schemas and wire mappings; Terraform's object
conversion may silently discard extra nested HCL keys before provider validation.

`response_default: true` reuses the field's validated `default` for missing or
null fields in create, read and update responses. Enable it only when absence
has the same API meaning as that default. Present values are preserved, and an
absent parent or unselected provisioning variant is not created to supply a
child's default. Other fields keep their ordinary readback behavior.

Use explicit configuration for children whose defaults could overwrite an
omitted parent or change set-element identity. For example:

```yaml
accessBundles:
  mode: optional_computed
  use_state_for_unknown: true
  fields:
    accessBundleIds: {mode: optional_computed, collection: set, require_configuration: true}
```

The generator uses Framework's `objectvalidator.AlsoRequires` on the parent.
Omitting `access_bundles` accepts the API's current value; configuring it requires
`access_bundle_ids`, including an explicit empty set to clear it. Unknown
references remain valid during planning. There is no custom default planner.

Top-level `mode: computed` fields remain read-only even when the API supports
writes. Inference omits them from create and update inputs. Explicit write
mappings must also be removed. Parent `owners` fields use this mode so only
individual access relationships configure ownership.

For a field whose API value is stable on unrelated updates,
`use_state_for_unknown` maps to the Framework's typed plan modifier. It is an
explicit API behavior contract, not inferred from a read schema, and cannot be
combined with a default. The Framework 1.15.1 patch preserves known null values
as well as non-null values. Unknown configuration references remain unknown.

Inferred input presence omits optional inputs, requires required inputs, rejects
JSON null, and sends explicit empty values. URL path parameters reject empty
values. Explicit policies can change `omitted` (`omit`/`error`/`clear`), `"null"`
(`reject`/`send`/`clear`), and `empty` (`send`/`reject`). A clear policy requires
an API-valid `clear_value`; schema validation cannot prove that the server
interprets it as clearing. `omitted: clear` sends that value even when the field
is absent, such as when creation must explicitly select the API's cleared state
instead of its omission default. False and zero are values, not absence.

These are wire policies. Terraform normally represents both omitted optional
configuration and explicit HCL null as null. The shared runtime clears a removed
`optional` field when its binding declares `null: clear` or `omitted: clear`;
otherwise it rejects an unrepresentable removal. Omission of `optional_computed`
fields without defaults relinquishes configuration and accepts the API value;
fields with defaults apply those defaults instead. Explicit
empty collections remain available when the API uses them to clear membership
or owners. Framework supplies defaults, unknown values and plan modification.

## Data sources and schema projections

Known-ID sources declare `lookup: {mode: id, attribute: id}` and a `read`
operation. Required additional parameters are inferred without a scope label.
Inputs may retain their parameter type when the response does not echo them.
All other output fields are computed. No matching managed resource is required.

List sources declare `lookup: {mode: list}` and bind to an existing List operation.
Optional query filters are inferred; field overrides rename or exclude them.
The catalog declares the API's cursor fields and the returned item identity:

```yaml
app_resources:
  lookup: {mode: list}
  pagination:
    request_token: pageToken
    request_page_size: pageSize
    page_size: 1000
    response_token: [nextPageToken]
    items_attribute: items
    item_identity: [id]
  constraints:
    - at_least_one_of: [workspace_id, app_instance_id]
  fields:
    teamId: {name: workspace_id, mode: optional}
    appInstanceId: {mode: optional}
    nextPageToken: {exclude: true}
    data: {name: items}
  read:
    operation_id: svrelay.publicv2.PublicAPIServiceV2.ListAppResources
    response: {status: "200"}
```

The shared runtime follows every cursor, combines the pages, sorts by item
identity and passes the result through the generated read codec. An empty
result is an empty list. Page failures, duplicate identities and repeated
cursors produce diagnostics instead of partial results. Page size controls
each request, not the total number of results. Cursor fields are internal and
do not appear in HCL. List responses expose only the aggregated item list;
page-level response metadata must be excluded.

These reads use the List response schema, without issuing a Get for each item.
They neither adopt objects nor trigger synchronization. Exact-match search,
bounded waiting and batch selectors incompatible with cursor pagination remain
separate extensions.

An endpoint that returns its complete collection without cursor parameters uses
`pagination: {mode: single_page, items_attribute: items, item_identity: [id]}`.
This keeps the same identity validation, duplicate rejection and stable ordering
as cursor lists, while making exactly one API request per read. Query filters
are still inferred. Cursor and page-size settings are invalid in this mode.
Use it only when the API guarantees a complete collection; the compiler cannot
prove that an endpoint does not silently truncate its response. The default
mode, `cursor`, continues to require explicit request and response cursor fields.

Primitive, object, array and map projections retain their API schemas. Field
discovery can traverse composed object views without merging API validation
constraints. Heterogeneous variants and canonical recursive references use a
dynamic Terraform projection, retaining the original schema and references.
Unresolved references, inline cycles, ambiguous property definitions and
unsupported advanced schemas fail explicitly. The generator supports typed
objects for distinct one-field alternatives, including their nested defaults
and unordered collections. Explicit nested exclusions can produce finite typed
projections of recursive schemas. General recursive conversions remain unsupported.

## Coverage and remaining work

The catalog includes 14 managed resources, 17 known-ID data sources and 15
list data sources. See
[catalog coverage](catalog-coverage.md) for the exact inventory, deliberate field
choices and API prerequisites. Tags, folder/placement resources, workspace
memberships and approval delegations remain deferred.

Compilation proves structural consistency with the pinned contract. It does
not prove deployed API behavior, safe adoption, publication semantics, state
migration or a clean Terraform plan. Selected resources now run generated code
through shared callbacks; no legacy factories are registered. Live
customer-scenario tests and export migration remain separate work.
