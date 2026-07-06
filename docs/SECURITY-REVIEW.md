# Security Review & Local Hardening

Date: 2026-07-06  
Branch: `local-safety-litellm-only`

This document records the security review of [claude-code-proxy](https://github.com/seifghazi/claude-code-proxy), the risks identified for local use, and the changes made on this branch to address them.

---

## Scope

Review focused on:

1. Whether the proxy could **infiltrate** the host (RCE, file access, network exposure).
2. Whether it could **exfiltrate data** beyond intentional local logging.
3. Compatibility with **Claude Code → LiteLLM** (configurable upstream, e.g. `https://litellm.example.com/`).
4. Practical hardening for **single-user localhost** operation.

No built-in backdoor, telemetry, or hidden outbound channels were found in upstream source. The main risks were architectural: the tool is designed as an unauthenticated local MITM monitor.

---

## Findings & Resolutions

### 1. Network exposure (Critical)

**Finding:** Server bound to `0.0.0.0:3001` with no authentication. Monitoring APIs (`/api/requests`, `/api/conversations`) exposed full session history to any caller on the LAN.

**Resolution:**
- Added `server.host` / `LISTEN_HOST` (default `127.0.0.1`).
- Proxy and Docker entrypoint bind to loopback only.
- Documented Docker publish as `-p 127.0.0.1:3001:3001`.

**Files:** `proxy/cmd/proxy/main.go`, `proxy/internal/config/config.go`, `docker-entrypoint.sh`, `Dockerfile`, `config.yaml.example`, `.env.example`

---

### 2. Permissive CORS (High)

**Finding:** `AllowedOrigins: ["*"]` let malicious web pages read `/api/requests` from the browser while the proxy was running.

**Resolution:** CORS restricted to `http://127.0.0.1:5173` and `http://localhost:5173`.

**Files:** `proxy/cmd/proxy/main.go`

---

### 3. Path traversal in conversation APIs (High)

**Finding:** `/api/conversations/{id}?project=...` joined user input into filesystem paths without validation. Sequences like `../` could read files outside `~/.claude/projects`.

**Can this affect localhost-only use?** Yes — from other local processes or (before the CORS fix) from malicious websites. Not from the public internet if bound to `127.0.0.1`.

**Resolution:**
- Added `ValidateProjectPath()` and `ValidateSessionID()` in `proxy/internal/service/conversation.go`.
- Handlers reject invalid paths before file access.
- Added unit tests in `proxy/internal/service/conversation_test.go`.

**Files:** `proxy/internal/service/conversation.go`, `proxy/internal/handler/handlers.go`, `proxy/internal/service/conversation_test.go`

---

### 4. Stored XSS in dashboard (High)

**Finding:** `ToolResult.tsx` rendered tool output via `dangerouslySetInnerHTML` without escaping. Crafted tool output could execute JavaScript in the dashboard.

**Resolution:** Render tool output as plain text with `white-space: pre-wrap` (no `innerHTML`). Newlines display correctly without HTML injection.

**Files:** `web/app/components/ToolResult.tsx`

---

### 5. Forwarding to non-LiteLLM providers (Medium)

**Finding:** Model router sent `gpt-*` / `o1` / `o3` models to OpenAI directly. Subagent routing could bypass LiteLLM entirely. Default upstream was `api.anthropic.com`.

**Resolution:**
- Removed OpenAI provider (`proxy/internal/provider/openai.go`).
- Removed subagent model router (`proxy/internal/service/model_router.go`).
- All traffic forwards to configured LiteLLM URL only.
- Added `/v1/*` passthrough for endpoints like `count_tokens` and `/v1/models`.

**Files:** `proxy/cmd/proxy/main.go`, `proxy/internal/handler/handlers.go`, `proxy/internal/config/config.go`, deleted OpenAI/router files

---

### 6. External CDN / dev server exposure (Low–Medium)

**Finding:** Google Fonts loaded from CDN (privacy leak). Vite dev server and proxy used `localhost` without explicit loopback binding.

**Resolution:**
- Removed Google Fonts; use system font stack in `web/tailwind.config.ts`.
- Vite binds `127.0.0.1:5173`, proxies API to `127.0.0.1:3001`.

**Files:** `web/app/root.tsx`, `web/tailwind.config.ts`, `web/vite.config.ts`

---

### 7. Docker defaults (Medium)

**Finding:** Container advertised `0.0.0.0` and defaulted to Anthropic API URL.

**Resolution:** `LISTEN_HOST=127.0.0.1`, `LITELLM_UPSTREAM_URL` default, loopback publish documented in entrypoint.

**Files:** `Dockerfile`, `docker-entrypoint.sh`

---

## Intentional behaviors (not bugs)

These remain by design:

| Behavior | Note |
|----------|------|
| Full prompt/response logging to SQLite | Core purpose of the tool |
| Auth headers hashed in logs | Bodies still contain secrets if pasted into prompts |
| Unauthenticated `/api/*` on localhost | Acceptable for local dev; mitigated by loopback bind |
| Conversation viewer reads `~/.claude/projects` | Feature of the dashboard |

---

## LiteLLM integration

### Architecture

```
Claude Code  →  claude-code-proxy (127.0.0.1:3001)  →  LiteLLM  →  upstream providers
                     ↓
              SQLite + web UI (:5173)
```

### Configuration

**Proxy** (`.env` or `config.yaml`):

```bash
LISTEN_HOST=127.0.0.1
PORT=3001
LITELLM_UPSTREAM_URL=https://litellm.example.com/
```

**Claude Code** (`~/.claude/settings.json`):

```json
{
  "env": {
    "ANTHROPIC_BASE_URL": "http://127.0.0.1:3001",
    "ANTHROPIC_AUTH_TOKEN": "<your-litellm-key>"
  }
}
```

Restore the direct LiteLLM URL to bypass the proxy.

### Verify

```bash
curl http://127.0.0.1:3001/health
make dev   # or ./run.sh
```

Dashboard: http://127.0.0.1:5173

---

## Differences from `litellm-logger` spec

See comparison in review conversation. Summary: this repo is a heavier Go + Remix monitor (SQLite, web UI, conversation browser) vs. the spec's minimal Python JSONL logger on port 4000. After hardening, `/v1/*` forwarding behavior is closer to the spec's transparent proxy model.

---

## Startup & Claude configuration status

Verified 2026-07-06 with Go 1.26 (Homebrew) and Node 20 (nvm).

| Component | Status |
|-----------|--------|
| Proxy (`127.0.0.1:3001`) | Running — `GET /health` returns upstream `https://litellm.example.com/` |
| Web dashboard (`127.0.0.1:5173`) | Started via `npm run dev` |
| Claude Code settings | `~/.claude/settings.json` updated: `ANTHROPIC_BASE_URL` → `http://127.0.0.1:3001` |

**Restart Claude Code** for the settings change to take effect. New sessions route through the proxy; auth token and model settings are unchanged.

To bypass the proxy and talk to LiteLLM directly again:

```json
"ANTHROPIC_BASE_URL": "https://litellm.example.com/"
```

---

## Bug fix: Claude Code `null is not an object (evaluating 'J6.content')`

**Symptom:** LiteLLM and the dashboard showed a successful response, but Claude Code failed with `API Error: null is not an object (evaluating 'J6.content')`.

**Root cause:** The streaming handler only forwarded `data:` SSE lines and dropped `event:` lines (e.g. `event: message_start`). LiteLLM's Anthropic-compatible API uses both; Claude Code's client requires them to build the message object.

**Fix:** Stream responses are now forwarded byte-for-byte via `io.Copy` with a tee for dashboard logging. Parsing for the UI happens after forwarding, not instead of it.

---

## Remaining recommendations

Not implemented on this branch (lower priority for strict localhost use):

- Optional auth token on `/api/*` endpoints
- Request body size limits (`http.MaxBytesReader`)
- SQLite file permission hardening (`chmod 600`)
- Content-Security-Policy headers on the web UI
- Upstream URL allowlist validation
