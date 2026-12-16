# Document and schema comparisons

One command family supports OpenAPI, AsyncAPI 3.x, and standalone JSON Schema Draft 2020-12. `model.ParseSpecification`
uses libopenapi's strict YAML/JSON parser once, checks the root version marker,
and transfers the parsed AsyncAPI tree to libasyncapi. Mixed formats, ambiguous
markers, unsupported AsyncAPI versions and partial AsyncAPI models fail clearly.

The stack uses libopenapi's default YAML alias expansion limit. It remains
enabled for both formats. Excessive alias expansion fails during loading; normal
aliases retain bounded HTML previews. Doctor tests opt in to trusted excessive
aliases through libasyncapi to exercise graph bounds independently of this limit.

`cmd.runChangerator` selects doctor's native engine. Both engines return the
existing change primitives and node graph. Commands share count, flattening,
rendering, exit-code and report-file code. Native OpenAPI `Commit.Changes` remains
available; `Commit.AllChanges` selects the additive neutral report when present.

## Policy

Existing unscoped rule files remain OpenAPI-only. A combined file has optional
`openapiRules`, `asyncapiRules`, and `schemaRules` sections. The last section
configures standalone JSON Schemas and schemas embedded in AsyncAPI; it does not change OpenAPI policy.
Unknown sections are rejected. Rules are merged into fresh defaults. The CLI's
shared breakingrules lock covers the entire delegated comparison and restores
defaults afterwards, including comparisons without a custom policy.

## Source and resource ownership

Direct file, URL and revision inputs use the same source loader for both formats.
For an AsyncAPI payload that references an external schema, changes to its
`required` list appear under the payload in `summary`. The JSON report records
the external file and source line for each added or removed entry.
Local revision references use GitRevisionFS. GitHub references use that virtual
filesystem with doctor's GitHub file service, pinned to the same commit SHA.
The working tree is never used to supply a historical sibling reference.

Canonical history loading retains source bytes and configuration factories.
Batch reports keep a two-document model window and reuse adjacent revisions.
Malformed predecessor inputs are bypassed; selected baseline bytes and revision
identity are preserved. Failed candidate revisions still reach the existing
warning and JSON `metaData.partial/skippedCommits` handling. A successful
unchanged pair counts as success. The console disables idle model retention;
its existing bounded result cache owns and releases each comparison pair.
The console stores only scalar total/breaking counts outside that cache. Counts
appear after a revision is visited and survive graph eviction; unvisited and
baseline-only revisions show `-`, while unchanged comparisons show zero.
Summary and console validate lazy first revisions before reporting that no prior
version exists. A malformed first revision fails instead of reporting no changes.

The JSON flattening boundary drops model-only object pointers and copies only
commit metadata. It preserves semantic paths, rawPath when normalized, and the
raw versus deduplicated count distinction. Reports add a `specification` object
with `kind`, `originalVersion`, and `modifiedVersion`; direct reports continue
to omit synthetic git metadata. HTML items have the same additive metadata and
retain the unpruned graph for the document and explorer views.

The shared UI renders native AsyncAPI document labels and send/receive actions.
Action badges use `--primary-color` for send and `--terminal-text` for receive,
matching the method badge palette, with vertically centered badges and spaced labels in the
document tree, explorer, and detail views. Cowboy's shared external
`native-labels.css.ts` supplies these rules in each component's shadow root,
using Cowboy palette tokens directly instead of inline Shoelace color overrides.
Channels use hash icons in the document tree and explorer. Icons are embedded
in the offline report bundle. The UI installs Cowboy Components from the public
npm registry. See [package.json](../html-report/ui/package.json) for the pinned version.

HTML and Markdown use doctor's native AsyncAPI report traversal with the same
section levels, object headings, separators and change formatting as OpenAPI.
Channels also use the hash icon in the report statistics. JSONPaths remain
machine identities; the human report uses object names and nested message,
payload, variable, tag and example labels.

Both serialized graphs include parent-child edges with stable IDs. The explorer
filters those edges with its changed-node tree, so every retained child stays
connected. Reference edges preserve authored targets. Shared definition edits
appear once in node timelines and detail rows; distinct edits to a property
remain visible. The native machine-readable change list remains raw.

