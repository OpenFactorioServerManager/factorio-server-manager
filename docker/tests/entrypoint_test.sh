#!/bin/bash
# Unit tests for docker/entrypoint.sh. Plain bash, needs jq. No root, no network, no container:
# the entrypoint is sourced (FSM_ENTRYPOINT_LIB=1) and external commands are stubbed.
# Usage: docker/tests/entrypoint_test.sh [test_name ...]
HERE=$(cd "$(dirname "$0")" && pwd)
ENTRYPOINT=$HERE/../entrypoint.sh
DOCKER_DIR=$HERE/..
PASS=0
FAIL=0
FAILED=()

fail() { echo "    ASSERT FAILED: $*"; return 1; }
assert_eq() { [ "$1" = "$2" ] || fail "${3:-values differ}: expected '$2', got '$1'"; }
assert_contains() { case "$1" in *"$2"*) ;; *) fail "expected output to contain '$2', got: $1";; esac; }
assert_not_contains() { case "$1" in *"$2"*) fail "expected output NOT to contain '$2', got: $1";; esac; }
assert_file() { [ -e "$1" ] || fail "missing $1"; }
assert_no_file() { [ ! -e "$1" ] || fail "unexpected $1"; }

# --- fixture: fresh temp dirs, entrypoint sourced, commands stubbed -------------------------
setup() {
    T=$(mktemp -d)
    export FSM_ENTRYPOINT_LIB=1
    . "$ENTRYPOINT"
    unset FSM_ENTRYPOINT_LIB
    FSM_DATA=$T/fsm-data
    FACTORIO_DIR=$T/factorio
    FSM_APP_DIR=$T/fsm
    MOUNTINFO=$T/mountinfo
    CALLS=$T/calls
    mkdir -p "$FSM_DATA" "$FACTORIO_DIR" "$FSM_APP_DIR"
    : >"$MOUNTINFO"; : >"$CALLS"
    cp "$HERE/../../conf.json.example" "$FSM_APP_DIR/conf.json"
    # stubs (shell functions win over commands)
    curl() {
        local out="" a
        while [ $# -gt 0 ]; do
            case "$1" in --output) out=$2; shift ;; esac
            a="$a $1"; shift
        done
        case "$a" in
            *latest-releases*)
                echo "curl-api" >>"$CALLS"
                [ -n "$STUB_API_FAIL" ] && return 22
                echo "{\"stable\":{\"headless\":\"${STUB_STABLE:-2.0.60}\"},\"experimental\":{\"headless\":\"2.0.61\"}}"
                ;;
            *sha256sums*)
                echo "curl-sums" >>"$CALLS"
                [ -n "$STUB_SUMS_FAIL" ] && return 22
                # the stub download is "data\n"; STUB_BAD_SUM publishes a different checksum
                sum=$(echo data | sha256sum | cut -d' ' -f1)
                [ -n "$STUB_BAD_SUM" ] && sum=$(echo other | sha256sum | cut -d' ' -f1)
                echo "$sum  factorio-headless_linux_${STUB_SUM_VERSION:-2.0.61}.tar.xz"
                echo "0000  factorio-headless_linux_1.1.110.tar.xz"
                ;;
            *get-download*)
                echo "curl-download $a" >>"$CALLS"
                [ -n "$STUB_DL_FAIL" ] && return 22
                echo data >"$out"
                ;;
        esac
    }
    # unpacks a fake game: bin/x64/factorio and data/base/info.json (version "new")
    tar() {
        echo "tar $*" >>"$CALLS"
        [ -n "$STUB_TAR_FAIL" ] && return 2
        local dir="" a
        for a in "$@"; do [ "$prev" = "-C" ] && dir=$a; prev=$a; done
        mkdir -p "$dir/factorio/bin/x64" "$dir/factorio/data/base"
        echo bin >"$dir/factorio/bin/x64/factorio"; chmod +x "$dir/factorio/bin/x64/factorio"
        echo '{"version":"new"}' >"$dir/factorio/data/base/info.json"
        echo new >"$dir/factorio/config-path.cfg"
    }
    # STUB_MV_FAIL=<name> fails moving that entry of the unpacked game into $FACTORIO_DIR
    mv() {
        case "$1" in
            */factorio/"$STUB_MV_FAIL")
                [ -n "$STUB_MV_FAIL" ] && { echo "mv-fail $1" >>"$CALLS"; return 1; } ;;
        esac
        command mv "$@"
    }
    chown() { echo "chown $*" >>"$CALLS"; [ -z "$STUB_CHOWN_FAIL" ]; }
    id() { echo "${STUB_UID:-0}"; }
}
teardown() { command rm -rf "$T"; }
set_installed() { mkdir -p "$FACTORIO_DIR/data/base"; echo "{\"version\":\"$1\"}" >"$FACTORIO_DIR/data/base/info.json"; }
calls() { cat "$CALLS"; }

