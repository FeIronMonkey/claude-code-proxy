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

Add `Filters *FiltersConfig \`yaml:"filters"\`` to the top-level `Config` struct (pointer so nil = disabled; zero-value struct cannot be used as a nil guard).

---

### 2. New package: `internal/filter/filter.go`

Single exported function:

```go
func Apply(req *model.AnthropicRequest, cfg *config.FiltersConfig) *model.AnthropicRequest
```

Returns a copy of `req` with mutations applied. Never modifies the original.

**Copy semantics:** `Tool` and `AnthropicSystemMessage` are value types, but the slice backing arrays are shared by a naive struct copy. Before mutating, deep-copy the affected slices:

```go
out := *req                                      // copy scalar fields
out.Tools = make([]model.Tool, len(req.Tools))
copy(out.Tools, req.Tools)                       // own copy of slice elements
out.System = make([]model.AnthropicSystemMessage, len(req.System))
copy(out.System, req.System)
```

String fields on `Tool` and `AnthropicSystemMessage` are immutable in Go, so element-level copy is sufficient.

`out.Messages` must also be deep-copied before any cache-control mutation, because `AnthropicMessage.Content` is `interface{}` and its underlying `[]interface{}` slice (and each `map[string]interface{}` element) is shared with the original struct. Add:

```go
out.Messages = make([]model.AnthropicMessage, len(req.Messages))
copy(out.Messages, req.Messages)
```

For the cache-control injection, construct a new map instead of mutating the existing one to avoid corrupting the shared original:

```go
newMap := make(map[string]interface{}, len(m)+1)
for k, v := range m { newMap[k] = v }
newMap["cache_control"] = map[string]string{"type": "ephemeral"}
blocks[lastIdx] = newMap
```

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

Content in `AnthropicMessage.Content` is `interface{}`. After JSON unmarshaling it is `[]interface{}` where each element is `map[string]interface{}`. System-reminder blocks have `"type": "text"` and a `"text"` value starting with `<system-reminder`. Concrete pattern:

```go
for msgIdx, msg := range out.Messages {
    if blocks, ok := msg.Content.([]interface{}); ok {
        lastIdx := -1
        for i, b := range blocks {
            m, ok := b.(map[string]interface{})
            if !ok { continue }
            if typ, _ := m["type"].(string); typ != "text" { continue }
            if txt, _ := m["text"].(string); strings.Contains(txt, "<system-reminder") {
                lastIdx = i
            }
        }
        if lastIdx >= 0 {
            m := blocks[lastIdx].(map[string]interface{})
            newBlocks := make([]interface{}, len(blocks))
            copy(newBlocks, blocks)
            newMap := make(map[string]interface{}, len(m)+1)
            for k, v := range m { newMap[k] = v }
            newMap["cache_control"] = map[string]string{"type": "ephemeral"}
            newBlocks[lastIdx] = newMap
            out.Messages[msgIdx].Content = newBlocks
        }
    }
}
```

The Anthropic API limit of 4 cache breakpoints per request means only the last `<system-reminder>` block should receive `cache_control` (not all of them).

---

### 3. Wire filtering into the `Messages` handler (`internal/handler/handlers.go`)

**Handler struct and constructor:** Add `filtersConfig *config.FiltersConfig` to the `Handler` struct and update `New(...)` to accept it:

```go
type Handler struct {
    // ... existing fields ...
    filtersConfig *config.FiltersConfig
}

func New(upstream provider.Provider, storageService service.StorageService, logger *log.Logger, upstreamURL string, filtersConfig *config.FiltersConfig) *Handler {
    conversationService := service.NewConversationService()
    return &Handler{
        upstreamProvider:    upstream,
        storageService:      storageService,
        conversationService: conversationService,
        upstreamURL:         upstreamURL,
        logger:              logger,
        filtersConfig:       filtersConfig,
    }
}
```

**Wiring in `Messages()`:** Insert the filter block after the `json.Unmarshal` call that populates `req` and before the `requestID := generateRequestID()` line that follows it — do not place it after `requestLog` construction. Apply filters and replace `r.Body` so `ForwardRequest` sends the filtered bytes. `ForwardRequest` calls `originalReq.Clone(ctx)` which reads from `r.Body`; replacing `r.Body` here is the correct intercept point.

```go
if h.filtersConfig != nil {
    filtered := filter.Apply(&req, h.filtersConfig)
    req = *filtered
    filteredBytes, _ := json.Marshal(req)
    r.Body = io.NopCloser(bytes.NewReader(filteredBytes))
    r.ContentLength = int64(len(filteredBytes))
    r.Header.Set("Content-Length", strconv.Itoa(len(filteredBytes)))
}
```

Insert this block **before** `requestLog := &model.RequestLog{...Body: req...}` so that `requestLog.Body` records the *filtered* request (what was actually forwarded). The original unfiltered body remains accessible via context (`BodyBytesKey`) for any diagnostic use.

No changes needed to `AnthropicProvider.ForwardRequest`.

---

### 4. Logging

Log a single summary line per request when any filtering is applied:

```
🔧 Filters applied: removed tools=[Workflow, DesignSync], trimmed=[Bash], removed system sections=[# auto memory]
```

Log at `INFO` level using the handler's existing `h.logger`.

---

### 5. `main.go` wiring

**Prerequisite:** `cfg.Filters` requires the `Filters *FiltersConfig` field to exist on the top-level `Config` struct (see section 1). Add that field to `config.go` before editing `main.go`; without it, `cfg.Filters` is a compile-time error.

Pass `cfg.Filters` (a `*config.FiltersConfig`) into the updated `handler.New(...)`. No other changes needed.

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
| `proxy/internal/filter/filter.go` | New package — `Apply()` function; import path: `github.com/seifghazi/claude-code-monitor/internal/model` (singular, not `models`) |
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
