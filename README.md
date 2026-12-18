![logo](openapi-changes-logo.webp)

[![discord](https://img.shields.io/discord/923258363540815912)](https://discord.gg/x7VACVuEGP)
[![GitHub downloads](https://img.shields.io/github/downloads/pb33f/openapi-changes/total?label=github%20downloads&style=flat-square)](https://github.com/pb33f/openapi-changes/releases)
[![npm](https://img.shields.io/npm/dm/@pb33f/openapi-changes?style=flat-square&label=npm%20downloads)](https://www.npmjs.com/package/@pb33f/openapi-changes)
[![Docker Pulls](https://img.shields.io/docker/pulls/pb33f/openapi-changes?style=flat-square)](https://hub.docker.com/r/pb33f/openapi-changes)

# OpenAPI Changes

## The world's **_most powerful and complete_** OpenAPI diff tool.

`openapi-changes` lets you inspect what changed in an OpenAPI, AsyncAPI 3.x, or JSON Schema Draft 2020-12 document between two files,
between git revisions of the same file, across local git history, or directly from a GitHub-hosted file URL.

It can render the same semantic change model as:

- an interactive terminal UI
- a terminal summary
- a machine-readable JSON report
- a markdown report
- a self-contained offline HTML report

It works well for local exploration, CI/CD checks, release notes, and API review workflows.

---

## Read change reports

`report` includes every affected input and output in `uses`. For large
documents, `--uses summary` gives totals, breaking counts and effects by
direction. The offline HTML report uses this mode by default. Both commands
accept `--uses all`, `--uses summary` and `--uses none`. The choice affects
output size only. Every mode checks all uses.

```sh
openapi-changes report --uses summary before.yaml after.yaml
openapi-changes html-report --uses all before.yaml after.yaml
```

Read `reportSummary` as a map. External resources, resource fragments and
`extensions` can have their own sections. Sum all sections to count edits.
Identical observations of one edit can share a row with `occurrences`.
An edit with a nonempty `path` has an `impactHash` that remains stable when
only its line number changes.

## Compare JSON Schemas

Supply a pair of schemas to any of the five commands. A Draft 2020-12 `$schema` declaration selects the schema engine.
Pass `--schema` for an unmarked object or boolean.

```sh
openapi-changes summary sample-specs/json-schema/before/customer.json sample-specs/json-schema/after/customer.json
openapi-changes report --schema HEAD~1:schemas/customer.yaml HEAD:schemas/customer.yaml
```

The Customer example adds `id` to `required`. The report records one breaking change at `$.required`.
The `schemaResource` field identifies the defining schema. The console and the offline HTML report open the source
that owns the change, including referenced files. Use the `schemaRules` configuration section for schema policy.

### Compare schema collections

Pass two local directories with `--schema`. The CLI reads JSON and YAML files recursively and registers each
resource before resolving references. It skips symbolic links, `node_modules`, and any directory whose name starts
with a dot. Every other JSON or YAML file is read as a schema, so keep the directory to schemas only. An empty
directory is a valid snapshot.

```sh
openapi-changes html-report --schema --report-file changes.html \
  sample-specs/json-schema/collections/before sample-specs/json-schema/collections/after
```

Order and Invoice both reference Money in this example. Raising the minimum currency length from 2 to 3 produces
one breaking change at `$.properties.currency.minLength`. The graph shows both references. The source view
opens line 9 of `money.json`. Run the same pair with `report` for JSON or `markdown-report --include-diff`
for the file diff.

## AsyncAPI has landed

Event-driven APIs break too. They just do it quietly, in a consumer nobody remembers subscribing to that topic.

`openapi-changes` now speaks **AsyncAPI 3.x** natively. Same commands, same reports, same time machine.

```sh
openapi-changes summary previous-asyncapi.yaml asyncapi.yaml
openapi-changes report HEAD~1:asyncapi.yaml HEAD:asyncapi.yaml
openapi-changes html-report --report-file changes.html previous-asyncapi.yaml asyncapi.yaml
```

The format is detected from the document, including across git history and revision-scoped references. Both sides of
a comparison must use the same format, and AsyncAPI 2.x is not supported.

Existing rule files keep their OpenAPI meaning. To configure both engines, use named sections:

```yaml
openapiRules:
  info:
    description:
      modified: false
asyncapiRules:
  channel:
    address:
      modified: false
schemaRules:
  schema:
    type:
      modified: false
```

**[Read the AsyncAPI docs >](https://pb33f.io/openapi-changes/asyncapi/)**

## How is it the 'most powerful and complete?'?

openapi-changes gives you the power to view all changes between two OpenAPI contracts, and over time in every which
way you can possibly think of. Graphs, trees, lists, diffs, JSON, mark down.

Has no network dependencies at all. Runs 100% offline, including the HTML report.

---

## Install with Homebrew

```bash
brew install pb33f/taps/openapi-changes
```

## Install with npm or yarn

```bash
npm i -g @pb33f/openapi-changes
```

If you prefer yarn:

```bash
yarn global add @pb33f/openapi-changes
```

## Install with cURL

```bash
curl -fsSL https://pb33f.io/openapi-changes/install.sh | sh
```

## Install or run with Docker

```bash
docker pull pb33f/openapi-changes
```

Docker images are available for both `linux/amd64` and `linux/arm64`.

The published image configures Git to trust mounted repositories, so local git-history commands work without requiring extra `safe.directory` setup inside the container.

To run a command, mount the current working directory into the container:

```bash
docker run --rm -v $PWD:/work:rw pb33f/openapi-changes summary . sample-specs/petstorev3.json
```

To run the interactive `console` through Docker, allocate a TTY with `-it`:

```bash
docker run --rm -it -v $PWD:/work:rw pb33f/openapi-changes console . path/to/openapi.yaml
```

## Verify the install

Print the installed version:

```bash
openapi-changes version
```

---

### Summary view

![](./.github/assets/summary.gif)


### A full terminal UI

Comes in multiple themes! PB33F (Dark), Roger Mode (Light) and Tektronix (Retro Dark)

![](./.github/assets/console.gif)


### Powerful HTML report with no rival.

A self-contained, offline HTML report with interactive timeline, change explorer graph, diff views, and more.

#### Timeline overview with change history chart

![](./.github/assets/timeline-overview.png)

#### Interactive explorer graph

![](./.github/assets/timline-explorer.png)

![](./.github/assets/explorer-deletion.png)

#### Change report breakdown

![](./.github/assets/change-report.png)

![](./.github/assets/change-list.png)

#### Side by side, focused, unified or inline diffing

![](./.github/assets/file-diff.png)

![](./.github/assets/focus-diff.png)

#### Roger mode (monochrome light theme)

![](./.github/assets/roger-mode-explorer.png)

![](./.github/assets/roger-mode-items.png)

#### Tektronix mode (green monochrome)

![](./.github/assets/tektronix.png)

---

## Comparing git revisions

Compare a file at different git revisions without checking out branches:

```bash
openapi-changes summary HEAD~1:openapi.yaml ./openapi.yaml
openapi-changes html-report main:api/openapi.yaml feature-branch:api/openapi.yaml
```

The `revision:path` syntax works with any git ref -- branches, tags, `HEAD~N`, commit SHAs.
The path is relative to the repository root. This works with all commands and supports
multi-file specs with `$ref` references resolved from the same revision.

---

## Documentation

### [Quick Start Guide 🚀](https://pb33f.io/openapi-changes/quickstart/)

Full docs: https://pb33f.io/openapi-changes/

- [Installing openapi-changes](https://pb33f.io/openapi-changes/installing/)
- [Comparing AsyncAPI specifications](https://pb33f.io/openapi-changes/asyncapi/)
- [Configuring breaking changes](https://pb33f.io/openapi-changes/configuring/)
- [Command arguments](https://pb33f.io/openapi-changes/command-arguments/)
- Commands:
  - [`console`](https://pb33f.io/openapi-changes/console/)
  - [`summary`](https://pb33f.io/openapi-changes/summary/)
  - [`report`](https://pb33f.io/openapi-changes/report/)
  - [`markdown-report`](https://pb33f.io/openapi-changes/markdown-report/)
  - [`html-report`](https://pb33f.io/openapi-changes/html-report/)
  - [`completion`](https://pb33f.io/openapi-changes/completion/)
  - [`version`](https://pb33f.io/openapi-changes/version/)
- [About openapi-changes](https://pb33f.io/openapi-changes/about/)

---

## Build from source

`openapi-changes` currently requires Go `1.26.10+`. The npm installer requires Node.js `20+`.

The report UI uses Node.js `24.15+` in the Node 24 release line. Run `npm ci`,
`npm run typecheck`, `npm test`, and `npm run build` in `html-report/ui` after
dependency changes. Commit the full and lite bundles in `build/static` so
`go install` embeds the same patched code. Mermaid stays on the supported 11.x
line; its KaTeX override supplies the patched trust checks.

Use the pb33f-maintained `go-yaml`, `testify`, and `jsonschema/v6` modules.
Validate Go dependency updates with `GOWORK=off` to avoid local workspace replacements.

Terminal Markdown reports wrap long table content and use clickable links in
terminals that support OSC 8 hyperlinks.

```bash
git clone https://github.com/pb33f/openapi-changes.git
cd openapi-changes
go build -o bin/openapi-changes .
```

Or use `make`:

```bash
make
```

---

## Command overview

The current command surface is:

- `console` for the interactive terminal UI
- `summary` for fast terminal and CI output
- `report` for machine-readable JSON
- `markdown-report` for shareable markdown output
- `html-report` for the interactive offline browser report
- `completion` for shell completion scripts
- `version` for raw build version output

Run `openapi-changes --help` or `openapi-changes <command> --help` for the live CLI surface.

### Terminal themes

The terminal-facing commands support multiple presentation modes:

- `--no-color` for the light Roger monochrome theme
- `--roger-mode` as an alias for `--no-color`
- `--tektronix` for the green monochrome terminal theme

See the [command arguments docs](https://pb33f.io/openapi-changes/command-arguments/) for the full shared flag set.

---

## Custom breaking rules configuration

`openapi-changes` supports configurable breaking-change rules via `changes-rules.yaml`.

### Use an explicit config file

```bash
openapi-changes summary -c my-rules.yaml old.yaml new.yaml
```

### Or let it auto-discover the default config file

```bash
openapi-changes summary old.yaml new.yaml
```

Default lookup locations:

1. `./changes-rules.yaml`
2. `~/.config/changes-rules.yaml`

### Example

```yaml
pathItem:
  get:
    removed: false
  post:
    removed: false
  put:
    removed: false
  delete:
    removed: false

schema:
  enum:
    removed: false

parameter:
  required:
    modified: false
```

Each rule supports:

- `added`
- `modified`
- `removed`

For the full rules reference and more examples, see the
[configuration docs](https://pb33f.io/openapi-changes/configuring/).

---

See the full docs at https://pb33f.io/openapi-changes/

## GitHub pull requests

Use the [lightweight GitHub Action](GITHUB_ACTION.md) for a compact job summary,
full report artifacts, and a breaking-change check.
