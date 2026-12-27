# Contributing

- Use the [issue forms](https://github.com/frontier-reapers/frontier-indexer-api/issues/new/choose) for bugs and feature requests. Report security issues through the [security policy](SECURITY.md) instead.
- Keep changes focused and update related documentation. Use synthetic fixtures and examples. For user-facing documentation or interfaces, follow the [accessibility checklist](ACCESSIBILITY.md).
- Include relevant verification in the pull request. Never include secrets or private data in commits, issues, PRs, or logs.

## Development environment

Choose one setup. All use Go 1.27.5 and [Just](https://just.systems/man/en/) 1.60.0, matching CI.

- **[Mise](https://mise.jdx.dev/)** — Linux and macOS on x86-64 or ARM64. Review `mise.toml`, then run `mise trust` and `mise install --locked`. Run commands with `mise exec --`, for example `mise exec -- just check`. Install a native C compiler separately (e.g. GCC on Linux or Xcode Command Line Tools on macOS).
- **[Nix](https://nixos.org/)** — Linux on x86-64 or ARM64, and Apple Silicon macOS. With `nix-command` and `flakes` enabled, run `nix develop` to enter the locked shell, which also supplies the C compiler. For one command, use `nix develop -c just check`. Use Mise on Intel macOS; the locked Nixpkgs no longer supports it.
- **Manual** — Install the Go and Just versions above and a native C compiler. Go's race detector needs cgo and a supported platform.

On Windows, use the Linux instructions in WSL2. The recipes use POSIX shell tools and are not tested on native Windows.

## Go checks

Run `go mod verify` and `just check`, as CI does. The checks enforce `gofmt`, `go vet`, maximum cyclomatic complexity of 10 per function (`gocyclo`, pinned by the Go module), and race-enabled tests with at least 85% aggregate statement coverage. Unit tests use synthetic tokens and a local TLS issuer; they do not require the VPN, Arsenal credentials, or PostgreSQL. CI also runs the SQL integration tests against a disposable PostgreSQL 17 database. To run those locally, set `INDEXER_TEST_DATABASE_URL` to a fresh database named `frontier_indexer_test` on `127.0.0.1` with `sslmode=disable`, then run `just check`. The test creates its own `indexer` schema; never point it at an existing Indexer.

## Secret scanning

Install [pre-commit](https://pre-commit.com/#install) and [Gitleaks](https://github.com/gitleaks/gitleaks/releases/tag/v8.30.1) (CI uses v8.30.1) and ensure both are on your `PATH`. Run `pre-commit install` once per clone to enable the Git hook. It uses the system Gitleaks binary; it does not download a copy.

To run the same check manually, stage the intended files and run `pre-commit run gitleaks`. The hook scans staged changes only.

To scan committed history, run `gitleaks git --redact=100`. GitHub Actions runs the history scan for pull requests and pushes to `main`. If a real secret is detected, follow [SECURITY.md](SECURITY.md) rather than suppressing the finding.
