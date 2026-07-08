# Request Filtering — Spec

## Goal

Add configurable request filtering to claude-code-proxy that strips specific tool
definitions and system prompt sections from Anthropic API requests before forwarding
to LiteLLM. This enables token cost reduction for tools and prompt sections that are
injected by Claude Code but not needed in a given session context.

See `tmp/token-cost-reduction.md` items C, D, E for the motivating analysis.

---

## Background

Claude Code injects the following into every request body before it reaches the proxy:

- **`tools[]`** — full tool definitions including long descriptions and JSON schemas.
  Top offenders: Workflow (5,215 tokens), DesignSync (2,334 tokens), Monitor (1,621),
  Agent (1,548). Total: ~26,908 tokens. Cached after turn 1 (~10% cost recurring).
- **`system[]`** — array of `AnthropicSystemMessage` objects. The `# auto memory`
  section alone is 2,728 tokens; full system block is ~5,684 tokens.
- **`messages[0]` system-reminder blocks** — agents list (511 tokens), skills list
  (1,346 tokens), CLAUDE.md (812+ tokens). These have no explicit `cache_control`, but
  since they only appear in `msg[0]` (not re-injected each turn), Anthropic's implicit
  prefix caching handles them after turn 1. See revised note on `add_cache_control` below.

The proxy already parses `AnthropicRequest` from JSON in `Messages()` handler before
forwarding. The filtering step should mutate the parsed struct (or the raw JSON) and
re-serialize before forwarding.

---

## What to Build

### 1. Config schema additions (`config.yaml` + `internal/config/config.go`)

```yaml
filters:
  tools:
    remove:           # exact tool name matches
      - "Workflow"
      - "DesignSync"
    trim_description: # shorten description to first N chars, keep input_schema intact
      - name: "Bash"
        max_chars: 200
      - name: "Monitor"
        max_chars: 200

  system:
    remove_sections:  # substring match against AnthropicSystemMessage.Text
      - "# auto memory"

  messages:
    add_cache_control: true   # inject cache_control: {type: ephemeral} onto large
                              # static blocks in msg[0] that lack it
```

Go struct additions in `config.go`:

```go
type FiltersConfig struct {
    Tools    ToolsFilterConfig    `yaml:"tools"`
    System   SystemFilterConfig   `yaml:"system"`
    Messages MessagesFilterConfig `yaml:"messages"`
}

type ToolsFilterConfig struct {
    Remove          []string              `yaml:"remove"`
    TrimDescription []ToolTrimConfig      `yaml:"trim_description"`
}

type ToolTrimConfig struct {
    Name     string `yaml:"name"`
    MaxChars int    `yaml:"max_chars"`
}

type SystemFilterConfig struct {
    RemoveSections []string `yaml:"remove_sections"`
}

type MessagesFilterConfig struct {
    AddCacheControl bool `yaml:"add_cache_control"`
}
```

Add `Filters FiltersConfig` to the top-level `Config` struct.

---

### 2. New package: `internal/filter/filter.go`

Single exported function:

```go
func Apply(req *model.AnthropicRequest, cfg *config.FiltersConfig) *model.AnthropicRequest
```

Returns a shallow copy of `req` with mutations applied. Never modifies the original.

#### Tool filtering

**Remove:** drop any `Tool` where `tool.Name` is in `cfg.Tools.Remove`.

**Trim description:** for any `Tool` where `tool.Name` matches a `TrimDescription` entry,
truncate `tool.Description` to `MaxChars` and append `"…"` if truncated. Leave
`tool.InputSchema` untouched — the model requires it for structured calls.

#### System filtering

**Remove sections:** drop any `AnthropicSystemMessage` where `msg.Text` contains any
string in `cfg.System.RemoveSections`. Match is case-sensitive substring.

Note: `AnthropicRequest.System` is `[]AnthropicSystemMessage`. Each element has a `Text`
field and an optional `CacheControl` field. Claude Code typically sends multiple system
blocks — one per major section. The section header (e.g. `"# auto memory"`) will appear
at the start of the matching block's `Text`.

#### Cache control injection (`messages.add_cache_control`)

**Revised: lower value than originally estimated.**

Observed from captured requests: system-reminder blocks only appear in `msg[0]` — Claude
Code does NOT re-inject them into subsequent user turns. The full `messages[]` array is
replayed on every request (stateless API), so `msg[0]` sits at the same stable prefix
position every turn. Anthropic's implicit prefix caching already handles this after turn 1
without explicit `cache_control`.

