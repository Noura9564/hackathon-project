#!/usr/bin/env bash
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PIDS=()

cleanup() {
  for pid in "${PIDS[@]:-}"; do
    kill "$pid" 2>/dev/null || true
  done
  wait 2>/dev/null || true
}
trap cleanup EXIT INT TERM

require() {
  command -v "$1" >/dev/null 2>&1 || { echo "Missing required command: $1" >&2; exit 1; }
}
require go
require python3
require node
require npm
require curl

AI_PYTHON="$ROOT/ai-service/.venv/bin/python"
if [[ ! -x "$AI_PYTHON" ]]; then
  python3 -m venv "$ROOT/ai-service/.venv"
fi
if ! "$AI_PYTHON" -c 'import pydantic; assert pydantic.__version__ == "2.14.4"' >/dev/null 2>&1; then
  "$AI_PYTHON" -m pip install -r "$ROOT/ai-service/requirements.txt"
fi

if [[ ! -f "$ROOT/backend/.env" ]]; then
  cp "$ROOT/backend/.env.example" "$ROOT/backend/.env"
  echo "Created backend/.env from the example. Add Stripe test keys there when needed."
fi
if [[ ! -f "$ROOT/ai-service/.env" ]]; then
  cp "$ROOT/ai-service/.env.example" "$ROOT/ai-service/.env"
  echo "Created ai-service/.env from the example."
fi

if [[ ! -d "$ROOT/frontend/node_modules" ]]; then
  echo "Installing Angular dependencies..."
  (cd "$ROOT/frontend" && npm install)
fi

(cd "$ROOT/backend" && go run ./cmd/server) & PIDS+=("$!")
(cd "$ROOT/ai-service" && "$AI_PYTHON" app/main.py) & PIDS+=("$!")

ready=false
for attempt in $(seq 1 40); do
  if ! kill -0 "${PIDS[0]}" 2>/dev/null; then
    echo "Go API exited during startup. Check the error above." >&2
    exit 1
  fi
  if ! kill -0 "${PIDS[1]}" 2>/dev/null; then
    echo "Python AI service exited during startup. Check the error above." >&2
    exit 1
  fi
  if curl -fsS http://127.0.0.1:8080/api/v1/health >/dev/null && curl -fsS http://127.0.0.1:8000/health >/dev/null; then
    ready=true
    break
  fi
  sleep 1
done
if [[ "$ready" != true ]]; then
  echo "Backend services did not become ready. Check the service output above." >&2
  exit 1
fi

(cd "$ROOT/frontend" && npm start) & PIDS+=("$!")
echo "GhostWalllet services are starting. Open http://localhost:4200."
echo "Press Ctrl+C to stop all services."
wait
