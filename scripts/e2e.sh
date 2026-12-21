#!/usr/bin/env sh
# Runs the Phase 1 end-to-end acceptance tests (E2E-01 .. E2E-39) with Docker Compose.
# The stack runs under a separate Compose project with generated credentials,
# so the local .env file and its volumes are left untouched.
set -eu

cd "$(dirname "$0")/.."

PROJECT="${E2E_COMPOSE_PROJECT:-game_matchmaking_server_e2e}"
ENV_FILE="$(mktemp)"
LOG_FILE="${E2E_LOG_FILE:-e2e-results.log}"

cleanup() {
  status=$?
  docker compose --env-file "$ENV_FILE" -p "$PROJECT" --profile dev down -v --remove-orphans >/dev/null 2>&1 || true
  # Remove volumes of the E2E project that Compose did not remove.
  for volume in $(docker volume ls -q --filter "label=com.docker.compose.project=$PROJECT"); do
    docker volume rm -f "$volume" >/dev/null 2>&1 || true
  done
  docker rm -f e2e-pending-gs >/dev/null 2>&1 || true
  rm -f "$ENV_FILE"
  exit "$status"
}
trap cleanup EXIT INT TERM

rand() {
  od -An -N18 -tx1 /dev/urandom | tr -d ' \n'
}

sed \
  -e "s|^POSTGRES_PASSWORD=.*|POSTGRES_PASSWORD=$(rand)|" \
  -e "s|^REDIS_PASSWORD=.*|REDIS_PASSWORD=$(rand)|" \
  -e "s|^ADMIN_INIT_PASSWORD=.*|ADMIN_INIT_PASSWORD=$(rand)|" \
  -e "s|^GAME_SERVER_SECRET=.*|GAME_SERVER_SECRET=$(rand)|" \
  -e "s|^AUTH_MODE=.*|AUTH_MODE=mock|" \
  .env.example > "$ENV_FILE"

export E2E_COMPOSE_PROJECT="$PROJECT"
export E2E_COMPOSE_ENV_FILE="$ENV_FILE"
ADMIN_INIT_PASSWORD="$(sed -n 's/^ADMIN_INIT_PASSWORD=//p' "$ENV_FILE")"
ADMIN_INIT_USER="$(sed -n 's/^ADMIN_INIT_USER=//p' "$ENV_FILE" | awk '{print $1}')"
export ADMIN_INIT_PASSWORD ADMIN_INIT_USER

compose() {
  docker compose --env-file "$ENV_FILE" -p "$PROJECT" "$@"
}

echo "==> Removing leftovers from a previous E2E run"
compose --profile dev down -v --remove-orphans >/dev/null 2>&1 || true

echo "==> Starting the stack with profile dev"
compose --profile dev up -d --build

echo "==> Waiting for services to become healthy"
deadline=$(( $(date +%s) + 240 ))
while :; do
  ready=1
  for svc in postgres redis admin-api; do
    cid="$(compose ps -q "$svc")"
    if [ -z "$cid" ] || [ "$(docker inspect --format '{{.State.Health.Status}}' "$cid")" != "healthy" ]; then
      ready=0
    fi
  done
  for url in http://127.0.0.1:8080/healthz http://127.0.0.1:8081/healthz; do
    if ! curl -fsS -o /dev/null "$url" 2>/dev/null; then
      if command -v wget >/dev/null 2>&1 && wget -q -O /dev/null "$url"; then
        :
      else
        ready=0
      fi
    fi
  done
  [ "$ready" = 1 ] && break
  if [ "$(date +%s)" -ge "$deadline" ]; then
    echo "services did not become healthy in time" >&2
    compose --profile dev ps
    exit 1
  fi
  sleep 3
done

echo "==> Running E2E tests"
set +e
go test -tags=e2e -count=1 -timeout 40m -v ./test/e2e/... 2>&1 | tee "$LOG_FILE"
status=$?
set -e

echo "==> Results"
grep -E '^(\s+)?(RESULT E2E-|--- (PASS|FAIL)|ok|FAIL|PASS)' "$LOG_FILE" || true

echo "==> Stopping the stack and removing its volumes"
exit "$status"