# --- warn_if_not_mounted ---------------------------------------------------------------------
test_warn_when_not_mounted() {
    echo "36 25 0:30 / /proc rw - proc proc rw" >"$MOUNTINFO"
    out=$(warn_if_not_mounted)
    assert_contains "$out" "WARNING: $FSM_DATA is not a mounted volume" &&
    assert_not_contains "$out" "anonymous"
}
test_warn_when_anonymous_volume() {
    h=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
    echo "719 915 253:0 /containers/storage/volumes/$h/_data $FSM_DATA rw - ext4 /dev/x rw" >"$MOUNTINFO"
    out=$(warn_if_not_mounted)
    assert_contains "$out" "is an anonymous volume" && assert_not_contains "$out" "not a mounted volume"
}
test_anonymous_volume_docker_layout() {
    h=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
    echo "719 915 8:1 /var/lib/docker/volumes/$h/_data $FSM_DATA rw - ext4 /dev/sda1 rw" >"$MOUNTINFO"
    assert_contains "$(warn_if_not_mounted)" "anonymous volume"
}
test_no_warning_for_named_volume() {
    echo "719 915 8:1 /var/lib/docker/volumes/fsm-data/_data $FSM_DATA rw - ext4 /dev/sda1 rw" >"$MOUNTINFO"
    assert_eq "$(warn_if_not_mounted)" ""
}
test_no_warning_for_bind_mount() {
    echo "719 915 8:1 /srv/fsm-data $FSM_DATA rw - ext4 /dev/sda1 rw" >"$MOUNTINFO"
    assert_eq "$(warn_if_not_mounted)" ""
}
test_warn_missing_mountinfo_file() {
    MOUNTINFO=$T/does-not-exist
    assert_contains "$(warn_if_not_mounted)" "not a mounted volume"
}

