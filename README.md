# Serval Terraform Provider

Manage Serval configuration with Terraform through the [Serval public API](https://docs.serval.com).

This branch contains the **unreleased successor provider**. Its catalog, examples
and schemas differ from the published 0.x provider. For a released installation,
use the matching [Terraform Registry documentation](https://registry.terraform.io/providers/ServalHQ/serval/latest/docs)
and pin that version. To try this branch, follow the
[local provider setup](CONTRIBUTING.md#running-the-provider-locally).

The successor supports 14 managed resources, 17 known-ID data sources and ten
list data sources. See [catalog coverage](docs/catalog-coverage.md) and
[migration guidance](docs/successor-lifecycle.md) before upgrading an existing
configuration. State upgrades do not automatically rewrite HCL or move resources
between Terraform type names.

See [assignment rules](docs/assignment-rules.md) for scoped imports and the
boundary between rule content and workspace routing order.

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
