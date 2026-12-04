# SDK operation metadata

`metadata.yaml` runs the pinned oapi-codegen client pass with small user templates.
The templates consume its public `OperationDefinition` and generated parameter
type metadata; the Terraform generator does not normalize SDK symbols or parse
generated Go source.

From `tools/oapi-codegen`, with an existing temporary directory:

```sh
GOFLAGS=-mod=readonly go tool oapi-codegen -config metadata.yaml \
  -o "$tmp/operations.go" ../../spec/openapi.yaml
go run -mod=readonly "$tmp/operations.go" > "$tmp/operations.json"
```

The intermediate Go program uses `encoding/json` to produce valid JSON for names
containing quotes or Unicode. It imports no provider or SDK code. This separate
pass does not change either generated API client.

The version 1 manifest contains `operations`, keyed by each raw `operation_id`:

| Field | Meaning |
| --- | --- |
| `method`, `path` | API method and path after the client compatibility overlay. |
| `go_method` | Actual generated client method, using `WithBody` when the operation has a request body. |
| `has_body` | Whether that method takes `contentType` and `io.Reader` arguments. |
| `params_type` | Generated query/header/cookie parameter struct name, or an empty string. |
| `path_parameters` | Parameters in Go call order, with API `name`, Go argument `go_name`, and `go_type`. |
| `parameters` | Query/header/cookie fields, with `in`, API `name`, Go field `go_name`, full `go_type`, and `required`. |

Type strings refer to the generated SDK package's namespace. They retain pointer
and nullable wrappers; consumers must qualify SDK-local type names when emitting
code in another package. Empty parameter arrays are `[]`.

The metadata pass must keep the same overlay, nullable settings, and naming
options as `papi.yaml`. Its parameter-struct lookup follows the upstream
`OperationId + "Params"` convention, then reads the actual generated type and
field definitions. Tool tests check configuration parity, every pinned PAPI
operation, deterministic output, and compile metadata-driven calls against an
independently generated SDK fixture with non-default naming, reordered path
parameters, nullable parameters, and parameter name overrides.

```sh
go test ./metadata
```
