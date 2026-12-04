# Terraform catalog compiler

The root `terraform.yaml` describes Terraform names and behavior against the
checked-in `spec/openapi.yaml`. The compiler resolves those declarations into
typed, validated descriptions for the next stage of Terraform code generation.
It does not call Serval or register resources in the running provider. Existing
resources still use their current generated callbacks and SDK.

## Validate and inspect

Run from the repository root with the Go version in `go.mod`:

```sh
go run ./cmd/catalog validate
go run ./cmd/catalog inspect --json
go test -mod=readonly ./internal/catalog/... ./cmd/catalog/...
```

Both commands accept `-catalog path/to/terraform.yaml` and an optional
`-spec path/to/openapi.yaml` override. The catalog's `spec` path is relative to
the catalog file; a CLI override is relative to the working directory.
Validation failures return a nonzero exit status. Inspection produces
deterministic JSON for the same inputs, including resolved operations, schemas
and field bindings. This output is a diagnostic view, not another authored
configuration file.

The compiler uses the existing YAML library and `kin-openapi` for OpenAPI
loading and reference resolution. It consumes local inputs; public contributors
do not need access to the private monorepo or Serval credentials.

The Terraform Catalog workflow verifies the checked-in snapshots with the
existing provenance verifier, runs compiler/CLI tests with Go's race detector,
and validates the root catalog.

## Catalog structure

| Setting | Meaning |
| --- | --- |
| `version` | Catalog syntax version; currently `1` |
| `spec` | The local OpenAPI snapshot used to resolve every API binding |
| `resources` | Named managed-resource descriptions |
| `data_sources` | Independent read-only descriptions; a corresponding managed resource is not required |
| `identity.attribute` | Attribute containing the resource's canonical ID |
| `identity.import` | Currently a single canonical string ID, such as `[id]`; compound identifiers are not supported yet |
| `scope` | Organization, workspace or parent scope, with an attribute for workspace/parent scope |
| `export.enabled` | Export eligibility metadata, separate from managed-resource support |
| `attributes` | Terraform field names and behavior; API bindings supply their types |
| `operations` | Managed-resource `create`, `read`, `update` and `delete` bindings |
| `lookup` and `read` | Data-source lookup contract and read binding; currently known-ID lookup only |

Attribute `mode` is `required`, `optional`, `computed` or `optional_computed`.
`requires_replace` marks configuration that cannot change in place. A resource
without an update operation must mark all configurable attributes for
replacement. An attribute's API type comes from the resolved request/response
schemas rather than being copied into YAML.

Additional attribute settings are also declarative:

| Setting | Meaning |
| --- | --- |
| `sensitive: true` | Marks the field for later Terraform sensitivity handling; it does not encrypt values or redact compiler inspection output |
| `collection: list` or `set` | Selects Terraform collection semantics for an API array; omitted means `list` |
| `default` | A typed value for an `optional_computed` attribute, checked against every API input schema and the binding's null/empty rules; defaults for other modes are rejected |

These settings are retained in the compiled descriptions. Applying defaults,
collection behavior and sensitivity in Terraform belongs to code generation
and the runtime.

Each operation selects its full, exact `operation_id`. Its `inputs` map
attributes or typed constants to path/query parameters or request-body fields.
Its `response` selects an explicit success status and object path, then maps
response fields back to attributes. Paths are YAML sequences of exact JSON
property names. They are not dotted expressions or executable transformations.

For example, the custom-service create mapping names the Terraform attribute
`workspace_id` while preserving the API's `teamId` field:

```yaml
inputs:
  - in: body
    path: [teamId]
    attribute: workspace_id
    presence: {omitted: error, "null": reject, empty: reject}
response:
  status: "200"
  path: [data]
  fields:
    workspace_id: [teamId]
```

This is an excerpt; the root catalog contains complete examples with required
inputs and identity/read mappings. A constant binding uses `constant` instead
of `attribute` and is checked against the destination API schema. This shared
mechanism can later supply a publication flag or a published-read selector
once the corresponding API contract exists in the pinned snapshot.

## Presence and nested writes

Every attribute input explicitly declares how to treat omission, null and an
empty string/collection. `omitted` is `omit` or `error`; `null` is `reject`,
`send` or `clear`; `empty` is `send` or `reject`. A supplied `false` or `0` is a
value, not an absent field. API nullability alone does not establish that
sending null clears a field.

