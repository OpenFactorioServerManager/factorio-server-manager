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
    # The values are jq arguments, not part of the filter: quotes or backslashes in
    # RCON_PASS cannot break it. The password itself is never written to the log.
    jq --arg rcon "$RCON_PASS" --arg data "$FSM_DATA" \
        '(if $rcon != "" then .rcon_pass = $rcon else . end)
         | .sq_lite_database_file = ($data + "/sqlite.db")
         | .log_file = ($data + "/factorio-server-manager.log")' \
        $FSM_APP_DIR/conf.json >$FSM_DATA/conf.json
    if [ -n "$RCON_PASS" ]; then
        log "Factorio RCON password taken from RCON_PASS"
    fi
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

major_minor() { echo "$1" | cut -d. -f1-2; }

# Checks a download against the checksums factorio.com publishes. When the list or
# the entry is missing it only warns, so a change on factorio.com cannot block starts.
verify_checksum() {
    sums=$(curl -fsSL --max-time 60 https://factorio.com/download/sha256sums/) || {
        log "WARNING: could not fetch the Factorio checksums, the download is not verified"
        return 0
    }
    expected=$(echo "$sums" | awk -v f="factorio-headless_linux_$1.tar.xz" '$2 == f { print $1 }')
    if [ -z "$expected" ]; then
        log "WARNING: no published checksum for Factorio $1, the download is not verified"
        return 0
    fi
    if ! echo "$expected  $2" | sha256sum -c --status -; then
        log "ERROR: the Factorio $1 download does not match its published checksum"
        return 1
    fi
}

# A download is unpacked inside $FACTORIO_DIR, so moving game files in and out of it are
# renames on one file system. (saves, mods and config may be separate volumes; the game
# files themselves are not.)
install_work() { echo "$FACTORIO_DIR/.fsm-install"; }

# Puts the game files from before a swap back: the ones in $1/old return and the ones the
# update added are removed. Each file is in exactly one place at any time, so this is safe
# to run again after it was interrupted itself.
rollback_swap() {
    for entry in "$1"/old/*; do
        [ -e "$entry" ] || [ -L "$entry" ] || continue
        name=$(basename "$entry")
        rm -rf "${FACTORIO_DIR:?}/$name" && mv "$entry" "$FACTORIO_DIR/$name" || return 1
    done
    if [ -f "$1/added" ]; then
        while IFS= read -r name; do
            [ -n "$name" ] && { rm -rf "${FACTORIO_DIR:?}/$name" || return 1; }
        done <"$1/added"
    fi
    return 0
}

# Replaces the game files with the unpacked ones in $1/factorio. saves, mods and config stay,
# and so do other files in $FACTORIO_DIR the archive does not bring. Replaced files are moved
# to $1/old, so a failure part-way is rolled back (status 1; 2 if that failed too), and the
# "swapping" marker lets the next start roll back a swap that was cut off (container killed).
swap_game() {
    mkdir -p "$1/old" && : >"$1/added" || return 1
    for entry in "$1"/factorio/*; do
        name=$(basename "$entry")
        case "$name" in saves|mods|config) continue ;; esac
        [ -e "$FACTORIO_DIR/$name" ] || [ -L "$FACTORIO_DIR/$name" ] || echo "$name" >>"$1/added" || return 1
    done
    : >"$1/swapping" || return 1
    for entry in "$1"/factorio/*; do
        name=$(basename "$entry")
        case "$name" in saves|mods|config) continue ;; esac
        if [ -e "$FACTORIO_DIR/$name" ] || [ -L "$FACTORIO_DIR/$name" ]; then
            mv "$FACTORIO_DIR/$name" "$1/old/$name" || { rollback_swap "$1" || return 2; return 1; }
        fi
        mv "$entry" "$FACTORIO_DIR/$name" || { rollback_swap "$1" || return 2; return 1; }
    done
    rm -f "$1/swapping"
}

# Rolls back a swap that an earlier start did not finish.
restore_interrupted_install() {
    work=$(install_work)
    [ -f "$work/swapping" ] || return 0
    log "WARNING: an earlier Factorio update was cut off, putting the previous version back"
    if ! rollback_swap "$work"; then
        log "ERROR: could not put the previous Factorio files back; they are in $work/old"
        return 1
    fi
    rm -rf "$work"
}

install_game() {
    restore_interrupted_install || return 1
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
    # Following stable/latest must not cross a major release unasked: saves and mods may not survive it.
    if [ -n "$installed" ] && [ "$wanted" != "$FACTORIO_VERSION" ] &&
        [ "$(major_minor "$installed")" != "$(major_minor "$wanted")" ]; then
        case "$FACTORIO_ALLOW_MAJOR_UPDATE" in
            true|1) ;;
            *)
                log "WARNING: Factorio $wanted is available, a major update from the installed $installed. Keeping $installed."
                log "WARNING: Back up your saves, then set FACTORIO_ALLOW_MAJOR_UPDATE=true or FACTORIO_VERSION=$wanted to update."
                return 0
                ;;
        esac
    fi

    version=${wanted:-$FACTORIO_VERSION}
    log "Installing Factorio $version (installed: ${installed:-none})"
    # Download and unpack first, and only swap the game files once all of it worked: a failed
    # download or unpack leaves the installed version untouched, a failed swap is rolled back.
    work=$(install_work)
    rm -rf "$work" && mkdir -p "$work" || return 1
    if ! curl --fail --silent --show-error --location --retry 3 \
            "https://www.factorio.com/get-download/${version}/headless/linux64" --output "$work/factorio.tar.xz"; then
        log "ERROR: downloading Factorio $version failed"
    elif [ -n "$wanted" ] && ! verify_checksum "$wanted" "$work/factorio.tar.xz"; then
        :
    elif ! tar -xf "$work/factorio.tar.xz" -C "$work" || [ ! -x "$work/factorio/bin/x64/factorio" ]; then
        log "ERROR: unpacking Factorio $version failed"
    else
        swap_game "$work"
        case $? in
            0) rm -rf "$work"; return 0 ;;
            2)
                log "ERROR: installing Factorio $version failed and the previous files could not be put back; they are in $work/old"
                return 1
                ;;
        esac
        log "ERROR: installing Factorio $version failed, the previous files are back in place"
    fi
    rm -rf "$work"
    [ -n "$installed" ] && { log "Keeping installed Factorio $installed"; return 0; }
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

# A URL left by an earlier run must not be checked before the manager listens again.
[ -n "$FSM_LISTEN_URL_FILE" ] && rm -f "$FSM_LISTEN_URL_FILE"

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
