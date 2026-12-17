# Serval Terraform Provider

Manage Serval configuration with Terraform through the [Serval public API](https://docs.serval.com).

Version **1.0.0** is the first stable release of the successor provider. Its catalog,
examples and schemas differ from the 0.x provider. For a released installation,
use the matching [Terraform Registry documentation](https://registry.terraform.io/providers/ServalHQ/serval/latest/docs)
and pin that version. For local development, follow the
[local provider setup](CONTRIBUTING.md#running-the-provider-locally).

The current source catalog supports 14 managed resources, 17 known-ID data
sources and 15 list data sources. See [catalog coverage](docs/catalog-coverage.md) and
[migration guidance](docs/successor-lifecycle.md) before upgrading an existing
configuration. State upgrades do not automatically rewrite HCL or move resources
between Terraform type names.

## Authentication

Configure either `SERVAL_BEARER_TOKEN`, or both `SERVAL_CLIENT_ID` and
`SERVAL_CLIENT_SECRET`. The same settings are available as provider arguments;
explicit arguments take precedence over environment variables. A bearer token
takes precedence over client credentials.

```hcl
provider "serval" {}
```

`base_url` / `SERVAL_BASE_URL` selects a different API deployment. Credentials and
configuration must belong to that deployment.

## Examples and development

[Examples](examples) and [reference pages](docs) are generated from the catalog,
OpenAPI metadata and the built provider schema. Replace sample IDs with IDs from
your workspace. These examples document configuration; they do not create their
referenced objects automatically.

```sh
./scripts/bootstrap
./scripts/generate
./scripts/test
./scripts/validate-examples
```

`./scripts/generate --check` verifies all generated output without changing it.
See [contributing](CONTRIBUTING.md), [the catalog format](docs/catalog.md), and
[documentation generation](docs/documentation-generation.md).

For workflows, skills and forms, see [activation and published-content behavior](docs/guides/file-backed-activation.md).
