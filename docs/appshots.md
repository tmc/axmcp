# Appshots

An appshot captures one running window as escaped accessibility context and an
optional PNG. It records the process instance, exact window, capture interval,
image dimensions, geometry and hash. It does not authorize actions or replace an
existing native observation or action token. Tree indices describe the attachment;
they are not action indices.

The [conformance ledger](appshots-conformance.md) separates tested permission
gates from remaining qualification work. See the
[review findings](appshots-validation.md#review-findings) for the reproduced
post-serialization defect and its regression-backed repair.

## CLI

```sh
axmcp appshot --app com.example.app --image required --output "$HOME/tmp/example-appshot"
axmcp appshot --app 12345 --window-id 678 --image omit
```

`--app` accepts a running PID, unique full application name or bundle identifier.
Without `--window-id`, capture resolves the focused window once. Capture never
launches or focuses an application and never falls back to a same-title window.

The command writes version-1 JSON metadata and context to stdout. `--output`
creates a new directory containing `context.txt`, `metadata.json`, and, when
present, `image.png`. The parent must already exist. Export refuses symlink
ancestors and existing destinations; directories use mode 0700 and files 0600.
The metadata maps the context's opaque image name to `image.png`.

## MCP

Use `ax_appshot` on axmcp's primitive surface:

```json
{"app":"com.example.app","window_id":678,"image":"auto","timeout_ms":30000}
```

On computer-use-mcp's native surface, discover and select a window first, then
call `native_appshot` with that connection's retained `target_handle`:

```json
{"target_handle":"HANDLE","image":"required"}
```

Native capture requires application approval and Accessibility permission. The
primitive tool requires Accessibility permission. Pixel capture also requires
Screen Recording permission. The target contract requires revocation, process
replacement, retained-window replacement and cancellation to discard the result;
final screen-permission gates now cover both MCP tools and CLI publication.
Native discovery and selection
can operate without Screen Recording permission.

Both tools accept `image`, `timeout_ms`, `max_nodes` and `max_text_bytes`:

| Option | Default | Accepted values |
| --- | --- | --- |
| `image` | `auto` | `auto`, `required`, `omit` |
| `timeout_ms` | 30000 | 1–30000 |
| `max_nodes` | 2000 | 1–10000 |
| `max_text_bytes` | 262144 | 1024–1048576 |

`omit` captures text only. `required` fails when pixels are unavailable. `auto`
may return text with an image-unavailable warning, but never downgrades identity,
authorization, unstable-capture or resource-limit failures. Unknown fields, mixed
selectors, null values and explicit zero limits are rejected.

## Context and image delivery

Results include structured metadata, JSON metadata text, escaped `<appshot>`
context text and an optional MCP PNG image block. JSON never embeds image bytes.
`internal/appshot.ModelInputs` validates the result and emits `input_text` plus
an optional `input_image` data URL with `detail: original`. It supports clients
that retain structured content and clients that retain only JSON text and image
blocks. Examples and MCP fixture tests exercise both paths without an API call.

Accessibility text is bounded and indexed in preorder. Secure values are omitted
before reading their value attribute. Text-area and web-area content is read only
through the advertised visible character range; unsupported visible-range APIs
omit that content instead of reading an aggregate value. Scroll viewport clipping,
node limits and the final escaped byte limit can omit content or truncate the tree.
This is captured context, not a full document export.

The implementation does not install a desktop composer, attachment animation or
global shortcut. Those optional client capabilities are described separately in
the [specification](appshots-spec.md). See [validation](appshots-validation.md)
for native evidence and unqualified hardware cases.

The `appshot` CLI runs the signed bundle through macgo's direct-execution mode,
which forwards terminal streams and the capture command's exit status. It does
not prompt for capture permissions. Existing permission setup uses its usual
LaunchServices path; captures require effective Accessibility and, for required
images, Screen Recording access. Direct-execution permission behavior is qualified
on the recorded host, not every macOS installation.