Change-view card dimensions include the header, changed child rows and extension
metadata. Change-count badges remain below the card; they do not add an empty
body row or widen child rows. Operation widths include native action labels.
Change-view rows center icons, chevrons, badges and labels within each 25px row.
Extension counts remain right-aligned; change annotations align with the card's
left edge in both regular Doctor and change views.
SVG node wrappers permit decoration overflow so selected borders do not clip
the annotation badges or active arrow. The explorer viewport remains clipped.

## Build runtime

CI and publication read Node 26.13.0 from the root `.nvmrc`, matching Cowboy
Components. The Docker UI builder pins the same version in its Node image.
The report UI lockfile retains its Mermaid, UUID, and KaTeX
overrides; dependency overrides in Cowboy do not propagate to consumers.
Rebuild both embedded bundles whenever the Cowboy pin or build dependencies
change. Use the locked public npm package when rebuilding these assets.

## Verification

Keep the canonical petstore totals unchanged: summary 45 changes / 19 breaking;
components 10/3 in both summary and raw JSON. Run cmd and full Go suites, race checks
on dispatch/policy/history, and command smoke checks. Compare
`BenchmarkOpenAPIReport` against the base branch with the same Go toolchain and
hardware; use `-benchmem` and multiple samples. The model-window test verifies
that 30 adjacent revisions parse once each and retain at most two idle models.

## Standalone JSON Schema

All five commands accept Draft 2020-12 JSON Schemas. A root with the supported `$schema` declaration selects
this engine automatically. `--schema` also accepts unmarked JSON and YAML objects, `true`, and `false`.
Both sides must have the same native format. Unsupported dialects, unresolved references, duplicate resource IDs,
and unsupported dynamic references return errors with source details.

`model.ParseInput` and `HistoryWindow.AcquireInput` carry a single native model through direct comparisons and history.
The Git and GitHub loaders give each schema its revision filesystem. Equal root bytes can still have different
referenced content. The global `schemaRules` policy lock covers the native comparison. Explicit property rules
override the default widening and narrowing classification. `libasyncapi` continues to compare embedded payloads.

A schema change has a defining `schemaResource`, a resource-relative JSONPath, and available source locations in
`context.originalDocument` and `context.modifiedDocument`. Matched resources carry both filenames, including when a file moves.
Line and column coordinates identify only the sides where the edited value exists. The console and HTML views
use the filenames for source lookup. The schema hash uses semantic fields, including the resource, so line movement alone
does not change it. The root source is stored once per side. Additional files use the optional `originalSources`
and `modifiedSources` report maps. Renderers request those source views while the result is pinned. Flat reports
retain change values and copied coordinates. The console keeps per-file line tables in its bounded result cache.

For the Customer fixture, the required-list addition has `path = $.required`, `property = required`, and `new = id`.
The human reports show the Customer title, and the flat report groups by its canonical resource ID.
`markdown-report --include-diff` includes the physical file pair that owns the edit.

## JSON Schema collections

`cmd.comparisonMode` selects a direct comparison when both arguments are local directories and `--schema` is set.
The existing repository and file path form selects local Git history. The one-URL GitHub history form is unchanged.

The directory loader enumerates regular `.json`, `.yaml`, and `.yml` files, including uppercase extensions,
using slash-separated relative names. It skips symlinks, `node_modules`, and dot-directories such as `.git`. Every
other member is read as a schema, so a directory should hold schemas only. The library registers every member before
resolving references and matching resources by ID, then by relative file and embedded pointer. Either directory may
be empty. A malformed member aborts that direct comparison with its side and filename. When that member has no
Draft 2020-12 `$schema` declaration, the error also says it does not look like a JSON Schema.

Two directories without `--schema` still select local Git history. That loader reports both arguments as
directories and suggests `--schema`.

A collection produces one report item. The graph has a `Schemas` root. Source lookup keys are the physical member
names, and change paths are local to the resource in `schemaResource`. The summary, compact counts, and Markdown
use the same resource-aware identity as the console and the HTML views. `--include-diff` includes one unified
diff per changed file pair. A moved resource can have different original and modified filenames.

Selecting a reference site in either HTML report shows edits authored at the site and in the definitions reached
through its unchanged references. A changed `$ref` or `$dynamicRef` shows the edit to that keyword at its source.

## OpenAPI report graphs

The CLI builds both OpenAPI models and passes them to the comparator. It builds
the Doctor graph only for the modified model, where Changerator places the edits.
The original model retains its source index for reference resolution and source
locations. The report, summary, HTML, Markdown and console share this comparison.
