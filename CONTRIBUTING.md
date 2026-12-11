## Setting up the environment

To set up the repository, run:

```sh
$ ./scripts/bootstrap
$ ./scripts/build
```

This will install all the required dependencies and build the Provider binary into the root directory.

Install [Go 1.26.1](https://go.dev/doc/install), the version used by the generated-client checks.

## Running the Provider locally

You can build the provider locally and have your `.tf` files refer to the local build instead of the one in the Hashicorp registry.

First, build the provider binary:

```sh
$ ./scripts/build
```

Then edit (or create) your `~/.terraformrc` to look something like this:

```hcl
  provider_installation {
    dev_overrides {
      "ServalHQ/serval" = "/local/path/to/this/repo"
    }
    direct {}
  }
```

## Running tests

To execute schema, unit and local Terraform lifecycle tests, run:

```sh
$ ./scripts/test
```

The successor lifecycle tests in `internal/acceptance` run the actual Terraform
CLI against local HTTP fixtures by default; they need no Serval credentials.
The harness installs pinned Terraform 1.13.5 with checksum/signature verification
unless `TF_ACC_TERRAFORM_PATH` or `TF_ACC_TERRAFORM_VERSION` is supplied. Use
`./scripts/test -short` to skip CLI tests for a quick unit-only run. CI runs
those tests separately from the full CLI suite in the Terraform Generation workflow.

Live lifecycle tests require both `TF_ACC=1` and `SERVAL_TEST_LIVE=1`, plus explicit
dev-cloud credentials and fixture identifiers. See
[acceptance testing](internal/acceptance/README.md). Run only the intended package/test when targeting a live deployment:

```sh
$ go test -mod=readonly ./internal/acceptance -count=1 -timeout=15m
```

## Generating the API client

The internal REST client is generated from the checked-in public API snapshots in
`spec/openapi.yaml` and `spec/auth-openapi.yaml`. `spec/provenance.json` records
their source revision and hashes. Regeneration needs no private monorepo checkout
or Serval credentials.

From the repository root, run:

```sh
./scripts/generate-client
./scripts/generate-client --check
go test -mod=readonly ./internal/apiclient/...
```

The generator and its configuration are pinned under `tools/oapi-codegen/`.
Generation uses oapi-codegen v2.9.0; the generated client uses runtime v1.9.1 and
nullable v1.2.0. The compatibility rules in `tools/oapi-codegen/compatibility.yaml`
handle Go naming collisions and protobuf JSON representations, including preserving
exact JSON numeric bytes with `encoding/json.RawMessage`. Integer-or-string URL
parameters use strings for HTTP parameter serialization. These rules are applied
during generation; the source snapshots stay unchanged.

`json.RawMessage` preserves both large numbers and quoted numeric values,
including inside nullable fields. `any` can lose integer precision, while
`json.Number` does not preserve whether the value was quoted. The standard type
avoids a custom numeric codec; it preserves JSON without validating integer
range or coercing values for Terraform. The generator's native overlay support
applies the mappings without a separate schema transformation implementation.

Edit the snapshots and provenance, generation configuration, or compatibility
rules when those inputs change. Regenerate and commit the resulting
`internal/apiclient/papi/client.gen.go` and
`internal/apiclient/auth/client.gen.go`; do not edit generated files by hand.
`--check` fails when the checked-in output differs from regeneration. The
Generated API Client workflow runs this check and the client tests on pushes and
pull requests using only public inputs.

The client tests use local HTTP fixtures to exercise request construction,
response decoding, and JSON representation. They do not verify live API CRUD or
Terraform lifecycle behavior. All registered resources and data sources use this client, including known-ID
reads and paginated lists. No separately maintained Go SDK is required.

## Shared API transport

`internal/apiclient.New` constructs the generated PAPI client from resolved
settings. Provider configuration remains responsible for HCL/environment
precedence; the factory does not read environment variables. A configured bearer
token takes precedence over client ID/secret. Otherwise, the generated auth
operation exchanges Basic credentials for a token, cached separately for each
client and refreshed ten seconds before expiry. Concurrent callers share an
exchange, and both exchanges and waiting callers respect cancellation.

The default base URL is `https://public.api.serval.com/`; custom URLs preserve
their path prefix. Requests use a configurable provider User-Agent and a
60-second default timeout covering token exchange, retry waits and response
reading. Redirects are returned to callers without being followed, and credentials
are restricted to the configured origin.

GET/HEAD requests and explicitly marked read-only POST searches retry at most twice on transient transport failures or HTTP
408/429/500/502/503/504. The existing `go-retryablehttp` dependency supplies
backoff, cancellation and response cleanup. Backoff starts at 500 ms and is
capped at ten seconds. Its `Retry-After` handling for 429/503 takes precedence;
when that delay exceeds the cap or remaining request deadline, the final
response is returned immediately. Mutations, token exchanges, and 401/403
responses are never retried automatically.

Generated `WithResponse` operations still decode final HTTP responses, including
errors. Callers can use `CheckResponse(response.HTTPResponse)` for a status-only
error, then inspect typed response fields when needed. Transport/authentication
errors omit raw URLs, credentials and bodies; `errors.Is`/`errors.As` retain
the underlying error for classification. Avoid logging request/response bodies
or unwrapped causes, which can contain sensitive data.

The provider resolves credentials once and constructs the generated client for
all callbacks. Pagination and optional empty-result polling belong to the shared Terraform runtime
and generated operation bindings; the transport does not route resources. Read-only
POST semantics are declared in `terraform.yaml` and carried by the generated binding
through `apiclient.WithReadOnly`; ordinary POST mutations remain non-retryable.

```sh
go test -mod=readonly -race ./internal/apiclient
```

These tests use local HTTP servers and synthetic credentials to verify token
caching, concurrency, cancellation, retry boundaries and real generated calls.

## Generating Terraform code

Run `./scripts/generate-terraform` after changing `terraform.yaml`, its pinned
OpenAPI input, or the Terraform generator. Commit the generated output alongside
the inputs. `./scripts/generate-terraform --check` detects drift without writing;
`--capabilities` reports structural support across the full catalog. Generated
artifacts cover all 13 managed resources, 16 singular data sources, and nine list
data sources. Two singular data sources also accept exact-match selectors. The generated registry defines the entire provider inventory.
See [Terraform code generation](docs/terraform-generation.md) for the input/output
contract, shared-library reuse and tests.

## Generating documentation and examples

`./scripts/generate` regenerates the client, Terraform code, examples and Registry
docs in order. `./scripts/generate --check` detects stale output without writing.
For documentation-only changes, run `./scripts/generate-docs`; this also
regenerates examples. Sample values belong in `terraform.yaml` under each entry's
`example.values`, using the final Terraform attribute names. Do not edit generated
`.tf`, import scripts, or Registry pages by hand.

`./scripts/validate-examples` builds the provider and runs Terraform configuration
validation in isolated temporary directories, without API calls. Set
`TERRAFORM_BIN` when Terraform is not on `PATH`. See
[documentation generation](docs/documentation-generation.md) for what is inferred
and what requires explicit sample values.

## Releasing the provider

The [release pipeline](docs/release-pipeline.md) describes intentional API snapshot
updates, manually created release PRs, candidate tests, signing, Registry
verification and recovery. Use `./scripts/prepare-release VERSION --notes FILE`
from a clean `release/vVERSION` branch at `origin/main`, review the updated files,
then commit, push and open the release PR using your GitHub account. Merging that
PR authorizes automated publication. Preparation keeps the pinned API specs and
requires no permission for Actions to create or approve PRs.

## Formatting

This library uses the standard gofmt code formatter:

```sh
$ ./scripts/format
```
