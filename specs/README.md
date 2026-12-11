# Writing a spec in this project

A spec is one folder in the project's specs folder (specs, unless the project's
.melaio/project.json names another), holding a spec.md and one Markdown file
per user story. The Markdown is the source of truth; Melaio only indexes it and
shows it in its workspace.

## spec.md

---
id: P9
title: Nine things
status: draft
---
# P9 — Nine things

One paragraph: the goal.

## Functional requirements

### FR-P9.1 What this group of stories does

- [US-P9.1.1](US-P9.1.1-one.md) (M)

## Non-functional requirements

## Out of scope

- What this spec does not do.

## Decisions

- 2026-11-03 · Question? → Answer.

status is draft (being written, don't build it yet) or approved (the owner
reviewed it; its stories can start).

## One file per story

---
id: US-P9.1.1
title: One
fr: FR-P9.1
persona: USER
priority: M
status: todo
after: [US-P8.2.1]
touches: [internal/thing]
---
# US-P9.1.1 — One

## User story

As a user, I want …

## Acceptance criteria

- [ ] **AC1** What is checked and the result expected.

## Implementation notes

## Required tests

status is todo, doing, review, done or blocked; only the user gives done, so an
agent stops at review. ACs are numbered per story; a tick needs evidence (a
test, a command and its output) recorded in the story's report. The next story
id in an FR is the highest one there plus one.

<!-- melaio:sdd-rules -->
## Rules a draft must keep

spec_check_draft checks these before anything is written; spec_create runs it
too and writes nothing when one fails.

- One new folder specs/<id>-<slug>/ whose id (letters and digits, starting with
  a letter) no other spec folder, archived ones included, already uses.
- spec.md: frontmatter id equal to the folder's id; a title; an "## Out of
  scope" section with at least one line; at most 1100 words.
- 1 to 8 stories, each a US-<spec>.<n>-<slug>.md file whose id starts with
  US-<id>.
- Each story has at least one unticked acceptance criterion, written
  "- [ ] **AC1** …", of at least three words: what is checked and the result
  expected.
- after may name only an earlier story of the same draft.
- A drafted story has status todo.
<!-- /melaio:sdd-rules -->
