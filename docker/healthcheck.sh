#!/bin/sh
# Docker HEALTHCHECK: the web UI answers. The manager writes the URL it listens on to
# FSM_LISTEN_URL_FILE, so scheme, address and port follow its flags, FSM_* variables
# and conf.json. A manager that does not write it (an older release) is looked for on
# FSM_SERVER_IP / FSM_PORT, else server_ip / server_port from conf.json, else port 80,
# plain http first, then https.

answers() {
    curl -fsk -o /dev/null --max-time 2 "$1"
}

url_file=${FSM_LISTEN_URL_FILE:-/tmp/fsm-listen-url}
if [ -f "$url_file" ]; then
    url=$(head -n 1 "$url_file")
    case "$url" in
        http://* | https://*) answers "$url"; exit ;;
    esac
fi

conf=${FSM_HEALTHCHECK_CONF:-/opt/fsm-data/conf.json}

setting() {
    jq -r ".$1 // empty" "$conf" 2>/dev/null
}

ip=${FSM_SERVER_IP:-$(setting server_ip)}
port=${FSM_PORT:-$(setting server_port)}
case "$ip" in
    "" | 0.0.0.0 | "::" | "[::]") ip=127.0.0.1 ;;
    \[*) ;;
    *:*) ip="[$ip]" ;;
esac

answers "http://$ip:${port:-80}/" || answers "https://$ip:${port:-80}/"
