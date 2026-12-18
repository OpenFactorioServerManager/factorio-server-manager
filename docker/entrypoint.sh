#!/bin/sh

FSM_DATA=/opt/fsm-data
FACTORIO_DIR=/opt/factorio
FSM_APP_DIR=/opt/fsm
MOUNTINFO=/proc/self/mountinfo

log() {
    echo "[entrypoint] $*"
}

warn_if_not_mounted() {
    # /opt/fsm-data should be an explicit mapping (named volume or host directory). Otherwise
    # it is either in the container layer (lost when the container is removed) or in an
    # anonymous volume created by the image's VOLUME instruction (easy to lose track of).
    line=$(grep " $FSM_DATA " $MOUNTINFO 2>/dev/null | head -n 1)
    if [ -z "$line" ]; then
        log "WARNING: $FSM_DATA is not a mounted volume. Your admin login, settings, mod portal credentials"
        log "WARNING: and mod packs will be LOST when this container is removed or recreated."
        log "WARNING: Mount a volume or host directory there, e.g. -v fsm-data:$FSM_DATA"
    elif echo "$line" | grep -Eq '/[0-9a-f]{64}(/|[ ])'; then
        log "WARNING: $FSM_DATA is an anonymous volume (no explicit mapping). It is easy to lose when the"
        log "WARNING: container is removed with its volumes or the volume is pruned. Map a named volume or"
        log "WARNING: host directory there, e.g. -v fsm-data:$FSM_DATA"
    fi
}

init_config() {
    jq_cmd='.'

    if [ -n "$RCON_PASS" ]; then
      jq_cmd="${jq_cmd} | .rcon_pass = \"$RCON_PASS\""
      echo "Factorio rcon password is '$RCON_PASS'"
    fi

    jq_cmd="${jq_cmd} | .sq_lite_database_file = \"$FSM_DATA/sqlite.db\""
    jq_cmd="${jq_cmd} | .log_file = \"$FSM_DATA/factorio-server-manager.log\""

    jq "${jq_cmd}" $FSM_APP_DIR/conf.json >$FSM_DATA/conf.json
}

# Keep the mod portal credentials and the mod packs in the persistent data directory.
# Applies to new and existing conf.json files; values the user set explicitly are kept.
migrate_data_paths() {
    conf=$FSM_DATA/conf.json
    tmp=$FSM_DATA/conf.json.tmp
    if ! jq -e '(.factorio_credentials_file // "") != "" and (.mod_pack_dir // "") != ""' "$conf" >/dev/null 2>&1; then
        if jq '(if (.factorio_credentials_file // "") == "" then .factorio_credentials_file = "'$FSM_DATA'/factorio.auth" else . end)
               | (if (.mod_pack_dir // "") == "" then .mod_pack_dir = "'$FSM_DATA'/mod_packs" else . end)' "$conf" >"$tmp"; then
            cat "$tmp" >"$conf"
            log "conf.json: factorio_credentials_file and mod_pack_dir now point into $FSM_DATA"
        fi
        rm -f "$tmp"
    fi

    # Files from the previous locations (working dir /opt/fsm) are copied once, never overwritten.
    if [ -f $FSM_APP_DIR/factorio.auth ] && [ ! -e $FSM_DATA/factorio.auth ] \
        && [ "$(jq -r .factorio_credentials_file "$conf")" = "$FSM_DATA/factorio.auth" ]; then
        cp -p $FSM_APP_DIR/factorio.auth $FSM_DATA/factorio.auth && log "migrated $FSM_APP_DIR/factorio.auth to $FSM_DATA"
    fi
    if [ -d $FSM_APP_DIR/mod_packs ] && [ ! -e $FSM_DATA/mod_packs ] \
        && [ "$(jq -r .mod_pack_dir "$conf")" = "$FSM_DATA/mod_packs" ]; then
        cp -a $FSM_APP_DIR/mod_packs $FSM_DATA/mod_packs && log "migrated $FSM_APP_DIR/mod_packs to $FSM_DATA"
    fi
}

random_pass() {
    LC_ALL=C tr -dc 'a-zA-Z0-9' </dev/urandom | fold -w 24 | head -n 1
}

installed_version() {
    jq -r '.version // empty' $FACTORIO_DIR/data/base/info.json 2>/dev/null
}

# Resolves FACTORIO_VERSION (stable, latest, or an explicit version) to a concrete version.
# "latest" is the newest (experimental) release, matching factorio.com's download endpoint.
resolve_version() {
    case "$FACTORIO_VERSION" in
        stable|latest)
            key=stable
            [ "$FACTORIO_VERSION" = latest ] && key=experimental
            curl -fsS --max-time 20 https://factorio.com/api/latest-releases \
                | jq -r ".$key.headless // empty"
            ;;
        *)
            echo "$FACTORIO_VERSION"
            ;;
    esac
}