# --- init_config / migrate_data_paths --------------------------------------------------------
test_init_config_rcon_pass_with_quotes_not_logged() {
    pass='a"b\\c'"'"'d $x'
    out=$(RCON_PASS=$pass init_config 2>&1); rc=$?
    assert_eq $rc 0 && assert_eq "$(jq -r .rcon_pass "$FSM_DATA/conf.json")" "$pass" &&
    assert_not_contains "$out" "$pass"
}
test_init_config_without_rcon_pass_keeps_example() {
    want=$(jq -r .rcon_pass "$FSM_APP_DIR/conf.json")
    RCON_PASS= init_config >/dev/null
    assert_eq "$(jq -r .rcon_pass "$FSM_DATA/conf.json")" "$want"
}
test_init_config_data_paths_and_rcon() {
    RCON_PASS=secret123 init_config >/dev/null
    assert_eq "$(jq -r .rcon_pass "$FSM_DATA/conf.json")" secret123 &&
    assert_eq "$(jq -r .sq_lite_database_file "$FSM_DATA/conf.json")" "$FSM_DATA/sqlite.db" &&
    assert_eq "$(jq -r .log_file "$FSM_DATA/conf.json")" "$FSM_DATA/factorio-server-manager.log"
}
test_migrate_adds_keys_to_old_conf() {
    echo '{"rcon_pass":"x","server_port":"80"}' >"$FSM_DATA/conf.json"
    out=$(migrate_data_paths)
    assert_eq "$(jq -r .factorio_credentials_file "$FSM_DATA/conf.json")" "$FSM_DATA/factorio.auth" &&
    assert_eq "$(jq -r .mod_pack_dir "$FSM_DATA/conf.json")" "$FSM_DATA/mod_packs" &&
    assert_eq "$(jq -r .rcon_pass "$FSM_DATA/conf.json")" x "other keys kept" &&
    assert_contains "$out" "now point into"
}
test_migrate_idempotent_and_quiet() {
    echo '{"rcon_pass":"x"}' >"$FSM_DATA/conf.json"
    migrate_data_paths >/dev/null
    before=$(cat "$FSM_DATA/conf.json")
    out=$(migrate_data_paths)
    assert_eq "$out" "" "second run must be silent" && assert_eq "$(cat "$FSM_DATA/conf.json")" "$before"
}
test_migrate_keeps_user_values_and_does_not_copy() {
    echo '{"factorio_credentials_file":"/custom/f.auth","mod_pack_dir":"/custom/packs"}' >"$FSM_DATA/conf.json"
    echo old >"$FSM_APP_DIR/factorio.auth"; mkdir "$FSM_APP_DIR/mod_packs"
    migrate_data_paths >/dev/null
    assert_eq "$(jq -r .factorio_credentials_file "$FSM_DATA/conf.json")" /custom/f.auth &&
    assert_eq "$(jq -r .mod_pack_dir "$FSM_DATA/conf.json")" /custom/packs &&
    assert_no_file "$FSM_DATA/factorio.auth" && assert_no_file "$FSM_DATA/mod_packs"
}
test_migrate_copies_old_files() {
    echo '{"rcon_pass":"x"}' >"$FSM_DATA/conf.json"
    echo '{"username":"old"}' >"$FSM_APP_DIR/factorio.auth"
    mkdir -p "$FSM_APP_DIR/mod_packs/pack1"; echo hi >"$FSM_APP_DIR/mod_packs/pack1/f.txt"
    out=$(migrate_data_paths)
    assert_eq "$(cat "$FSM_DATA/factorio.auth")" '{"username":"old"}' &&
    assert_eq "$(cat "$FSM_DATA/mod_packs/pack1/f.txt")" hi &&
    assert_contains "$out" "migrated" &&
    assert_file "$FSM_APP_DIR/factorio.auth" "old copy is left in place"
}
test_migrate_never_overwrites() {
    echo '{"rcon_pass":"x"}' >"$FSM_DATA/conf.json"
    echo new >"$FSM_DATA/factorio.auth"; mkdir -p "$FSM_DATA/mod_packs/mine"
    echo old >"$FSM_APP_DIR/factorio.auth"; mkdir -p "$FSM_APP_DIR/mod_packs/theirs"
    migrate_data_paths >/dev/null
    assert_eq "$(cat "$FSM_DATA/factorio.auth")" new &&
    assert_file "$FSM_DATA/mod_packs/mine" && assert_no_file "$FSM_DATA/mod_packs/theirs"
}

