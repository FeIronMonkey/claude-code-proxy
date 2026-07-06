#!/usr/bin/env bash
# Stop claude-code-proxy and web dashboard daemons.

set -e

GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
cd "$PROJECT_DIR"

PROXY_PORT="${PROXY_PORT:-3001}"
WEB_PORT="${WEB_PORT:-5173}"

PROXY_PID_FILE="$PROJECT_DIR/.run/proxy.pid"
WEB_PID_FILE="$PROJECT_DIR/.run/web.pid"

stop_service() {
    local name="$1"
    local pid_file="$2"
    local port="$3"
    local stopped=false

    echo -e "${YELLOW}$name${NC}"

    if [ -f "$pid_file" ]; then
        local pid
        pid=$(cat "$pid_file")
        if kill -0 "$pid" 2>/dev/null; then
            kill "$pid" 2>/dev/null || true
            sleep 1
            if kill -0 "$pid" 2>/dev/null; then
                kill -9 "$pid" 2>/dev/null || true
            fi
            echo -e "   ${GREEN}Stopped (PID $pid)${NC}"
            stopped=true
        fi
        rm -f "$pid_file"
    fi

    if lsof -ti :"$port" > /dev/null 2>&1; then
        lsof -ti :"$port" | xargs kill 2>/dev/null || true
        sleep 1
        if lsof -ti :"$port" > /dev/null 2>&1; then
            lsof -ti :"$port" | xargs kill -9 2>/dev/null || true
        fi
        echo -e "   ${GREEN}Stopped (port $port)${NC}"
        stopped=true
    fi

    if [ "$stopped" = false ]; then
        echo -e "   ${YELLOW}Not running${NC}"
    fi
}

echo -e "${BLUE}Stopping Claude Code Proxy (daemon)...${NC}"
echo ""

stop_service "1. Proxy (port $PROXY_PORT)" "$PROXY_PID_FILE" "$PROXY_PORT"
stop_service "2. Web dashboard (port $WEB_PORT)" "$WEB_PID_FILE" "$WEB_PORT"

echo ""
echo -e "${GREEN}Claude Code Proxy stopped.${NC}"
