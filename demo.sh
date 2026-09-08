#!/usr/bin/env bash
# One command from a fresh checkout to a working demo.
#
# What it does, in order: writes backend/.env if there is none, starts
# Postgres and the API in Docker, loads the real catalogue and builds a
# sales world when the database is empty, runs the four passes the pages
# read (forecast, markdown, procurement, repeat purchase), creates the two
# demo accounts, starts the worker and brings up the web.
#
# Needs Docker with compose. Uses Go 1.27 from the host when it is there,
# otherwise runs the Go tools inside the compose "tools" container.
#
#   ./demo.sh              small world, 6 months, a few minutes
#   MONTHS=25 ./demo.sh    the full world (about 15 minutes)
#   RESEED=1 ./demo.sh     rebuild the world even if the database is not empty
set -euo pipefail
cd "$(dirname "$0")"
ROOT=$PWD
MONTHS=${MONTHS:-6}
RESEED=${RESEED:-0}
API=${API:-http://localhost:8520}
PASS=Testpass123

say() { printf '\n\033[1m== %s\033[0m\n' "$*"; }

# ---- 1. secrets ------------------------------------------------------------
if [ ! -f backend/.env ]; then
  say "backend/.env"
  cp backend/.env.example backend/.env
  sed -i "s|^JWT_SECRET=.*|JWT_SECRET=$(openssl rand -base64 48 | tr -d '\n')|" backend/.env
  sed -i "s|^ENCRYPTION_KEY=.*|ENCRYPTION_KEY=$(openssl rand -base64 32 | tr -d '\n')|" backend/.env
  printf '\nBAI_DATABASE__PORT=5533\n' >> backend/.env
  echo "written. Put OPENAI_API_KEY into backend/.env for the chat's model; everything else works without it."
fi

# ---- 2. containers ---------------------------------------------------------
say "postgres and api"
(cd backend && docker compose up -d --build postgres api)
for i in $(seq 1 60); do
  if curl -fsS "$API/health" >/dev/null 2>&1; then break; fi
  sleep 2
done
curl -fsS "$API/health" >/dev/null || { echo "api did not come up on $API"; exit 1; }

psql_() { docker exec beauty-ai-postgres psql -U postgres -d beauty_ai -tAc "$1"; }

# Go tools: on the host when Go is installed, in the tools container otherwise.
if command -v go >/dev/null 2>&1; then
  run_go() { (cd backend && go run "$@"); }
else
  run_go() { (cd backend && docker compose --profile tools run --rm -T \
      -e BAI_DATABASE__HOST=postgres -e BAI_DATABASE__PORT=5432 evals go run "$@"); }
fi

# ---- 3. data ---------------------------------------------------------------
PRODUCTS=$(psql_ "SELECT count(*) FROM products" | tr -d '[:space:]')
if [ "$RESEED" = "1" ] || [ "${PRODUCTS:-0}" = "0" ]; then
  say "catalogue and sales world ($MONTHS months)"
  CAL=""
  if [ -d real_docs ] && ls real_docs/*.xlsx >/dev/null 2>&1; then
    run_go ./cmd/realsales -dir ../real_docs -tenant hayat
    CAL="-calibrate"
  fi
  run_go ./cmd/synth -catalogue data/hbshop -months "$MONTHS" -seed 42 $CAL
  say "forecast, markdown, procurement, repeat purchase"
  run_go ./cmd/forecast -tenant hayat
  run_go ./cmd/markdown -tenant hayat
  run_go ./cmd/procure -tenant hayat
  run_go ./cmd/repeat -tenant hayat
else
  echo "database already has $PRODUCTS products; RESEED=1 to rebuild"
fi

# ---- 4. demo accounts ------------------------------------------------------
say "demo accounts"
register() {
  curl -fsS -o /dev/null -X POST "$API/auth/register" -H 'content-type: application/json' \
    -d "{\"phone\":\"$1\",\"password\":\"$PASS\",\"name\":\"$2\"}" 2>/dev/null || true
}
register 992900000001 "Администратор"
register 992900009999 "Покупатель"
psql_ "UPDATE users SET role = 'superadmin' WHERE phone = '992900000001'" >/dev/null
psql_ "UPDATE users SET customer_ref = 'cust-00036' WHERE phone = '992900009999'" >/dev/null
echo "owner     992900000001 / $PASS  (admin panel)"
echo "customer  992900009999 / $PASS  (linked to receipts, has a repeat reminder)"

# ---- 5. worker -------------------------------------------------------------
say "worker"
# The patterns are assembled at run time so that a shell whose own command
# line quotes this file (an agent, a heredoc) is never matched and killed.
w='wor'; k='ker'
pkill -f "go-build.*/exe/$w$k\$" 2>/dev/null || true
pkill -f "go run ./cmd/$w$k" 2>/dev/null || true
if command -v go >/dev/null 2>&1; then
  (cd backend && setsid nohup go run ./cmd/worker > "$ROOT/worker.log" 2>&1 < /dev/null &)
  echo "started on the host, log in worker.log"
else
  (cd backend && docker compose --profile tools run -d --rm --name beauty-ai-worker \
      -e BAI_DATABASE__HOST=postgres -e BAI_DATABASE__PORT=5432 evals go run ./cmd/worker >/dev/null)
  echo "started in the tools container (docker logs beauty-ai-worker)"
fi

# ---- 6. web ----------------------------------------------------------------
say "web"
(cd frontend && docker compose up -d --build)
for i in $(seq 1 30); do
  if curl -fsS -o /dev/null "http://localhost:${WEB_PORT:-3020}/" 2>/dev/null; then break; fi
  sleep 2
done

say "ready"
echo "landing   http://localhost:${WEB_PORT:-3020}/"
echo "chat      http://localhost:${WEB_PORT:-3020}/app"
echo "tracker   http://localhost:${WEB_PORT:-3020}/app/diary"
echo "admin     http://localhost:${WEB_PORT:-3020}/admin"
