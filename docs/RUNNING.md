# Running Claude Code Proxy

The proxy and web dashboard can run in the foreground (`./run.sh`) or as background daemons that survive terminal close.

## Daemon mode (recommended)

```bash
./scripts/start-daemon.sh
```

Starts:

| Service | URL | Log |
|---------|-----|-----|
| Go proxy | http://127.0.0.1:3001 | `logs/proxy.log` |
| Web dashboard | http://127.0.0.1:5173 | `logs/web.log` |

PIDs are stored in `.run/proxy.pid` and `.run/web.pid`.

**Verify:**

```bash
curl http://127.0.0.1:3001/health
curl -s -o /dev/null -w "%{http_code}" http://127.0.0.1:5173/
```

**Stop:**

```bash
./scripts/stop-daemon.sh
```

If a service is already running (pidfile or port check), `start-daemon.sh` reports it and exits without starting a duplicate.

## Foreground mode

```bash
./run.sh
```

Builds the proxy, installs web deps if needed, and runs both services in the current terminal. Press Ctrl+C to stop.

## Prerequisites

- Go (Homebrew): `/opt/homebrew/bin` on `PATH`
- Node 20 via nvm: `source ~/.nvm/nvm.sh && nvm use 20`
- Built proxy binary: `bin/proxy` (built automatically by `./run.sh`, or manually via `cd proxy && go build -o ../bin/proxy cmd/proxy/main.go`)
- Config: `.env` and/or `config.yaml` (see `config.yaml.example`)

## Claude Code

Point Claude Code at the local proxy in `~/.claude/settings.json`:

```json
{
  "env": {
    "ANTHROPIC_BASE_URL": "http://127.0.0.1:3001"
  }
}
```

Restart Claude Code after changing settings. See [SECURITY-REVIEW.md](./SECURITY-REVIEW.md) for hardening details and LiteLLM setup.