Explicit injection would guarantee caching on the very first turn of a session and
marginally reduce cache write cost, but provides no per-turn recurring savings beyond
what implicit caching already delivers.

**Recommendation:** Implement `add_cache_control` as specified (it causes no harm and
guarantees the first-turn cache write), but deprioritize it relative to items C and D.
Reducing the stable prefix size (tools, system blocks) is higher value because it cuts
both cache write cost and cache read cost on every turn of every session.

If implemented: the Anthropic API enforces a hard limit of **4 `cache_control` breakpoints**
per request. Inject only on the last `<system-reminder>` block in `msg[0]` content.

Content in `AnthropicMessage.Content` is `interface{}` — will need runtime type
assertion to `[]interface{}` then per-element map mutation. Use `json.RawMessage`
round-trip if direct mutation is too fragile.

---

### 3. Wire filtering into the `Messages` handler (`internal/handler/handlers.go`)

After parsing `req` and before `h.upstreamProvider.ForwardRequest(...)`:

```go
if h.filtersConfig != nil {
    req = filter.Apply(&req, h.filtersConfig)
}
```

Re-serialize `req` to JSON and replace the request body on the forwarded request.
The `AnthropicProvider.ForwardRequest` currently passes `originalReq` directly (with
its body already consumed and stored in context). The handler needs to reconstruct a
new `*http.Request` with the filtered body, or the provider needs to accept a body
override.

**Recommended approach:** The middleware already restores `r.Body` after reading it into
context (see `middleware/logging.go`). After filtering, re-marshal `req` to bytes, then
replace `r.Body` before calling `ForwardRequest`:

```go
filteredBytes, _ := json.Marshal(req)
r.Body = io.NopCloser(bytes.NewReader(filteredBytes))
r.ContentLength = int64(len(filteredBytes))
r.Header.Set("Content-Length", strconv.Itoa(len(filteredBytes)))
```

No new provider method is needed. The existing `ForwardRequest` clones `r` and will pick
up the replaced body.

Handler also needs access to `filtersConfig` — add `filtersConfig *config.FiltersConfig`
to `Handler` struct, pass from `main.go` via `New(...)`.

---

### 4. Logging

Log a single summary line per request when any filtering is applied:

```
🔧 Filters applied: removed tools=[Workflow, DesignSync], trimmed=[Bash], removed system sections=[# auto memory]
```

Log at `INFO` level using the handler's existing `h.logger`.

---

### 5. `main.go` wiring

Pass `cfg.Filters` into `handler.New(...)`. No other changes needed.

---

## What this does NOT do

- No regex matching for tool/section names — exact name or substring only.
- No response filtering.
- No hot-reload of config — requires proxy restart to pick up filter changes.
- No per-model or per-session filter overrides (can be added later).
- Does not modify `ToolChoice` — in practice Claude Code always sends `tool_choice: auto`
  (never pins a specific tool by name), so removing a tool from `tools[]` is safe without
  touching `tool_choice`.

---

## Files to create/modify

| File | Change |
|---|---|
| `config.yaml` / `config.yaml.example` | Add `filters:` section with examples |
| `proxy/internal/config/config.go` | Add `FiltersConfig`, `ToolsFilterConfig`, etc. |
| `proxy/internal/filter/filter.go` | New package — `Apply()` function |
| `proxy/internal/filter/filter_test.go` | Unit tests |
| `proxy/internal/handler/handlers.go` | Wire filter in `Messages()`, add field to `Handler` |
| `proxy/internal/provider/anthropic.go` | No changes needed |
| `proxy/cmd/proxy/main.go` | Pass `cfg.Filters` to handler |

---

## Token impact (from analysis)

| Filter action | Turn-1 tokens saved | Recurring (cached) |
|---|---|---|
| Remove Workflow + DesignSync | ~7,549 | ~755/turn |
| Remove `# auto memory` system block | ~2,728 | ~273/turn |
| Add cache_control to msg[0] blocks | ~0 | ~0 (already implicitly cached) |
| Trim Bash + Monitor descriptions | ~2,000 est. | ~200/turn |

Combined max impact: ~12,000+ tokens on session start; ~4,500+ tokens/turn ongoing.
