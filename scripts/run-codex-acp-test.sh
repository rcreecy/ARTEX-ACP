#!/usr/bin/env bash
set -euo pipefail

repo_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_dir"

export PATH="/home/ryanc/.local/bin:/home/ryanc/.local/go1.26.3/bin:/usr/bin:/bin:$PATH"

if [[ -f /home/ryanc/research/artex-english/.env ]]; then
  set -a
  # shellcheck disable=SC1091
  source /home/ryanc/research/artex-english/.env
  set +a
fi

: "${POSTGRES_USER:=artex}"
: "${POSTGRES_DB:=artex}"
: "${ARTEX_PG_HOST:=172.18.0.3}"
password_file="${ARTEX_TEST_PG_PASSWORD_FILE:-$HOME/.config/artex/pg-test-password}"
if [[ -z "${POSTGRES_PASSWORD:-}" ]]; then
  if [[ ! -r "$password_file" ]]; then
    echo "missing PostgreSQL password file: $password_file" >&2
    echo "run: read -rsp 'PostgreSQL password: ' P; echo; install -d -m 700 \"$(dirname \"$password_file\")\"; printf '%s' \"$P\" > \"$password_file\"; chmod 600 \"$password_file\"; unset P" >&2
    exit 2
  fi
  POSTGRES_PASSWORD=$(<"$password_file")
fi

export ARTEX_PG_DSN="postgres://${POSTGRES_USER}:${POSTGRES_PASSWORD}@${ARTEX_PG_HOST}:5432/${POSTGRES_DB}?sslmode=disable"
export ARTEX_RUN_CODEX_ACP=1
export ARTEX_CODEX_ACP_MCP=1

go build -o /home/ryanc/.local/bin/artex-acp-mcp ./cmd/artex-acp-mcp
export ARTEX_CODEX_ACP_MCP_COMMAND=/home/ryanc/.local/bin/artex-acp-mcp

go test ./server -run "${1:-TestCodexACPMCPPlannerToolEvidencePersists}" -count=1 -v