# --- install_game / version skip -------------------------------------------------------------
test_skip_download_explicit_version_matches() {
    set_installed 2.0.60; FACTORIO_VERSION=2.0.60
    out=$(install_game); rc=$?
    assert_eq $rc 0 && assert_contains "$out" "skipping download" &&
    assert_not_contains "$(calls)" "curl-download" && assert_not_contains "$(calls)" "curl-api"
}
test_skip_download_stable_resolves_to_installed() {
    set_installed 2.0.60; FACTORIO_VERSION=stable
    out=$(install_game)
    assert_contains "$out" "skipping download" && assert_not_contains "$(calls)" "curl-download"
}
test_latest_uses_experimental_version() {
    set_installed 2.0.61; FACTORIO_VERSION=latest
    out=$(install_game)
    assert_contains "$out" "skipping download" && assert_not_contains "$(calls)" "curl-download"
}
test_download_when_stable_is_newer() {
    set_installed 2.0.50; FACTORIO_VERSION=stable
    install_game >/dev/null
    assert_contains "$(calls)" "curl-download" && assert_contains "$(calls)" "tar -xf" &&
    assert_contains "$(calls)" "-C $T"
}
test_download_when_explicit_version_differs() {
    set_installed 2.0.60; FACTORIO_VERSION=2.0.61
    out=$(install_game)
    assert_contains "$out" "Installing Factorio 2.0.61 (installed: 2.0.60)" && assert_contains "$(calls)" "get-download/2.0.61/headless"
}
test_download_when_nothing_installed() {
    FACTORIO_VERSION=stable
    out=$(install_game)
    assert_contains "$out" "installed: none" && assert_contains "$(calls)" "curl-download"
}
test_api_failure_keeps_installed() {
    set_installed 2.0.50; FACTORIO_VERSION=stable; STUB_API_FAIL=1
    out=$(install_game); rc=$?
    assert_eq $rc 0 && assert_contains "$out" "keeping installed 2.0.50" && assert_not_contains "$(calls)" "curl-download"
}
test_download_failure_keeps_installed() {
    set_installed 2.0.50; FACTORIO_VERSION=2.0.61; STUB_DL_FAIL=1
    install_game >/dev/null; rc=$?
    assert_eq $rc 0 && assert_not_contains "$(calls)" "tar -xf"
}
test_download_failure_without_install_fails() {
    FACTORIO_VERSION=2.0.61; STUB_DL_FAIL=1
    out=$(install_game); rc=$?
    assert_eq $rc 1 && assert_contains "$out" "ERROR: downloading Factorio" && assert_not_contains "$(calls)" "tar -xf"
}
test_download_replaces_game_files_keeps_volumes() {
    set_installed 2.0.50; FACTORIO_VERSION=2.0.61
    mkdir -p "$FACTORIO_DIR/saves" && echo keep >"$FACTORIO_DIR/saves/a.zip"
    install_game >/dev/null; rc=$?
    assert_eq $rc 0 && assert_eq "$(installed_version)" new &&
    assert_eq "$(cat "$FACTORIO_DIR/saves/a.zip")" keep && assert_no_file "$FACTORIO_DIR/.fsm-install"
}
test_checksum_verified_on_download() {
    FACTORIO_VERSION=2.0.61
    out=$(install_game); rc=$?
    assert_eq $rc 0 && assert_contains "$(calls)" "curl-sums" && assert_not_contains "$out" "WARNING" &&
    assert_eq "$(installed_version)" new
}
test_checksum_mismatch_keeps_installed() {
    set_installed 2.0.50; FACTORIO_VERSION=2.0.61; STUB_BAD_SUM=1
    out=$(install_game); rc=$?
    assert_eq $rc 0 && assert_contains "$out" "does not match its published checksum" &&
    assert_not_contains "$(calls)" "tar -xf" && assert_eq "$(installed_version)" 2.0.50 &&
    assert_no_file "$FACTORIO_DIR/.fsm-install"
}
test_checksum_mismatch_without_install_fails() {
    FACTORIO_VERSION=2.0.61; STUB_BAD_SUM=1
    install_game >/dev/null; rc=$?
    assert_eq $rc 1 && assert_eq "$(installed_version)" ""
}
test_checksum_list_unavailable_warns_and_installs() {
    FACTORIO_VERSION=2.0.61; STUB_SUMS_FAIL=1
    out=$(install_game); rc=$?
    assert_eq $rc 0 && assert_contains "$out" "could not fetch the Factorio checksums" && assert_eq "$(installed_version)" new
}
test_checksum_missing_entry_warns_and_installs() {
    FACTORIO_VERSION=2.0.62
    out=$(install_game); rc=$?
    assert_eq $rc 0 && assert_contains "$out" "no published checksum for Factorio 2.0.62"
}
test_unpack_failure_keeps_installed() {
    set_installed 2.0.50; FACTORIO_VERSION=2.0.61; STUB_TAR_FAIL=1
    out=$(install_game); rc=$?
    assert_eq $rc 0 && assert_contains "$out" "unpacking Factorio 2.0.61 failed" &&
    assert_eq "$(installed_version)" 2.0.50 && assert_no_file "$FACTORIO_DIR/.fsm-install"
}
test_swap_failure_rolls_back() {
    set_installed 2.0.50; FACTORIO_VERSION=2.0.61; STUB_MV_FAIL=data
    mkdir -p "$FACTORIO_DIR/bin/x64" "$FACTORIO_DIR/saves"
    echo oldbin >"$FACTORIO_DIR/bin/x64/factorio"; echo keep >"$FACTORIO_DIR/saves/a.zip"
    out=$(install_game); rc=$?
    # bin was already swapped when data failed: it must be the old one again, and the
    # file only the new version has must be gone
    assert_eq $rc 0 && assert_contains "$out" "the previous files are back in place" &&
    assert_contains "$(calls)" "mv-fail" && assert_eq "$(installed_version)" 2.0.50 &&
    assert_eq "$(cat "$FACTORIO_DIR/bin/x64/factorio")" oldbin && assert_no_file "$FACTORIO_DIR/config-path.cfg" &&
    assert_eq "$(cat "$FACTORIO_DIR/saves/a.zip")" keep && assert_no_file "$FACTORIO_DIR/.fsm-install"
}
test_swap_failure_without_install_fails() {
    FACTORIO_VERSION=2.0.61; STUB_MV_FAIL=data
    out=$(install_game); rc=$?
    assert_eq $rc 1 && assert_eq "$(installed_version)" "" && assert_no_file "$FACTORIO_DIR/bin"
}
test_interrupted_swap_restored_on_next_start() {
    # a swap cut off after data and config-path.cfg were moved in, bin not yet
    work="$FACTORIO_DIR/.fsm-install"
    mkdir -p "$work/old/data/base" "$FACTORIO_DIR/data/base" "$FACTORIO_DIR/bin"
    echo '{"version":"2.0.50"}' >"$work/old/data/base/info.json"
    echo '{"version":"new"}' >"$FACTORIO_DIR/data/base/info.json"
    echo new >"$FACTORIO_DIR/config-path.cfg"; echo oldbin >"$FACTORIO_DIR/bin/factorio"
    echo config-path.cfg >"$work/added"; : >"$work/swapping"
    FACTORIO_VERSION=2.0.50
    out=$(install_game); rc=$?
    assert_eq $rc 0 && assert_contains "$out" "cut off, putting the previous version back" &&
    assert_eq "$(installed_version)" 2.0.50 && assert_no_file "$FACTORIO_DIR/config-path.cfg" &&
    assert_eq "$(cat "$FACTORIO_DIR/bin/factorio")" oldbin && assert_no_file "$work" &&
    assert_not_contains "$(calls)" "curl-download"
}
test_finished_swap_leaves_no_marker() {
    set_installed 2.0.50; FACTORIO_VERSION=2.0.61
    install_game >/dev/null
    FACTORIO_VERSION=new
    out=$(install_game)
    assert_not_contains "$out" "cut off" && assert_eq "$(installed_version)" new
}
test_stable_does_not_cross_major_release() {
    set_installed 2.0.60; FACTORIO_VERSION=stable; STUB_STABLE=2.1.5
    out=$(install_game); rc=$?
    assert_eq $rc 0 && assert_contains "$out" "a major update from the installed 2.0.60" &&
    assert_not_contains "$(calls)" "curl-download"
}
test_major_update_allowed_by_setting() {
    set_installed 2.0.60; FACTORIO_VERSION=stable; STUB_STABLE=2.1.5; STUB_SUM_VERSION=2.1.5
    FACTORIO_ALLOW_MAJOR_UPDATE=true install_game >/dev/null
    assert_contains "$(calls)" "get-download/2.1.5/headless"
}
test_explicit_version_may_cross_major_release() {
    set_installed 2.0.60; FACTORIO_VERSION=2.1.5
    install_game >/dev/null
    assert_contains "$(calls)" "get-download/2.1.5/headless"
}
test_installed_version_reads_info_json() {
    set_installed 1.2.3
    assert_eq "$(installed_version)" 1.2.3 &&
    command rm "$FACTORIO_DIR/data/base/info.json" && assert_eq "$(installed_version)" ""
}

