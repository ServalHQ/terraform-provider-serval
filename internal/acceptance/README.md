# Terraform lifecycle acceptance

`TestTerraform*` runs the actual Terraform CLI against the production provider
factory and an in-process HTTP fixture. It needs no API credentials and cannot
write to a remote Serval deployment. It covers CRUD, import commands and import
blocks, empty plans, replacement, drift, disappearance, legacy state upgrades,
known-ID user reads, client-credentials authentication and failed refreshes.

Role cases cover all provisioning variants, links to a read-only synced role,
owner replacement, optional-field clearing, import, legacy-state migration,
unordered relationship responses, drift, scoped-ID and parent replacement, and
identity retention after failed read-back or malformed create responses. The
fixture models explicit-empty `accessPolicyId` on creation as inheritance and
`includeDeleted=false` reads as excluding soft-deleted roles. Those additive PAPI
behaviors must be deployed before the generated role resource is released.
These tests exercise the real Terraform CLI and provider, not a live backend
deployment.

```sh
go test -mod=readonly ./internal/acceptance -run '^TestTerraform' -count=1
```

The standard `terraform-plugin-testing` harness installs Terraform 1.13.5 by
default, verifying the release signature. Set `TF_ACC_TERRAFORM_PATH` to an
existing binary, or `TF_ACC_TERRAFORM_VERSION` to test another supported version.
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
