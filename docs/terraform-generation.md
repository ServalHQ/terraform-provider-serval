# Terraform code generation

`terraform.yaml` and the pinned public OpenAPI snapshot define the successor
provider's schemas and API bindings. `internal/catalog` validates those inputs;
`internal/tfgen` turns its compiled descriptions into Go source. Resource behavior
belongs in the catalog. There are no handwritten resource or endpoint branches
in either generator or the conversion helpers.

```sh
./scripts/generate-terraform
./scripts/generate-terraform --check
./scripts/generate-terraform --capabilities
```

The script works from any directory. It verifies snapshot provenance, uses the
pinned oapi-codegen tool to emit operation metadata, and invokes `cmd/tfgen`.
Public builds need no monorepo checkout, API credentials or running services.

## Inputs and output

The compiler remains responsible for YAML parsing, OpenAPI resolution, field
inference and mapping validation, using yaml.v3 and kin-openapi. The generator
consumes `catalog.CompileFile`; it does not parse the API a second time.

oapi-codegen's supported user templates emit a temporary manifest containing
the original operation ID, generated Go method, ordered path arguments and
parameter struct fields. The same compatibility overlay and naming settings
are used for the client and manifest. Terraform bindings use those exact symbols;
there is no copied SDK naming algorithm or generated-source parser. Tool tests
compile calls for every pinned operation against the generated client.

Each selected entry produces four files:

| File | Contents |
| --- | --- |
| `model.gen.go` | Framework value types and nested models with Terraform/API field names |
| `schema.gen.go` | Resource or data-source schema, defaults, sensitivity, replacement modifiers and configuration validators |
| `bindings.gen.go` | Separate operation calls and response conversions using catalog mappings |
| `resource.gen.go` / `data_source.gen.go` | Framework lifecycle adapter using the shared runtime and compiled catalog metadata |

`internal/generatedtf/export.gen.go` binds each managed kind to its existing schema and read decoder and exposes read, reference and content-file metadata through `pkg/export`. Data sources do not become managed exports.

`internal/generatedtf/registry.gen.go` registers the selected constructors. The
provider uses only these registrations, so the catalog defines the complete
resource and data-source inventory.

Output lives under `internal/generatedtf/resources/<name>/` and
`internal/generatedtf/datasources/<name>/`. Do not edit generated files. Generation
renders every selected entry before writing, removes stale generated output, and
refuses to overwrite handwritten files. Check mode performs no writes and catches
missing, modified and extra generated files.

The script generates all 13 managed resources, 16 singular data sources (two also
accept exact-match selectors), and nine list data sources in the catalog. These changes target the unreleased successor
major version. `--capabilities` reports structural
generation support for every entry; it does not establish backend behavior or
release readiness. The CLI supports other explicit selections with `-resources`
and `-data-sources`, using the same generator.

## Conversion and reuse

Schemas use Terraform Plugin Framework types, validators, defaults and plan
modifiers. Nested models reuse `internal/customfield`. Nested configurable fields
are determined from the create/update schemas; response-only fields are computed.
Lists retain ordering, and sets are used only when the catalog requests them.
Explicit nested configuration uses Framework's `objectvalidator.AlsoRequires`:
computed children can retain API values under an omitted parent, while a
configured parent requires the declared children. This avoids applying child
defaults to unmanaged objects and requires no custom planning runtime.
Framework numbers avoid float64 intermediates; int32 inputs receive the existing
Framework range validator. Protobuf int64 responses accept quoted integers only
where the OpenAPI schema declares that representation; conversion preserves
integer precision and rejects out-of-range values.

Bindings call the existing oapi-codegen operations through `papi.ClientInterface`.
JSON writes use generated `WithBody` methods, which retain the client's URL and
parameter serialization and the shared transport's authentication, cancellation
and retry policy. No new HTTP client is implemented.

`internal/apijson` provides catalog-aware entry points on the existing encoder and
decoder. Generated mappings select writable children and build request wrappers.
Encoding preserves false, zero and empty values, rejects unknown writable values,
and obeys explicit omission/null/clear policies. Decoding rejects malformed typed
values and preserves numeric precision. These entry points use separate cache
modes; the existing provider's update/null behavior is not changed.

Nested optional null children are omitted; arbitrary per-child clear policies
are not implemented. Generated response models use the existing typed
`customfield` collections rather than a parallel collection decoder.

Generated operation functions accept an optional `presence map[string]bool`.
Without an override, a Terraform null means omitted. An explicit `true` means
the field is present, so null follows its catalog null policy; `false` omits it
subject to the required-input policy. Terraform itself does not distinguish
omitted optional HCL from explicit HCL null. The shared lifecycle runtime derives
presence from configuration, plan and prior state: unconfigured optional/computed
values are not sent, catalog defaults use the plan, and removal of a previously
configured optional field follows its declared null/clear policy. The converter
does not invent clearing behavior absent from the contract.

`DecodeRead` and other response converters return API-derived models, retaining
input-only identifiers that are not mapped from the response. They require the
configured object view and reset missing response fields to null. An explicit
`response.null_view: empty` allows a missing/null terminal view inside a present
object envelope. This supports an existing unpublished object's empty published
configuration while root mappings retain its identity. A missing envelope is
an error, never a fallback to draft content. Converters do not
classify HTTP status, merge API values into Terraform state, or establish
optional-field ownership. Those decisions belong to the lifecycle runtime.

## Supported shapes and boundaries

