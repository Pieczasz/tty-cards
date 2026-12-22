# AGENTS.md

Conventions for coding agents working in this repository. The operational brief -
layer boundaries, the engine/rules contract, the turn clock, the SSH server, the
conventions you are expected to follow - is **[`CLAUDE.md`](CLAUDE.md)**. Read it
first; it is the canonical short form and this file does not repeat it.

| You need | Read |
|---|---|
| The rules you must not break | [`CLAUDE.md`](CLAUDE.md) |
| What every document is for, and the order | [`docs/README.md`](docs/README.md) |
| Contracts, topology, the invariant list | [`docs/architecture.md`](docs/architecture.md) |
| Why a non-obvious thing is the way it is | [`docs/decisions.md`](docs/decisions.md) |
| How to add a game, test and commit norms | [`docs/CONTRIBUTING.md`](docs/CONTRIBUTING.md) |
| Commands | [`README.md`](README.md) |
| Ports, configuration, deployment | [`docs/operations.md`](docs/operations.md) |

Three habits that matter more here than the average repo:

1. **Every fix ships a test that fails on the old code.** Not one that passes after.
2. **Do not raise a `.golangci.yml` threshold to land a change.** Split the function.
3. **Almost no comments.** A name or a small function says it instead. If a guard
   is unreachable, delete it - do not document it as defence.
