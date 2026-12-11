# Contributing to Melaio Vault Server

Thank you for helping! This document explains how work is planned, written and
reviewed here. Everyone taking part follows our
[Code of Conduct](CODE_OF_CONDUCT.md).

## Before you start

- **Security issues:** don't open an issue. Follow [SECURITY.md](SECURITY.md).
- **Bugs:** open an issue with the bug template and include the server version,
  the database (SQLite or PostgreSQL) and the steps to reproduce.
- **Features:** open an issue first. A feature needs a spec, or a story in an
  existing spec, before code (see below).

## Spec-driven development

Every change of behaviour starts from a spec under [`specs/`](specs). The format
is in [`specs/README.md`](specs/README.md).

- A spec stays `draft` until a maintainer approves it. Don't build a draft.
- Each story has acceptance criteria (`AC1`, `AC2`, …). A pull request names the
  story it implements (`US-…`) and shows evidence for each criterion it ticks:
  a test, or a command and its output.
- Only a maintainer marks a story `done`.

## Compatibility is the product

The Melaio clients (browser extension, web vault, desktop app) must work against
this server without changes. A pull request that touches an endpoint must keep
its path, headers, JSON shape, status codes and error messages. A pull request
that adds an endpoint also adds its document in `docs/api/` (one file per
`API-…`), and one that changes the protocol updates that document and the
contract tests.

## Screen and endpoint IDs

Every screen and endpoint has a stable ID (`SCR-…`, `API-…`). It is written in
the code, the docs, the specs and the commits. See
[AGENTS.md](AGENTS.md#correlation-ids-screens-apis-docs). Never rename or reuse
an ID.

## Code

- Go 1.25 or newer. Run `gofmt`, `go vet ./...` and `go test -race ./...`
  before pushing; CI runs them too.
- Every Go file starts with the license header:

  ```go
  // SPDX-License-Identifier: AGPL-3.0-only
  ```

- Code, comments, commit messages and documentation are written in English.
  Specs may be written in Vietnamese.
- Prefer the standard library. A new dependency must have a license compatible
  with AGPL-3.0 (MIT, BSD, Apache-2.0, ISC, MPL-2.0, LGPL), and the pull
  request must say why it is needed.
- Never log secrets: tokens, passwords, ciphertext, wrapped keys or recovery
  blobs.
- Keep `README.md` and `.env.example` in sync with the configuration the code
  reads.

## Commits and pull requests

- Use [Conventional Commits](https://www.conventionalcommits.org):
  `feat(vault): …`, `fix(pair): …`, `docs: …`. Name the story or endpoint ID
  when there is one.
- Sign off every commit ([Developer Certificate of
  Origin](https://developercertificate.org)) with `git commit -s`. This
  certifies that you wrote the change, or have the right to submit it under the
  project's license.
- Keep pull requests small and focused on one story. Fill in the pull request
  template.

## License

By contributing, you agree that your contributions are licensed under the
[AGPL-3.0-only](LICENSE) license of this project.

### Contributor License Agreement

Besides the DCO sign-off, every contributor from outside Melaio signs a
Contributor License Agreement (CLA) once, before their first pull request is
merged. The CLA lets Melaio also offer the project under other licenses, which
funds a separately licensed module for larger teams (see the README). Your
contribution stays available under AGPL-3.0-only. A bot asks you to sign on
your first pull request; until the CLA is in place, pull requests from outside
contributors are not merged.