Generation supports scalar, object, list, set and map shapes, plus composed
objects whose alternatives each select one distinct property. Framework enforces
exclusive alternatives; catalog defaults can configure children within the
selected alternative. Nested overrides can rename or exclude properties, and
restrict configurable values using standard Framework validators. A recursive
schema needs explicit nested exclusions that produce a finite supported shape;
approval procedures expose one fallback, matching the API's supported depth.
Unbounded recursive schemas, ambiguous unions, and objects mixing
declared fields with arbitrary additional properties fail with an entry/field
diagnostic. No JSON-string or
dynamic fallback silently changes the HCL contract. Terraform discards extra
properties during nested object conversion: exclusion removes a field from
schema, state and requests, but cannot guarantee an error for an extra HCL key.

`internal/tfruntime` supplies CRUD, authoritative read-back, known-ID reads,
paginated list and exact-match lookup data sources, import and declarative state upgrades. It calls the generated bindings and
reuses the existing transport, JSON conversions, import parser and Framework
state machinery. There are no resource-name branches in this runtime. Authentication
settings are resolved once per provider instance for all generated callbacks.

Successful creates checkpoint the returned ID before decoding or read-back can
fail. A failed update/read retains prior identity; only a resource-read 404 removes
state. A data-source 404 is an error, while a delete 404 completes deletion.
Data-source reads reject responses that change a configured lookup input.
Mutations are not replayed automatically. Correct backend error classification
is required: verify the custom-service Get fix distinguishing missing rows from
database failures is deployed before this integration is released.

See [Successor lifecycle and migration](successor-lifecycle.md) for compatibility
and release boundaries. Publication, skill and grant API prerequisites remain in
`catalog-coverage.md`.

## Verification

The generation workflow checks reproducibility, the operation manifest, generated
compilation and conversion race tests. Tests compile synthetic generated models
and validate their Framework schemas, exercise configuration validation and
replacement planning through the Framework protocol, and call the real generated
client against local HTTP fixtures. They include nested writable projections,
presence, unknown values, exact numbers and malformed responses. Actual Terraform
CLI tests additionally exercise the registered provider against HTTP fixtures;
explicit opt-in dev-cloud tests exercise the same lifecycle against live PAPI.
See [acceptance testing](../internal/acceptance/README.md) for setup and boundaries.

```sh
go test -mod=readonly -race ./internal/tfgen/... ./internal/tfruntime/... ./internal/apijson/... ./cmd/tfgen/...
go test -mod=readonly ./internal/acceptance -run '^TestTerraform' -count=1 -timeout=15m
go test -mod=readonly ./...
go build -mod=readonly ./...
./scripts/generate-client --check
```

The metadata package is in a separate tool module; run its tests from
`tools/oapi-codegen` with `go test -mod=readonly ./metadata`.

## Examples and Registry pages

`./scripts/generate` runs client generation, Terraform generation and documentation
generation together. `./scripts/generate-docs` generates examples from the
compiled catalog plus the actual Framework schema, validates each configuration,
and runs the existing pinned `tfplugindocs` tool. The documentation workflow checks
reproducibility and validates examples with Terraform. See
[documentation generation](documentation-generation.md) for `example.values`
overrides and authored guide boundaries.


## Exact-match selectors on singular data sources

The existing `app_resource` and `app_resource_role` data sources accept either a
canonical ID or a complete selector group. Selector resolution finds exactly one
item, then the existing GET reads the full object. Both routes return the same
schema, including owners. See the [external-ID lookup guide](guides/external-id-lookups.md)
for linking an externally synced group to a separately managed role.

Resource-specific behavior stays in `terraform.yaml`:

- `lookup.mode: id` retains the known-ID route. `lookup.attribute` names an
  optional-computed canonical string ID. The existing `read` operation remains GET.
- `resolve` declares the paginated search/list operation. Its `response.items: true`
  selects the array at `response.path`; `pagination.item_identity` identifies the
  canonical string ID in each item. The final GET determines all output fields.
- `lookup.selectors` maps optional-computed string attributes to exact,
  case-sensitive resolver item paths. `lookup.required` names the complete group;
  other selectors are optional disambiguators. Omitted selectors do not filter
  results and receive their computed values from the final GET.
- `lookup.scope` names required selectors bound to the resolver request, preventing
  accidental unscoped scans. Every configurable field except ID must be a selector.
- Framework configuration validators require either ID or the complete selector
  group, reject ID combined with any selector, and reject empty configured strings.
  The runtime chooses the route from configuration, never prior computed state.
- `pagination.request_in: body` binds the cursor and page size in JSON rather than
  query parameters. `singleton: true` maps a string into a single-element string
  array using the existing JSON encoder.
- `resolve.read_only: true` explicitly classifies a POST as a safe read. Other
  mutation verbs and write lifecycle operations cannot use this flag. This is a
  semantic assertion by the catalog author, not an inference from operation names.
- `lookup.wait: true` exposes the Framework `timeouts { read = "..." }` block.
  Omitted or zero timeout reads once. A positive duration bounds pagination,
  transient HTTP retries, absence polling, and the final GET.
  `lookup.not_found_message` provides source-specific sync/configuration guidance.

The compiler validates these bindings against OpenAPI, including string mappings
for the ID and every selector in the final GET. Generated bindings reuse the typed
Go client and JSON codecs; the runtime reuses its pagination walker and transport
retry policy. A second exact match fails immediately, including across pages.
Only an empty successful selector lookup is polled. Known-ID GET failures, final
GET failures, authentication failures, malformed responses, pagination errors, and
ambiguity are errors. The final GET identity and configured selectors must agree
with the resolved object. No source triggers sync or creates missing roles.
