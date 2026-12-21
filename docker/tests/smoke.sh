#!/bin/bash
# Container smoke test for the Docker image. Usage: docker/tests/smoke.sh IMAGE
# Needs docker or podman (CONTAINER_CLI), curl, network access to factorio.com (the game is
# downloaded once into a scratch volume). Only containers/volumes created here are removed.
set -u
IMAGE=${1:?usage: smoke.sh IMAGE}
CLI=${CONTAINER_CLI:-docker}
PORT=${SMOKE_PORT:-18950}
ID=$$
PFX=fsmsmoke$ID
DATA=$PFX-data
GAME=$PFX-game
URL=http://127.0.0.1:$PORT
JAR=$(mktemp)
FAILS=0
CONTAINERS=()

cleanup() {
    for c in "${CONTAINERS[@]}"; do $CLI rm -f -v "$c" >/dev/null 2>&1; done
    $CLI volume rm -f $DATA $GAME >/dev/null 2>&1
    rm -f "$JAR"
}
trap cleanup EXIT

check() { # check DESCRIPTION CONDITION-EXIT-STATUS
    if [ "$2" -eq 0 ]; then echo "ok   $1"; else echo "FAIL $1"; FAILS=$((FAILS+1)); fi
}
run() { # run NAME ARGS... (detached)
    local name=$PFX-$1; shift
    CONTAINERS+=("$name")
    $CLI run -d --name "$name" "$@" >/dev/null
}
drop() { $CLI rm -f -v "$PFX-$1" >/dev/null; }
wait_http() { for _ in $(seq 1 90); do curl -s -o /dev/null "$URL/" && return 0; sleep 2; done; return 1; }
logs() { $CLI logs "$PFX-$1" 2>&1; }
login() { curl -s -c "$JAR" -o /dev/null -w '%{http_code}' -d "{\"username\":\"admin\",\"password\":\"$1\"}" "$URL/api/login"; }

$CLI volume create $DATA >/dev/null; $CLI volume create $GAME >/dev/null

# 1. first start with named volumes
run a -p 127.0.0.1:$PORT:80 -v $DATA:/opt/fsm-data -v $GAME:/opt/factorio "$IMAGE"
wait_http; check "web UI answers" $?
$CLI exec $PFX-a /opt/healthcheck.sh; check "healthcheck passes" $?
PASS=$(logs a | grep -A1 'Username: admin' | tail -1 | sed 's/.*Password: //')
[ "$(login "$PASS")" = 200 ]; check "admin login works" $?
curl -s -b "$JAR" -d '{"name":"smokepack"}' "$URL/api/mods/packs/create" >/dev/null
$CLI exec $PFX-a sh -c 'echo "{\"username\":\"u\",\"userkey\":\"k\"}" > /opt/fsm-data/factorio.auth'
logs a | grep -q 'WARNING'; [ $? -ne 0 ]; check "no warning with a named volume" $?
$CLI exec $PFX-a sh -c 'touch /opt/factorio/data/user-edit'
drop a

# 2. recreate: login, modpack and mod portal credentials persist, game not re-downloaded
run b -p 127.0.0.1:$PORT:80 -v $DATA:/opt/fsm-data -v $GAME:/opt/factorio "$IMAGE"
wait_http
[ "$(login "$PASS")" = 200 ]; check "admin password survives container recreate" $?
curl -s -b "$JAR" "$URL/api/mods/packs/list" | grep -q smokepack; check "mod pack survives recreate" $?
[ "$(curl -s -b "$JAR" "$URL/api/mods/portal/loginstatus")" = true ]; check "mod portal credentials survive recreate" $?
$CLI exec $PFX-b test -e /opt/fsm-data/mod_packs/smokepack; check "mod packs live in /opt/fsm-data" $?
logs b | grep -q 'skipping download'; check "game not re-downloaded on restart" $?
$CLI exec $PFX-b test -e /opt/factorio/data/user-edit; check "edits in the game dir are kept" $?
$CLI exec $PFX-b sh -c 'id -u' | grep -qx 0; check "runs as root by default" $?
drop b

# 3. TZ
run c -e TZ=America/Toronto -v $DATA:/opt/fsm-data -v $GAME:/opt/factorio "$IMAGE"
sleep 5
$CLI exec $PFX-c date +%Z | grep -qE '^E[SD]T$'; check "TZ=America/Toronto is honoured (tzdata installed)" $?
drop c

# 4. PUID/PGID
run d -p 127.0.0.1:$PORT:80 -e PUID=1234 -e PGID=1235 -v $DATA:/opt/fsm-data -v $GAME:/opt/factorio "$IMAGE"
wait_http; check "web UI answers as non-root on port 80" $?
$CLI exec $PFX-d /opt/healthcheck.sh; check "healthcheck passes as non-root" $?
$CLI exec $PFX-d sh -c 'ps -eo uid,gid,args | grep "[f]actorio-server-manager"' | grep -q '^ *1234 *1235'; check "manager runs as PUID:PGID" $?
$CLI exec $PFX-d stat -c %u:%g /opt/fsm-data/sqlite.db | grep -qx 1234:1235; check "data files owned by PUID:PGID" $?
[ "$(login "$PASS")" = 200 ]; check "existing login still works as non-root" $?
curl -s -b "$JAR" -d '{"name":"smokepack2"}' "$URL/api/mods/packs/create" >/dev/null
$CLI exec $PFX-d stat -c %u:%g /opt/fsm-data/mod_packs/smokepack2 | grep -qx 1234:1235; check "new files are created as PUID:PGID" $?
drop d

# 5. no mapping for /opt/fsm-data: the image's VOLUME makes it an anonymous volume -> warning
run e -v $GAME:/opt/factorio "$IMAGE"
sleep 6
logs e | grep -q 'WARNING: /opt/fsm-data is an anonymous volume'; check "warning shown without an explicit /opt/fsm-data mapping" $?
VOL=$($CLI inspect -f '{{range .Mounts}}{{if eq .Destination "/opt/fsm-data"}}{{.Name}}{{end}}{{end}}' $PFX-e)
drop e
[ -n "$VOL" ] && $CLI volume rm -f "$VOL" >/dev/null 2>&1

echo; [ $FAILS -eq 0 ] && echo "smoke: all passed" || echo "smoke: $FAILS failed"
exit $FAILS
