# Contributing

Thank you for your interest in contributing to the Cozystack Terraform provider!

## Code of Conduct

Be respectful and constructive in all interactions. Contributors of all experience levels are welcome.

## How to Contribute

### Reporting Issues

- Search existing issues before creating a new one.
- Use the issue templates for bug reports and feature requests.
- Provide as much detail as possible (provider/Terraform/Cozystack versions, configuration, plan output). Redact tokens and private infrastructure details.

### Submitting Pull Requests

1. Fork the repository.
2. Create a feature branch from `master`.
3. Make your changes (add or update tests and examples).
4. Ensure tests, linting, and docs generation are clean.
5. Submit a pull request and fill out the template.

## Development Setup

```bash
git clone https://github.com/cozystack/terraform-provider-cozystack.git
cd terraform-provider-cozystack
make build   # build the provider binary
make test    # run unit tests with the race detector
make lint    # run golangci-lint
make docs    # regenerate registry docs from schema + examples
```

Run `make help` to see all available targets.

The output of `make docs` depends on the tool versions, and CI rejects a diff. Use OpenTofu 1.13.12, the version CI uses, and install the matching `tfplugindocs`:

```bash
go install github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@v0.25.0
```

`make docs` looks for `tfplugindocs` under `$(go env GOPATH)/bin`. With a custom `GOBIN`, run `TFPLUGINDOCS="$(go env GOBIN)/tfplugindocs" make docs`.

### Local Testing with `dev_overrides`

To exercise the provider with a real `tofu`/`terraform` configuration before it is published, install it into your `GOBIN` and point a CLI config at it:

```bash
make install
```

Then add a `dev_overrides` block to `~/.terraformrc` (or a `TF_CLI_CONFIG_FILE`) mapping `registry.opentofu.org/cozystack/cozystack` to your `GOBIN`. With an override in place, run `tofu plan` directly — no `tofu init` is needed.

### Acceptance Tests

Acceptance tests run real CRUD against a live Cozystack cluster and are gated behind `TF_ACC`:

```bash
KUBECONFIG=/path/to/kubeconfig KUBE_CTX=your-context make testacc
```

The target uses `tofu`, or `terraform` when `tofu` is not in `PATH`; `TF_ACC_TERRAFORM_PATH` names another binary. These create and destroy real objects. Point them at a disposable test cluster, never production. The cluster name is never hard-coded — it is read from the `KUBECONFIG`/`KUBE_CTX` environment.

## Adding a Resource or Data Source

Most kinds are wired through the generic `appResource` / `newClusterResource` factories. When adding a kind:

1. Add the `client.Resource` constructor (GVR, scope) under `internal/client/`; for a typed model, set `Managed` to the top-level spec keys its expand writes.
2. Register the resource and data source in `internal/provider/provider.go`.
3. Add a typed model only when the spec benefits from it; otherwise use the raw-JSON spec passthrough.
4. Add the models to `kindModels`, and a unit test, including the reflection spec-coverage guard and `assertManagedKeys` where a typed model is used.
5. Add `examples/resources/` and `examples/data-sources/` entries.
6. For an application Kind, add an override file under `tools/schemagen/overrides/` and its type to `generatedTypeNames`, make its resource and data source schema functions return `gen…Schema` and `gen…DataSourceSchema` called with the `replace` and `extra` attributes, and run `make schemas`. For a Kind that gets no resource, set `dataSourceOnly: true` in the override file, use `dataSourceOnlyTypeNames` instead of `generatedTypeNames`, and add a spec to `moduleKinds`. A Kind without an ApplicationDefinition goes into `notFromApplicationDefinitions`, or into `readOnlyTypeNames` when the API serves it read-only and it has only a data source instead.
7. Run `make docs`, `go test ./internal/provider/ -run TestSchemasMatchTheRecordedDump -update-dump` and `go test ./internal/provider/ -run TestSchemaKeepsTheBaseline -update-baseline`.

## Bumping the Cozystack API

The generated schemas follow the ApplicationDefinitions of the Cozystack release whose API module `go.mod` requires.

1. Bump `github.com/cozystack/cozystack/api/apps/v1alpha1` in `go.mod` to the new release tag.
2. Run `make schemas`. When it fails on an override path the new definitions no longer have, fix the override files until it passes. A key marked `undeclared` that a new definition declares fails it too: remove the mark and its `serverDefault`.
3. Run `make docs`, `go test ./internal/provider/ -run TestSchemasMatchTheRecordedDump -update-dump` and `make test`. When `TestSchemasFitTheModels` fails because a new definition adds an attribute that a Kind's hand-written model lacks, add the attribute's spec path to the Kind's `skip` list and to the omissions of its `assertSpecCoverage` call. A Kind with `keepStored: true` gets the attribute in its generated model; give the attribute a value in the Kind's full-model test fixtures, and add its key to `Managed` in the Kind's `client.Resource` when it is a top-level one. A Kind with `dataSourceOnly: true` gets it too; give it a value in `moduleKinds`. When `TestSchemaKeepsTheBaseline` reports an added attribute as not recorded, run it with `-update-baseline`; any other line it prints is a breaking change to decide on first.
4. Run `go run ./tools/schemagen changelog tools/schemagen/definitions/<old version> tools/schemagen/definitions/<new version>` and write the CHANGELOG entries from its output. A Removed line can name a path the old override files skipped or renamed, so check it against them. A line marked "check the hand-written schema" is about an attribute that is hand-written in the resource and the data source; one marked "check the hand-written resource schema" is about an attribute that is hand-written in the resource and generated in the data source. In both cases the resource does not follow the new definition until you change its attribute by hand, so do not announce the change before that.

## Commit Message Format

This project uses [Conventional Commits](https://www.conventionalcommits.org/):

```text
type(scope): brief description

Optional longer explanation.
```

### Types

| Type       | Description                            |
| ---------- | -------------------------------------- |
| `feat`     | New feature                            |
| `fix`      | Bug fix                                |
| `docs`     | Documentation changes                  |
| `refactor` | Code refactoring                       |
| `test`     | Adding or updating tests               |
| `chore`    | Maintenance tasks                      |
| `ci`       | CI/CD changes                          |

### Examples

```text
feat(provider): add cozystack_backup_strategy resource

fix(client): retry update on resource-version conflict

docs(examples): add a kubernetes tenant example
```

## Code Style

- Follow standard Go conventions; format with `make fmt`.
- Lint with `golangci-lint` (config in `.golangci.yaml`); `make lint` must pass with zero errors.
- If you must disable a linter, add a `//nolint:<linter> // reason` directive with a justification.
- Add godoc comments to exported types and functions.

## Documentation

- Registry docs under `docs/` are generated — do not edit them by hand. Edit the schema descriptions or `examples/`, then run `go run ./tools/schemagen`, `make docs` and `go test ./internal/provider/ -run TestSchemasMatchTheRecordedDump -update-dump`.
- A pull request must not leave `make docs` producing a diff.

## Release Process

The maintainer cuts releases by hand on a local machine; no GitHub Actions workflow builds or publishes them. From a signed `vX.Y.Z` tag, `goreleaser release --clean` builds the multi-platform archives, signs the checksums with the maintainer GPG key that `.goreleaser.yaml` pins, and publishes the GitHub Release that the Terraform Registry picks up. The provider version tracks the Cozystack API version it is built against.

## License

By contributing, you agree that your contributions will be licensed under the BSD 3-Clause License.
