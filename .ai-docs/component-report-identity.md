# Component identity in reports

`summary`, JSON report sections, `markdown-report`, and `html-report` use the shared
`internal/changecounts.Deduplicate` helper for their counts and change lists.
The helper keeps one change per semantic edit: the JSONPath, property, change
type, and values together. Two edits to one property, such as an enum addition
and removal, stay separate so a breaking change is never hidden.

Composition members added or removed at the same parent path use their source
document, line and column to distinguish branches. Separate members without
locations remain separate. The semantic tree can group several edits in one
line and counts each member in its statistics.

A comparison with support for shared examples reports edits to retained local
example declarations once under `components.examples`. Inline and retargeted
examples remain with their parent. JSON preserves the source and semantic paths,
hashes and use records. Identical observations at the same source position
share one row with an `occurrences` count. An omitted count means one.
Different payloads, source documents, positions or uses remain separate.
Section counts use the same unique edits as the summary.

A use's `effect` describes how the accepted values changed. Its `breaking`
flag also accounts for losing a visible named response field or required
guarantee. A `oneOf` can mask a validation change without preserving that
client guarantee. The comparator keeps `unknown` when proof is incomplete.

For a changed enum member, the comparator checks which alternatives accept
that value on each side. An added member can invalidate a request when two
`oneOf` alternatives now match. A removed member remains valid if another
`anyOf` alternative still accepts it. The report retains an overridden
path parameter edit with effect `unchanged` when every operation replaces it.

An external schema edit keeps its `schemaResource` and resource-relative
path. A local sibling of the reference keeps its own source path and use.
Internal `allOf` wrappers do not appear in that path. Schema `examples`
arrays contain literal values. The report preserves typed encodings even
when the text of the two scalar values is identical.

Doctor reports component additions and removals at `$.components`, with the
category in `property` and the component name in `new` or `original`. Before
deduplication, the helper copies these changes and sets a name-based path, such
as `$.components.schemas['Pet']`. This preserves individual entries within a
category while removing repeated occurrences of the same component change.

The HTML summary, statistics table, history chart, and standard graph change
list use this same list. The raw doctor tree remains intact for the document
view and the separate explorer graph. Machine-readable `report` retains the original engine paths and `changeHash`.
Located edits also carry `impactHash`, a SHA-256 digest of the resource, semantic
path, reference, edit type, property, values, typed encodings and ordered use
outcomes. Source coordinates do not affect this digest. Parameter locations
and names identify a use even if its array index changes.
When two parameters share a name, the normalized path includes the location,
for example `parameters['header=amount']` and `parameters['query=amount']`.
A unique name keeps its existing path. `rawPath` retains the array index.

A composition addition or removal includes the canonical branch in
`newEncoded` or `originalEncoded`. This includes the authored `$ref` when
present. Two different members of the same union can have identical paths
and properties. Use their typed values to distinguish them. Reordering a
mapping or moving it to another line preserves its impact identifier.

`HashedChange` retains its original three fields. The cloned change holds
the occurrence count. Read a missing `occurrences` as one when counting raw
observations. Count the entries in `uses` for affected contract locations.

Use-aware comparison emits one `uses` list per edit. Each entry includes a JSON
Pointer, provider input or output, effective change, source locations and the
default breaking verdict for that use. A rule override can change the edit's
final verdict. The summary counts the edit once.

The canonical Petstore fixture has 45 distinct changes and 21 breaks.
The previous comparator (libopenapi v0.45.5) reported 19 breaks. The two
additional breaks are new response values for `Order.status` and `Pet.status`.
The component section has 10 changes and 5 breaks.
`cmd/component_report_test.go` covers additions and removals
across component categories through HTML, summary, and Markdown reports.

## Direct JSON reports on large OpenAPI files

After flattening a nonempty comparison, the CLI releases the parsed inputs
and the Doctor graph. At 2 MiB or more of combined root input it runs one
garbage collection before encoding. This lets the JSON buffers reuse the
graph's memory. Small reports, unchanged inputs, history and other commands
keep their existing collection schedule. The output fields and hashes stay
the same.

For a direct comparison with distinct root bytes at the same size threshold,
the CLI builds the original model while Doctor walks the revised model.
It waits for the walk before comparison or cleanup, including when the
original fails to build. Identical roots still check for external references.

Once both builders finish, direct comparisons that used the parallel walk
sample Go heap object bytes. At 1 GiB or above, a collection reclaims
temporary builder data before comparison. This check runs before acquiring
the rule lock. It does not change the Go memory limit or GC percentage.

For large direct inputs with separate configurations, the CLI can parse
the modified OpenAPI JSON root while it parses the original. A root marker
only selects the scheduling path. The native parser validates the input.
Original errors keep priority. Explicit schemas, directory reads and
schema fallback keep their original order.
