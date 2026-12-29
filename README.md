# Terraform Provider for Keenable

Terraform and OpenTofu provider for [Keenable](https://keenable.ai), built with the HashiCorp Terraform Plugin Framework (Protocol v6) and the official [`github.com/keenableai/keenable-sdk/go`](https://github.com/keenableai/keenable-sdk) client.

## Capabilities

- **Resource:**
  - `keenable_monitor`: Full CRUD, import, drift handling, and config validation for Live Monitors (`/v2/monitors`), including `live` / `interval` / `cron` schedules, `no_result_limit`, one-time `webhook.secret` preservation, write-only `webhook.headers`, and soft-delete recovery.
- **Data Sources:**
  - `keenable_monitor`: Read a monitor by ID, optionally with 7-day summary counts and 14-day spend breakdown (`include_activity = true`).
  - `keenable_monitors`: List monitors with status, name, and metadata filters (follows pagination cursors automatically).
  - `keenable_user`: Inspect the authenticated API key user and organization (`/v1/auth/user`).
  - `keenable_billing`: Read SKU pricing and (when authenticated) available organization balance (`/v1/billing`).
  - `keenable_search`: Query Keenable web search (`/v1/search` or keyless `/v1/search/public`).
  - `keenable_fetch`: Fetch up to 20 URLs as Markdown (10 keyless) with optional prompt extraction and cache freshness controls (`/v1/fetch` or `/v1/fetch/public`).

## Requirements

- Terraform `>= 1.5` or OpenTofu `>= 1.6`
- Go `>= 1.24` (to build from source)

## Authentication

Set `KEENABLE_API_KEY` in the environment or pass `api_key` in the `provider "keenable"` block:

```hcl
terraform {
  required_providers {
    keenable = {
      source  = "s04/keenable"
      version = "~> 0.1"
    }
  }
}

provider "keenable" {}
```

`keenable_monitor`, `keenable_monitors`, and `keenable_user` require an API key. `keenable_search`, `keenable_fetch`, and `keenable_billing` also work keyless (sending `X-Keenable-Title` from `client_source`, which defaults to `terraform-provider-keenable`).

## Local Development

Build and test locally with `dev_overrides`:

```bash
go build -o terraform-provider-keenable .
```

Create a `~/.terraformrc` (or `~/.tofurc` / `TF_CLI_CONFIG_FILE`):

```hcl
provider_installation {
  dev_overrides {
    "s04/keenable" = "/path/to/terraform-provider-keenable"
  }
  direct {}
}
```

Run tests, linting, doc generation, and spec sync:

```bash
make test        # Unit tests + Plugin Testing acceptance suite against local mock API
make lint        # golangci-lint v2
make generate    # Regenerate docs/ via tfplugindocs
make docs-check  # Fail if docs/ has uncommitted drift
make sync-spec   # Refresh specs/openapi.json baseline from docs.keenable.ai
```

## Keeping Up to Date

- **Dependabot (`.github/dependabot.yml`)**: Checks weekly for new `github.com/keenableai/keenable-sdk/go` releases (separate PR), grouped HashiCorp framework bumps, and GitHub Actions updates.
- **OpenAPI drift check (`.github/workflows/openapi-drift.yml`)**: Runs weekly (and on manual dispatch) using `oasdiff` against `specs/openapi.json`, ignoring description-only edits and deprecated v1 paths. When a structural API change lands, it opens or updates a single `openapi-drift` issue assigned to `@s04` with the changelog.

## Releasing

Tagging `vX.Y.Z` triggers `.github/workflows/release.yml`, which runs GoReleaser v2 to cross-compile binaries, package `.zip` archives, attach `terraform-registry-manifest.json`, generate `SHA256SUMS`, and GPG-sign the checksums for the Terraform and OpenTofu Registries.

Configure `GPG_PRIVATE_KEY` and `PASSPHRASE` as GitHub repository secrets before cutting a release tag.

## License

MPL-2.0. See [LICENSE](LICENSE).
