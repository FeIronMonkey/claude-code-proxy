#!/usr/bin/env bash
# Start claude-code-proxy and web dashboard as background daemons.
# Survives terminal close (nohup). Use scripts/stop-daemon.sh to stop.

set -e

GREEN='\033[0;32m'
YELLOW='\033[1;33m'
RED='\033[0;31m'
BLUE='\033[0;34m'
NC='\033[0m'

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$PROJECT_DIR"

export PATH="/opt/homebrew/bin:$PATH"

PROXY_HOST="127.0.0.1"
PROXY_PORT="${PROXY_PORT:-3001}"
WEB_HOST="127.0.0.1"
WEB_PORT="${WEB_PORT:-5173}"

RUN_DIR="$PROJECT_DIR/.run"
LOG_DIR="$PROJECT_DIR/logs"
PROXY_PID_FILE="$RUN_DIR/proxy.pid"
WEB_PID_FILE="$RUN_DIR/web.pid"
PROXY_LOG="$LOG_DIR/proxy.log"
WEB_LOG="$LOG_DIR/web.log"

is_process_running() {
    local pid_file="$1"
    local port="$2"

    if [ -f "$pid_file" ]; then
        local pid
        pid=$(cat "$pid_file")
        if kill -0 "$pid" 2>/dev/null; then
            return 0
        fi
        rm -f "$pid_file"
    fi

    if lsof -ti :"$port" > /dev/null 2>&1; then
        return 0
    fi

    return 1
}

record_port_pid() {
    local port="$1"
    local pid_file="$2"
    if lsof -ti :"$port" > /dev/null 2>&1; then
        lsof -ti :"$port" | head -1 > "$pid_file"
        return 0
    fi
    return 1
}

check_binary_staleness() {
    local binary_path="$1"
    local source_dir="$2"

    if [ ! -f "$binary_path" ]; then
        return 0
    fi

    local binary_mtime
    binary_mtime=$(stat -f %m "$binary_path" 2>/dev/null || echo 0)

    local newest_source
    newest_source=$(find "$source_dir" -name "*.go" -type f -exec stat -f %m {} \; 2>/dev/null | sort -rn | head -1)

    if [ -z "$newest_source" ]; then
        return 0
    fi

    if [ "$newest_source" -gt "$binary_mtime" ]; then
        return 1
    fi
    return 0
}

echo -e "${BLUE}Starting Claude Code Proxy (daemon)...${NC}"
echo ""

mkdir -p "$RUN_DIR" "$LOG_DIR"

# --- Prerequisites ---
if [ ! -x "$PROJECT_DIR/bin/proxy" ]; then
    echo -e "${YELLOW}Proxy binary not found at bin/proxy${NC}"
    read -p "Build binary now? (y/n) " -n 1 -r
    echo
    if [[ $REPLY =~ ^[Yy]$ ]]; then
        echo -e "${YELLOW}Building...${NC}"
        if (cd "$PROJECT_DIR/proxy" && go build -o ../bin/proxy ./cmd/proxy); then
            echo -e "   ${GREEN}Built successfully${NC}"
        else
            echo -e "   ${RED}Build failed${NC}"
            exit 1
        fi
    else
        echo -e "${RED}Proxy binary is required to start the daemon${NC}"
        exit 1
    fi
fi

if [ ! -f "$PROJECT_DIR/.env" ] && [ ! -f "$PROJECT_DIR/config.yaml" ]; then
    echo -e "${YELLOW}Warning: no .env or config.yaml found. Copy config.yaml.example or .env.example.${NC}"
fi

export NVM_DIR="${NVM_DIR:-$HOME/.nvm}"
if [ -s "$NVM_DIR/nvm.sh" ]; then
    # shellcheck source=/dev/null
    source "$NVM_DIR/nvm.sh"
    nvm use 20 > /dev/null
else
    echo -e "${RED}nvm not found. Install Node 20 via nvm.${NC}"
    exit 1
fi

if ! command -v node > /dev/null 2>&1; then
    echo -e "${RED}Node.js not found after nvm use 20.${NC}"
    exit 1
fi

if [ ! -d "$PROJECT_DIR/web/node_modules" ]; then
    echo -e "${YELLOW}Installing web dependencies...${NC}"
    (cd "$PROJECT_DIR/web" && npm install)
fi

