# Contributing

- Use the [issue forms](https://github.com/frontier-reapers/frontier-indexer-api/issues/new/choose) for bugs and feature requests. Report security issues through the [security policy](SECURITY.md) instead.
- Keep changes focused and update related documentation. Use synthetic fixtures and examples. For user-facing documentation or interfaces, follow the [accessibility checklist](ACCESSIBILITY.md).
- Include relevant verification in the pull request. There is no application test suite yet. Never include secrets or private data in commits, issues, PRs, or logs.

## Secret scanning

Install [pre-commit](https://pre-commit.com/#install) and [Gitleaks](https://github.com/gitleaks/gitleaks/releases/tag/v8.30.1) (CI uses v8.30.1) and ensure both are on your `PATH`. Run `pre-commit install` once per clone to enable the Git hook. It uses the system Gitleaks binary; it does not download a copy.

To run the same check manually, stage the intended files and run `pre-commit run gitleaks`. The hook scans staged changes only.

To scan committed history, run `gitleaks git --redact=100`. GitHub Actions runs the history scan for pull requests and pushes to `main`. If a real secret is detected, follow [SECURITY.md](SECURITY.md) rather than suppressing the finding.
