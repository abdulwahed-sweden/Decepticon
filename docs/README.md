# Documentation index

Start here. Guides describe the inherited project; proposals and dated evidence are not release claims.

## Use Decepticon

- [Getting started](getting-started.md) and [setup](setup-guide.md)
- [CLI reference](cli-reference.md) and [runtime controls](runtime-controls.md)
- [Engagement workflow](engagement-workflow.md), [rules of engagement](roe-provisioning.md) and [Blue Cell](features/blue-cell.md)
- [Model configuration](models.md), [external agents](integrations/external-agents.md) and [library usage](library-usage.md) ([consumer guide](library-consumer-guide.md))

## Develop and extend

- [Contributing](../CONTRIBUTING.md), [testing](testing.md) and [Make targets](makefile-reference.md)
- [Architecture](architecture.md), [contributor architecture](contributor-architecture.md) and [ADRs](adr/README.md)
- [Extension contract](design/extension-contract.md), [skill schema](skill-schema.md), [Skillogy](skillogy.md), [workflow authoring](design/workflow-authoring.md) and [plugin guide](plugin-author-guide.md)
- [Release policy](../RELEASE.md), [changelog](../CHAGELOG.md) and [release evidence](releases/)

## Repository layout

| Path | Purpose |
| --- | --- |
| `packages/` | Python core, framework and SDK |
| `runtime/quantum-agent/` | Rust runtime and server |
| `clients/` | Go launcher, TypeScript CLI, desktop shell and shared libraries |
| `skills/` | External client wrapper skills, separate from runtime knowledge |
| `containers/`, `config/` | Container builds and configuration |
| `scripts/` | Installer and maintenance utilities |
| `benchmark/`, `tests/` | Evaluation and verification |
| `docs/` | Guides and historical records |

The upstream published Python release and source Quantum runtime are distinct. Neither has been independently qualified for this edition. The desktop shell is not part of the upstream OSS installer; the legacy Electron shell is retired.

## Historical and supporting records

- [Archive](archive/README.md), [design](design/), [proposals](proposals/) and [research](research/)
- [Local-first Rust proposal](design/2026-11-16-local-first-rust.md) and [storage research](research/2026-11-16-agent-storage-frameworks.md)
- [Verification](verification/), [validation](validation/), [releases](releases/) and [historical plans](superpowers/)
- [2026-10-27 documentation audit](verification/2026-10-27-main-content-audit.md)

Preserve architecture decisions, evidence and historical attribution. Check references before moving or deleting records.
