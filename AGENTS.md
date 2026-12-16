# AGENTS.md

Instructions for the AI agents that work in this project.

<!-- melaio:corrid -->
## Correlation IDs (screens, APIs, docs)

Every screen and every API endpoint has one stable ID, and every place that is about it names that ID: the code, the docs, specs, tasks, commits and the running app in dev builds. When you are told about a screen or an endpoint, search for its ID first instead of guessing from names or paths.

### Format

- Screen: `SCR-<AREA>-<NAME>`, e.g. `SCR-ORDER-LIST`, `SCR-ORDER-DETAIL`.
- Endpoint: `API-<AREA>-<ACTION>`, e.g. `API-ORDER-CANCEL`.
- Upper-case letters, digits and `-` only. An ID is never renamed or reused: when a screen or endpoint goes, its ID is retired.

### Where the ID is written

- Screen: its root element has `data-screen-id="SCR-…"`, and its file has a `SCR-…` comment near the top.
- Endpoint: its route registration or handler has an `API-…` comment; the client function that calls it has the same comment.
- Docs: a screen's or endpoint's document has `id: SCR-…` / `id: API-…` in its frontmatter. A screen's document lists the `API-…` IDs it calls; an endpoint's document lists the `SCR-…` IDs that call it.
- Specs, tasks, commit messages and questions name the ID whenever they talk about a screen or an endpoint.

### Dev builds show it, release builds don't

- In a dev build each screen shows a small badge with its `SCR-…` in a corner, keeps `data-screen-id` in the DOM, and the server answers each endpoint with an `X-Api-Id: API-…` header, so a screenshot, the DOM or the network log tells at once which screen and endpoint they show.
- A release build shows none of them: the badge, the attribute and the header are behind the build's dev flag (`import.meta.env.DEV`, `process.env.NODE_ENV !== "production"`, a build tag), never shipped to users.

### When you work

- Adding a screen or an endpoint: give it a new ID that no file uses yet and write it in every place above.
- Changing one: keep its ID; update the documents that list it.
- An ID you can't find in the project: say so and ask, don't guess which screen or endpoint was meant.
<!-- /melaio:corrid -->

## Open source

This repository is public under `AGPL-3.0-only`. Strangers read everything committed here.

- Write code, comments, commit messages, `README.md`, `CONTRIBUTING.md`, `SECURITY.md` and `docs/` in English. Specs under `specs/` and design mockups under `design/` may be in Vietnamese; they are local only (git-ignored) and must never be committed or pushed.
- Never commit secrets, internal hostnames, real user data, or code copied from private repositories. Describe the wire protocol in `docs/api/` (one document per `API-…`), so that contributors don't need access to private repositories. A story that adds or changes an endpoint writes or updates that endpoint's document; the story isn't done without it.
- Every Go file starts with `// SPDX-License-Identifier: AGPL-3.0-only`.
- A new dependency must have an AGPL-compatible license (MIT, BSD, Apache-2.0, ISC, MPL-2.0, LGPL), and its pull request must say why it is needed.
- Keep `README.md` (configuration table) and `.env.example` in sync with the configuration the code reads.
- Commits follow Conventional Commits and are signed off (`git commit -s`, DCO). See `CONTRIBUTING.md`.
- Every feature and every change of behaviour ships with an end-to-end test in the same change: a spec in `web/e2e/` for the console and the web vault, a check in `scripts/image-test.sh` for the image, or a case in the extension's `scripts/e2e-selfhost.mjs` for what the extension does against this server. A fix adds the case that would have caught the bug. The extension's `pnpm release` runs them all.