install_game() {
    installed=$(installed_version)
    wanted=$(resolve_version)

    if [ -n "$installed" ] && [ -z "$wanted" ]; then
        log "Could not determine the available Factorio version, keeping installed $installed"
        return 0
    fi
    if [ -n "$installed" ] && [ "$installed" = "$wanted" ]; then
        log "Factorio $installed is already installed (FACTORIO_VERSION=$FACTORIO_VERSION), skipping download"
        return 0
    fi

    log "Installing Factorio ${wanted:-$FACTORIO_VERSION} (installed: ${installed:-none})"
    tarball=/tmp/factorio_${FACTORIO_VERSION}.tar.xz
    if curl --fail --silent --show-error --location "https://www.factorio.com/get-download/${FACTORIO_VERSION}/headless/linux64" \
            --output "$tarball"; then
        tar -xf "$tarball" -C "$(dirname $FACTORIO_DIR)"
        status=$?
        rm -f "$tarball"
        return $status
    fi
    rm -f "$tarball"
    log "ERROR: downloading Factorio ${FACTORIO_VERSION} failed"
    [ -n "$installed" ] && return 0
    return 1
}

# Own the data directories (recursively, only when the top level owner differs) and the
# top level of the Factorio directory, which Factorio writes its log/lock/player data to.
fix_ownership() {
    for d in $FSM_DATA $FACTORIO_DIR/saves $FACTORIO_DIR/mods $FACTORIO_DIR/config; do
        mkdir -p "$d"
        if [ "$(stat -c %u:%g "$d")" != "$PUID:$PGID" ]; then
            log "chown -R $PUID:$PGID $d"
            chown -R "$PUID:$PGID" "$d" || { log "ERROR: cannot chown $d to $PUID:$PGID (read-only or squashed mount?)"; exit 1; }
        fi
    done
    mkdir -p $FACTORIO_DIR
    # An install made by root must become writable too, so updating Factorio works as the user.
    if [ -d $FACTORIO_DIR/data ] && [ "$(stat -c %u:%g $FACTORIO_DIR/data)" != "$PUID:$PGID" ]; then
        log "chown -R $PUID:$PGID $FACTORIO_DIR (game files)"
        chown -R "$PUID:$PGID" $FACTORIO_DIR || { log "ERROR: cannot chown $FACTORIO_DIR"; exit 1; }
    fi
    chown "$PUID:$PGID" $FACTORIO_DIR
    find $FACTORIO_DIR -maxdepth 1 -type f -exec chown "$PUID:$PGID" {} +
    chown "$PUID:$PGID" $FSM_APP_DIR
}

# True when running as root with a non-root PUID/PGID requested.
drop_privileges_wanted() {
    [ "$(id -u)" = "0" ] && { [ "$PUID" != "0" ] || [ "$PGID" != "0" ]; }
}

ids_are_numeric() {
    case "$PUID$PGID" in
        *[!0-9]*) return 1 ;;
    esac
}

# Tests source this file to call the functions above without running the entrypoint.
[ -n "$FSM_ENTRYPOINT_LIB" ] && return 0

PUID=${PUID:-0}
PGID=${PGID:-${PUID}}

# Optional non-root mode: fix ownership as root, then re-run this script as PUID:PGID.
if drop_privileges_wanted; then
    ids_are_numeric || { log "ERROR: PUID and PGID must be numeric"; exit 1; }
    warn_if_not_mounted
    mkdir -p $FSM_DATA $FACTORIO_DIR
    fix_ownership
    log "Running as uid=$PUID gid=$PGID"
    export HOME=$FSM_DATA
    # Keep NET_BIND_SERVICE so the manager can still listen on the default port 80.
    exec setpriv --reuid="$PUID" --regid="$PGID" --clear-groups \
        --inh-caps=+net_bind_service --ambient-caps=+net_bind_service "$0" "$@"
fi

[ "$(id -u)" = "0" ] && warn_if_not_mounted
mkdir -p $FSM_DATA $FACTORIO_DIR || { log "ERROR: cannot write to $FSM_DATA / $FACTORIO_DIR as uid $(id -u)"; exit 1; }

if [ ! -f $FSM_DATA/conf.json ]; then
    init_config
fi
migrate_data_paths

install_game || exit 1

# --conf and --dir are fixed here (extra args after the image name can override them).
# Other settings can be given via FSM_* env vars or extra args (docker run IMAGE --autostart true).
cd $FSM_APP_DIR && exec ./factorio-server-manager --conf $FSM_DATA/conf.json --dir $FACTORIO_DIR "$@"