# --- PUID / PGID -----------------------------------------------------------------------------
test_default_runs_as_root_unchanged() {
    STUB_UID=0 PUID=0 PGID=0
    ! drop_privileges_wanted || fail "PUID=PGID=0 must not drop privileges"
}
test_puid_triggers_drop_when_root() {
    STUB_UID=0 PUID=1000 PGID=1000; drop_privileges_wanted || fail "expected drop"
}
test_pgid_only_triggers_drop() {
    STUB_UID=0 PUID=0 PGID=1000; drop_privileges_wanted || fail "expected drop"
}
test_no_drop_when_already_non_root() {
    STUB_UID=1000 PUID=1000 PGID=1000
    ! drop_privileges_wanted || fail "already non-root: nothing to drop"
}
test_ids_numeric_validation() {
    PUID=1000 PGID=1000; ids_are_numeric || fail "numeric rejected"
    PUID=abc PGID=1000; ! ids_are_numeric || fail "alpha PUID accepted"
    PUID=1000 PGID="1 2"; ! ids_are_numeric || fail "space accepted"
    PUID='$(x)' PGID=1; ! ids_are_numeric || fail "shell syntax accepted"
}
test_fix_ownership_chowns_foreign_dirs() {
    PUID=$(( $(command id -u) + 1 )) PGID=$(( $(command id -g) + 1 ))
    out=$(fix_ownership); c=$(calls)
    for d in "$FSM_DATA" "$FACTORIO_DIR/saves" "$FACTORIO_DIR/mods" "$FACTORIO_DIR/config"; do
        assert_contains "$c" "chown -R $PUID:$PGID $d" || return 1
    done
    assert_contains "$c" "chown $PUID:$PGID $FACTORIO_DIR" && assert_contains "$c" "chown $PUID:$PGID $FSM_APP_DIR"
}
test_fix_ownership_skips_recursive_when_owned() {
    PUID=$(command id -u) PGID=$(command id -g)
    mkdir -p "$FACTORIO_DIR/saves" "$FACTORIO_DIR/mods" "$FACTORIO_DIR/config" "$FACTORIO_DIR/data"
    fix_ownership >/dev/null
    assert_not_contains "$(calls)" "chown -R"
}
test_fix_ownership_game_files_recursive_when_root_installed() {
    PUID=$(( $(command id -u) + 1 )) PGID=$(command id -g)
    mkdir -p "$FACTORIO_DIR/data"
    fix_ownership >/dev/null
    assert_contains "$(calls)" "chown -R $PUID:$PGID $FACTORIO_DIR"$'\n'
}
test_fix_ownership_fails_when_chown_fails() {
    PUID=$(( $(command id -u) + 1 )) PGID=$(command id -g) STUB_CHOWN_FAIL=1
    out=$( (fix_ownership) ); rc=$?
    assert_eq $rc 1 && assert_contains "$out" "ERROR: cannot chown"
}

