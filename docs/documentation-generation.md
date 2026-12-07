# Documentation and examples

Registry reference pages and basic examples are generated. Edit the catalog or
OpenAPI source metadata, then run:

```sh
./scripts/generate-terraform
./scripts/generate-docs
./scripts/validate-examples
```

`generate-docs` first generates the examples, then runs the version of HashiCorp's
`tfplugindocs` pinned in `go.mod`. It reads the built provider schema and combines
its descriptions with the generated examples and import commands. It replaces
`docs/resources`, `docs/data-sources` and `docs/index.md`; authored guides elsewhere
in `docs` are preserved. Both generation scripts accept `--check`, which compares
all files, including missing and obsolete output, without updating them.

## Example inputs

The example generator combines the compiled `terraform.yaml` catalog with the
actual Framework schema. Required inputs are included; computed-only fields are
omitted. Terraform renames, nested shapes and constraints therefore match the
provider. OpenAPI examples, enums and catalog defaults supply sample values where
available; generic typed placeholders fill remaining required inputs.

Declare meaningful values or a particular configuration variant in the catalog
using final Terraform attribute names:

```yaml
resources:
  custom_service:
    example:
      values:
        name: Internal service
        domain: internal.example.com
```

The same `example.values` setting works for known-ID and list data sources.
Values are literals, including nested objects and lists; strings are escaped as
HCL literals, not interpreted as expressions. Example-specific workflow/form
source and provisioning variants belong in this metadata, not generator code.
Rendered `.tf` files and `import.sh` commands are not edited by hand.

Every generated configuration passes the Framework's configuration validation
before it is written. CI also runs `terraform validate` using the provider built
from the same checkout and checks that generated docs are current. These checks
make no API calls. Placeholder IDs still need replacing with real IDs, and schema
validation cannot prove that workflow source or a configuration works in a live
workspace. Customer scenarios and migration instructions remain authored and
tested separately.

`validate-examples` requires Terraform on `PATH`, or an explicit `TERRAFORM_BIN`.
CI and documentation generation use Terraform 1.13.5. Example validation uses an
isolated temporary directory and a local provider override; it does not initialize
a backend, read existing Terraform state, or apply the examples.