# --- Check binary staleness ---
if ! check_binary_staleness "$PROJECT_DIR/bin/proxy" "$PROJECT_DIR/proxy"; then
    echo -e "${YELLOW}⚠ Proxy binary is stale (source files are newer)${NC}"

    binary_date=$(stat -f %Sm -t '%Y-%m-%d %H:%M:%S' "$PROJECT_DIR/bin/proxy" 2>/dev/null || echo "unknown")

    newest_source_info=$(find "$PROJECT_DIR/proxy" -name "*.go" -type f -exec stat -f '%Sm|%N' -t '%Y-%m-%d %H:%M:%S' {} \; 2>/dev/null | sort -r | head -1)
    newest_source_date=$(echo "$newest_source_info" | cut -d'|' -f1)
    newest_source_path=$(echo "$newest_source_info" | cut -d'|' -f2)

    echo "  Binary:       $binary_date"
    echo "  Newest file:  $newest_source_date ($newest_source_path)"
    echo ""

    read -p "Recompile binary? (y/n) " -n 1 -r
    echo
    if [[ $REPLY =~ ^[Yy]$ ]]; then
        echo -e "${YELLOW}Recompiling...${NC}"
        if (cd "$PROJECT_DIR/proxy" && go build -o ../bin/proxy ./cmd/proxy); then
            echo -e "   ${GREEN}Rebuilt successfully${NC}"
        else
            echo -e "   ${RED}Build failed${NC}"
            exit 1
        fi
    else
        echo -e "${YELLOW}Proceeding with stale binary (may not reflect latest changes)${NC}"
    fi
fi

# --- 1. Go proxy ---
echo -e "${YELLOW}1. Proxy (${PROXY_HOST}:${PROXY_PORT})${NC}"

if is_process_running "$PROXY_PID_FILE" "$PROXY_PORT"; then
    if [ -f "$PROXY_PID_FILE" ]; then
        echo -e "   ${GREEN}Already running (PID $(cat "$PROXY_PID_FILE"))${NC}"
    elif record_port_pid "$PROXY_PORT" "$PROXY_PID_FILE"; then
        echo -e "   ${GREEN}Already running on port $PROXY_PORT (PID $(cat "$PROXY_PID_FILE"))${NC}"
    else
        echo -e "   ${GREEN}Already running on port $PROXY_PORT${NC}"
    fi
else
    echo -e "   Starting..."
    nohup "$PROJECT_DIR/bin/proxy" > "$PROXY_LOG" 2>&1 &
    PROXY_PID=$!
    echo "$PROXY_PID" > "$PROXY_PID_FILE"

    for i in {1..15}; do
        if curl -sf "http://${PROXY_HOST}:${PROXY_PORT}/health" > /dev/null 2>&1; then
            echo -e "   ${GREEN}Started (PID $PROXY_PID)${NC}"
            break
        fi
        if ! kill -0 "$PROXY_PID" 2>/dev/null; then
            echo -e "   ${RED}Process died. Check: $PROXY_LOG${NC}"
            rm -f "$PROXY_PID_FILE"
            exit 1
        fi
        if [ "$i" -eq 15 ]; then
            echo -e "   ${YELLOW}Still starting (PID $PROXY_PID) — check: curl http://${PROXY_HOST}:${PROXY_PORT}/health${NC}"
        fi
        sleep 1
    done
fi

# --- 2. Web dashboard ---
echo -e "${YELLOW}2. Web dashboard (${WEB_HOST}:${WEB_PORT})${NC}"

if is_process_running "$WEB_PID_FILE" "$WEB_PORT"; then
    if [ -f "$WEB_PID_FILE" ]; then
        echo -e "   ${GREEN}Already running (PID $(cat "$WEB_PID_FILE"))${NC}"
    elif record_port_pid "$WEB_PORT" "$WEB_PID_FILE"; then
        echo -e "   ${GREEN}Already running on port $WEB_PORT (PID $(cat "$WEB_PID_FILE"))${NC}"
    else
        echo -e "   ${GREEN}Already running on port $WEB_PORT${NC}"
    fi
else
    echo -e "   Starting..."
    (
        cd "$PROJECT_DIR/web"
        nohup npm run dev > "$WEB_LOG" 2>&1 &
        echo $! > "$WEB_PID_FILE"
    )

    WEB_PID=$(cat "$WEB_PID_FILE")

    for i in {1..30}; do
        HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" "http://${WEB_HOST}:${WEB_PORT}/" 2>/dev/null || echo "000")
        if [ "$HTTP_CODE" = "200" ] || [ "$HTTP_CODE" = "302" ]; then
            echo -e "   ${GREEN}Started (PID $WEB_PID)${NC}"
            break
        fi
        if ! kill -0 "$WEB_PID" 2>/dev/null; then
            echo -e "   ${RED}Process died. Check: $WEB_LOG${NC}"
            rm -f "$WEB_PID_FILE"
            exit 1
        fi
        if [ "$i" -eq 30 ]; then
            echo -e "   ${YELLOW}Still starting (PID $WEB_PID) — check: curl http://${WEB_HOST}:${WEB_PORT}/${NC}"
        fi
        sleep 1
    done
fi

echo ""
echo -e "${GREEN}Claude Code Proxy is running.${NC}"
echo -e "  Proxy:     http://${PROXY_HOST}:${PROXY_PORT}"
echo -e "  Health:    http://${PROXY_HOST}:${PROXY_PORT}/health"
echo -e "  Dashboard: http://${WEB_HOST}:${WEB_PORT}"
echo -e "  Proxy log: $PROXY_LOG"
echo -e "  Web log:   $WEB_LOG"
echo ""
echo -e "${YELLOW}To stop:${NC}  scripts/stop-daemon.sh"
