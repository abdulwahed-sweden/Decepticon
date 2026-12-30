# Contributing to Decepticon

Keep changes focused, reviewable and consistent with the existing architecture.

## First-Time Contributors

The inherited vouch system runs only in the upstream repository. This edition does not require an upstream vouch; review and repository permissions still apply.

## Getting Started

Read the [documentation index](docs/README.md) and [architecture](docs/architecture.md).

### Prerequisites

Python 3.13+, Docker with Compose v2, Node.js 22+ for the CLI and uv.

### Development Setup

See [developer documentation](docs/contributing.md#development-setup).

### Running Tests & Linting

Follow [testing](docs/testing.md), [quality requirements](docs/QUALITY_BAR.md) and [Make targets](docs/makefile-reference.md). Record the actual commands and results; do not claim unrun checks passed.

## How to Contribute

### Reporting Bugs

Provide the version, platform, expected behavior and a synthetic reproduction. Never publish credentials, environment files, private targets or raw logs. Issues and discussions are currently disabled in this repository; ask the maintainer for a reporting channel. Report security issues [privately](SECURITY.md).

### Maintainer triage

Record evidence, priority, confirmed status, ownership and release status. A merged change is not a published release.

### Suggesting Features

Discuss the purpose and boundaries with the maintainer before starting.

### Submitting Pull Requests

1. Start a focused branch from current `main`.
2. Preserve architecture, trust boundaries and existing behavior unless a change is explicitly approved.
3. Run applicable checks; document failures and limitations.
4. Use a descriptive commit and explain the change in the PR.
5. Add a Proposed entry with the PR link to [CHAGELOG.md](CHAGELOG.md), following [AGENTS.md](AGENTS.md).

## Code Conventions

Follow existing formatting, types, module boundaries and the [quality bar](docs/QUALITY_BAR.md).

## Project Structure

See the [repository layout](docs/README.md#repository-layout).

## Authoring Skills

Follow the [extension contract](docs/design/extension-contract.md) and [skill schema](docs/skill-schema.md).

## Working with AI assistants

Follow [CONTRIBUTING_AGENT.md](CONTRIBUTING_AGENT.md) and [AGENTS.md](AGENTS.md). Review every change before submission.

## Architecture decisions

Document non-obvious changes using [ADRs](docs/adr/README.md). Preserve previous decisions and evidence.

## Releases

Follow [RELEASE.md](RELEASE.md). Do not publish or bump versions merely because a PR merged.

## Security

See [SECURITY.md](SECURITY.md). Use only explicitly authorized environments.

## License

Contributions are licensed under [Apache-2.0](LICENSE).
