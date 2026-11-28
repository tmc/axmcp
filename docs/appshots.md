# Appshots

An appshot captures one running window as escaped accessibility context and an
optional PNG. It records the process instance, exact window, capture interval,
image dimensions, geometry and hash. It does not authorize actions or replace an
existing native observation or action token. Tree indices describe the attachment;
they are not action indices.

## CLI

Install the standalone command from the repository with `go install ./cmd/appshot`.
The examples assume the target app is running. Replace the sample PID and
window ID with those of your target window.

```sh
appshot --app com.apple.TextEdit --image required --output ./example-appshot
axmcp appshot --app 12345 --window-id 678 --image omit
```

Both commands accept the following capture flags.

| Flag | Default | Purpose |
| --- | --- | --- |
| `--app` | Required | Running PID, unique full app name, or bundle identifier |
| `--window-id` | Focused window | Exact window ID |
| `--image` | `auto` | `auto`, `required`, or `omit` |
| `--timeout-ms` | 30000 | Capture deadline in milliseconds, 1–30000 |
| `--max-nodes` | 2000 | Maximum accessibility nodes, 1–10000 |
| `--max-text-bytes` | 262144 | Maximum context bytes, 1024–1048576 |
| `--output` | Unset | New directory for capture artifacts |

The standalone command handles `--help` and `--version` before macgo starts.

Without `--window-id`, capture resolves the focused window once. Capture never
launches or focuses an application and never falls back to a same-title window.

Both commands write version-1 JSON metadata and context to stdout. `--output`
creates a new directory containing `context.txt`, `metadata.json`, and, when
present, `image.png`. The parent must already exist. Export refuses symlink
ancestors and existing destinations. Directories use mode 0700 and files 0600.
The metadata maps the context's opaque image name to `image.png`.

Both capture commands run the signed bundle through macgo's direct-execution
mode, which forwards terminal streams and the capture command's exit status.
Grant Accessibility permission before capture. Use Screen Recording permission
when pixels are required.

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
Screen Recording permission. Revocation, process replacement, retained-window
replacement, and cancellation can invalidate the capture. Both MCP tools and the
CLI check applicable screen permission again before publishing the result.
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

An embedding server can register the primitive tool with
`axmcp.RegisterTools(server, axmcp.WithTools(axmcp.ToolAppshot))`.

## Go API

Import [github.com/tmc/axmcp/appshot](../appshot). On macOS, call
`appshot.Capture(ctx, app, windowID, opts)` to capture a running window.
Pass a zero window ID to select the focused window. Capture requires
Accessibility permission. Including pixels requires Screen Recording permission.

`appshot.WriteContext` writes formatted context to an `io.Writer`. Use
`appshot.Export(dir, result)` for a new private artifact directory, or
`appshot.ExportChecked(ctx, dir, result, check)` to supply a caller-defined
authorization check immediately before publication.

`appshot.ModelInputs(result)` validates a capture and returns an `input_text`
item. If the capture includes a PNG, the next item is an `input_image` data URL
with `detail` set to `original`.

## Context and image delivery

MCP results include structured metadata, a JSON metadata text block,
an escaped `<appshot>` context text block, and an optional PNG image block.
Pixel bytes travel in the image block. The Go API returns them separately
in `Result.PNG`.

Accessibility text is bounded and indexed in preorder. Secure values are omitted
before reading their value attribute. Text-area and web-area content is read only
through the advertised visible character range; unsupported visible-range APIs
omit that content instead of reading an aggregate value. Scroll viewport clipping,
node limits and the final escaped byte limit can omit content or truncate the tree.
This is captured context, not a full document export.
