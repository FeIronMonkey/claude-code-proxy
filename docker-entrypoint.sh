#!/bin/sh

# Docker entrypoint script for Claude Code Proxy
# Starts both the Go proxy server and Remix frontend

set -e

echo "🚀 Starting Claude Code Proxy services..."
echo "========================================="

LISTEN_HOST="${LISTEN_HOST:-127.0.0.1}"

# Function to handle graceful shutdown
cleanup() {
    echo ""
    echo "🛑 Shutting down services..."
    kill $PROXY_PID $WEB_PID 2>/dev/null || true
    exit 0
}

# Trap signals for graceful shutdown
trap cleanup SIGTERM SIGINT

echo "📊 Configuration:"
echo "   - Proxy Server: http://${LISTEN_HOST}:${PORT}"
echo "   - Web Dashboard: http://${LISTEN_HOST}:${WEB_PORT}"
echo "   - Database: ${DB_PATH}"
echo "   - LiteLLM upstream: ${LITELLM_UPSTREAM_URL:-${ANTHROPIC_FORWARD_URL}}"
echo "========================================="

# Start proxy server
echo "🔄 Starting proxy server..."
LISTEN_HOST=${LISTEN_HOST} \
PORT=${PORT} \
READ_TIMEOUT=${READ_TIMEOUT}s \
WRITE_TIMEOUT=${WRITE_TIMEOUT}s \
IDLE_TIMEOUT=${IDLE_TIMEOUT}s \
LITELLM_UPSTREAM_URL=${LITELLM_UPSTREAM_URL:-${ANTHROPIC_FORWARD_URL}} \
ANTHROPIC_VERSION=${ANTHROPIC_VERSION} \
DB_PATH=${DB_PATH} \
./bin/proxy &
PROXY_PID=$!

# Wait for proxy to start
sleep 3

# Start web server
echo "🔄 Starting web server..."
cd web
PORT=${WEB_PORT} HOST=${LISTEN_HOST} NODE_ENV=production npx remix-serve build/server/index.js &
WEB_PID=$!
cd ..

echo ""
echo "✨ All services started successfully!"
echo "========================================="
echo "📊 Web Dashboard: http://${LISTEN_HOST}:${WEB_PORT}"
echo "🔌 API Proxy: http://${LISTEN_HOST}:${PORT}"
echo "💚 Health Check: http://${LISTEN_HOST}:${PORT}/health"
echo "========================================="
echo "💡 To use with Claude Code, set ANTHROPIC_BASE_URL=http://${LISTEN_HOST}:${PORT}"
echo "   Publish ports with -p 127.0.0.1:${PORT}:${PORT} -p 127.0.0.1:${WEB_PORT}:${WEB_PORT}"
echo ""

# Wait for processes to finish
wait