# --- healthcheck.sh --------------------------------------------------------------------------
# runs the healthcheck with a curl on PATH that logs the URL; STUB_HTTP_FAIL / STUB_HTTPS_FAIL
# make the plain or TLS request fail
healthcheck() {
    mkdir -p "$T/bin"
    cat >"$T/bin/curl" <<'EOS'
#!/bin/sh
for a; do url=$a; done
echo "curl $url" >>"$CALLS"
case "$url" in
    http://*) [ -z "$STUB_HTTP_FAIL" ] ;;
    https://*) [ -z "$STUB_HTTPS_FAIL" ] ;;
esac
EOS
    chmod +x "$T/bin/curl"
    CALLS="$CALLS" PATH="$T/bin:$PATH" FSM_LISTEN_URL_FILE="$T/listen-url" FSM_HEALTHCHECK_CONF="$FSM_APP_DIR/conf.json" \
        FSM_PORT="${FSM_PORT:-}" FSM_SERVER_IP="${FSM_SERVER_IP:-}" \
        STUB_HTTP_FAIL="${STUB_HTTP_FAIL:-}" STUB_HTTPS_FAIL="${STUB_HTTPS_FAIL:-}" \
        sh "$DOCKER_DIR/healthcheck.sh"
}
set_conf() { jq "$1" "$FSM_APP_DIR/conf.json" >"$T/c.json" && mv "$T/c.json" "$FSM_APP_DIR/conf.json"; }
test_healthcheck_default_port() {
    healthcheck; rc=$?
    assert_eq $rc 0 && assert_eq "$(calls)" "curl http://127.0.0.1:80/"
}
test_healthcheck_port_from_conf() {
    set_conf '.server_port = "8080"'
    healthcheck
    assert_eq "$(calls)" "curl http://127.0.0.1:8080/"
}
test_healthcheck_fsm_port_wins() {
    set_conf '.server_port = "8080"'
    FSM_PORT=9090 healthcheck
    assert_eq "$(calls)" "curl http://127.0.0.1:9090/"
}
test_healthcheck_falls_back_to_https() {
    STUB_HTTP_FAIL=1 healthcheck; rc=$?
    assert_eq $rc 0 && assert_contains "$(calls)" "curl https://127.0.0.1:80/"
}
test_healthcheck_unhealthy_when_nothing_answers() {
    STUB_HTTP_FAIL=1 STUB_HTTPS_FAIL=1 healthcheck; rc=$?
    [ $rc -ne 0 ] || fail "healthy without an answer"
}
test_healthcheck_uses_bound_address() {
    set_conf '.server_ip = "10.1.2.3"'
    healthcheck
    assert_eq "$(calls)" "curl http://10.1.2.3:80/" || return 1
    : >"$CALLS"; FSM_SERVER_IP=::1 healthcheck
    assert_eq "$(calls)" "curl http://[::1]:80/"
}
test_healthcheck_uses_url_of_the_manager() {
    # conf.json and FSM_PORT say otherwise (a flag wins over both): only the written URL counts
    set_conf '.server_port = "80"'
    echo "https://127.0.0.1:8080/" >"$T/listen-url"
    FSM_PORT=9090 healthcheck; rc=$?
    assert_eq $rc 0 && assert_eq "$(calls)" "curl https://127.0.0.1:8080/"
}
test_healthcheck_unhealthy_when_manager_url_does_not_answer() {
    echo "http://127.0.0.1:8080/" >"$T/listen-url"
    STUB_HTTP_FAIL=1 healthcheck; rc=$?
    [ $rc -ne 0 ] || fail "healthy without an answer" || return 1
    assert_eq "$(calls)" "curl http://127.0.0.1:8080/"
}
test_healthcheck_ignores_a_file_without_url() {
    echo "-K/etc/passwd" >"$T/listen-url"
    healthcheck
    assert_eq "$(calls)" "curl http://127.0.0.1:80/"
}
test_images_set_listen_url_file() {
    for f in Dockerfile Dockerfile-local; do
        grep -q 'FSM_LISTEN_URL_FILE=/tmp/fsm-listen-url' "$DOCKER_DIR/$f" || fail "$f does not set FSM_LISTEN_URL_FILE" || return 1
    done
    grep -q 'rm -f "$FSM_LISTEN_URL_FILE"' "$ENTRYPOINT" || fail "entrypoint keeps a stale URL file"
}
test_dockerfiles_use_healthcheck_script() {
    for f in Dockerfile Dockerfile-local; do
        grep -q 'healthcheck.sh' "$DOCKER_DIR/$f" && grep -q 'HEALTHCHECK .*CMD \["/opt/healthcheck.sh"\]' "$DOCKER_DIR/$f" ||
            fail "$f does not use healthcheck.sh" || return 1
    done
}