`"null": clear` requires an explicit `clear_value`, such as `""` for an API
that uses an empty string to remove a reference. The compiler checks the
sentinel against the target API schema. It cannot verify that the handler
actually interprets it as clearing; that behavior must be established before
declaring the mapping. For example:

```yaml
presence:
  omitted: omit
  "null": clear
  empty: send
  clear_value: ""
```

Quote the `"null"` mapping key: unquoted `null` is a YAML null value rather
than a string key.

For groups, the selected member list writes to `[members, userIds]` but reads
from `[userIds]`. Omitting membership must omit the whole `members` wrapper;
an explicitly empty list must produce `members: {userIds: []}`. These are
declarative mappings to the API's existing behavior, not a new group-specific
reconciliation path. The compiler records and validates the mappings; the
later conversion/runtime stage implements request construction and Terraform
unknown/null handling.

## Supported schema and import boundaries

The compiler resolves references within the OpenAPI document and concrete
primitive, object, array and map schemas. It supports nullable type arrays,
a single-schema `allOf` wrapper, and a `oneOf`/`anyOf` containing one concrete schema plus
`null`. Multiple non-null variants, intersecting compositions, recursive
shapes and advanced conditional/dynamic schemas are rejected when selected
by a binding. External file/URL references are disabled. This is not yet a
compiler for every OpenAPI schema shape.

Current bindings use JSON bodies and object-property paths. Resources select
POST create, GET read, PUT/PATCH/POST update and DELETE delete operations;
known-ID data sources use GET. Other operation patterns need explicit shared
support. A known-ID data source can declare an additional required scope
attribute when its Get operation needs one. Every resource attribute and
computed data-source output needs a read mapping. Required data-source
lookup/scope inputs can use the parameter's type when the API does not echo
them. Resource reads must be possible from the supported single-ID import
contract. The
compiler carries required-body and ancestor presence metadata so later
conversions can preserve required empty bodies and optional wrappers.

## Included examples and rollout boundaries

| Entry | What the example establishes | Remaining lifecycle work |
| --- | --- | --- |
| `custom_service` | Workspace scope, ordinary CRUD, immutable workspace and API field renaming | Migrate the existing `team_id` Terraform state/HCL contract deliberately when adopting `workspace_id` |
| `access_profile_grant` | A role-target grant with required profile/role IDs and no update operation | The pinned API still documents role-grant displacement; additive creation must ship before this becomes an independently managed relationship |
| `group` | Organization-scope group name and membership, including the nested membership wrapper | Native ownership/adoption checks and workspace-scope variants must be addressed before lifecycle rollout |
| `user` data source | Read by ID with computed user attributes and no managed user resource | Generate its Terraform schema, conversions and callback |

The grant example deliberately selects app-resource-role targets. Other target
kinds and read-only grants are not exposed by this example. The group example
does not claim Terraform may adopt sync-owned groups: `externally_managed` is
only a computed read field here, not an ownership check. Export is disabled for
all initial examples, and the compiler does not perform discovery or export.

These examples exercise the compiler; they are not the full first-release
resource list. Compilation proves that declarations are structurally consistent
with the snapshot. It does not prove API semantics, permission availability,
safe ownership, deployed backend behavior, import compatibility or a clean
Terraform plan. Those need lifecycle and migration tests before adoption.

Workflow, form and skill published reads depend on a refreshed API snapshot.
Tags, folders/placements and workspace memberships are outside this initial
catalog. List/Search selectors and pagination, generated provider code,
runtime callbacks, export execution and state migrations are later stages.

## Changing the catalog

1. Find the existing typed operation and inspect its request/response schema.
2. Reuse existing PAPI behavior and provider compatibility evidence. If the API
   cannot express the required behavior, resolve that gap in the owning service
   or a reusable declarative mechanism; do not add resource-specific Go hooks.
3. Add explicit operation/field mappings and presence rules, then validate.
4. Add compiler fixtures for any new shared capability and verify the resolved
   output. Keep API definitions and backend business rules in PAPI.

Unknown settings, unresolved operations or fields, missing required inputs,
incompatible types and contradictory mappings fail validation. Unsupported
schema shapes must fail explicitly rather than being guessed. Catalog settings
are declarations, not scripts; there is no executable hook mechanism.