# --- static checks of the image definition (TZ, volumes, compatibility) ----------------------
test_dockerfiles_install_tzdata_for_TZ() {
    for f in Dockerfile Dockerfile-local; do
        grep -q "tzdata" "$DOCKER_DIR/$f" || fail "$f does not install tzdata" || return 1
    done
}
test_dockerfiles_declare_original_volumes() {
    for f in Dockerfile Dockerfile-local; do
        grep -qx "VOLUME /opt/fsm-data /opt/factorio/saves /opt/factorio/mods /opt/factorio/config" "$DOCKER_DIR/$f" ||
            fail "$f VOLUME line missing/changed" || return 1
    done
}
test_dockerfiles_keep_ports_env_entrypoint() {
    for f in Dockerfile Dockerfile-local; do
        grep -q "EXPOSE 80/tcp 34197/udp" "$DOCKER_DIR/$f" && grep -q 'FACTORIO_VERSION=stable' "$DOCKER_DIR/$f" &&
            grep -q 'ENTRYPOINT \["/opt/entrypoint.sh"\]' "$DOCKER_DIR/$f" || fail "$f changed ports/env/entrypoint" || return 1
    done
}
test_dockerfiles_base_image_arg_default_ubuntu() {
    for f in Dockerfile Dockerfile-local; do
        grep -qx "ARG BASE_IMAGE=ubuntu:24.04" "$DOCKER_DIR/$f" && grep -qx 'FROM ${BASE_IMAGE}' "$DOCKER_DIR/$f" ||
            fail "$f base image arg" || return 1
    done
}
test_compose_files_no_old_modpack_mount() {
    for f in docker-compose.yaml docker-compose.simple.yaml; do
        ! grep -q "/opt/fsm/mod_packs" "$DOCKER_DIR/$f" || fail "$f still mounts /opt/fsm/mod_packs" || return 1
        grep -q ":/opt/fsm-data" "$DOCKER_DIR/$f" || fail "$f lost the /opt/fsm-data mapping" || return 1
    done
}
test_entrypoint_defaults_unchanged() {
    # production paths and the exec line must keep working for existing compose setups
    grep -qx 'FSM_DATA=/opt/fsm-data' "$ENTRYPOINT" && grep -qx 'FACTORIO_DIR=/opt/factorio' "$ENTRYPOINT" &&
    grep -qx 'FSM_APP_DIR=/opt/fsm' "$ENTRYPOINT" && grep -qx 'MOUNTINFO=/proc/self/mountinfo' "$ENTRYPOINT" &&
    grep -q -- '--conf $FSM_DATA/conf.json --dir $FACTORIO_DIR "$@"' "$ENTRYPOINT" || fail "entrypoint defaults changed"
}

# --- runner ----------------------------------------------------------------------------------
if [ $# -gt 0 ]; then TESTS=("$@"); else TESTS=($(declare -F | awk '{print $3}' | grep '^test_')); fi
for t in "${TESTS[@]}"; do
    out=$( ( setup; trc=0; "$t" || trc=$?; teardown; exit $trc ) 2>&1 ); rc=$?
    if [ $rc -eq 0 ]; then PASS=$((PASS+1)); echo "ok   $t"
    else FAIL=$((FAIL+1)); FAILED+=("$t"); echo "FAIL $t"; echo "$out" | sed 's/^/    /'; fi
done
echo "$PASS passed, $FAIL failed"
[ $FAIL -eq 0 ]
