#!/bin/sh
# Docker HEALTHCHECK: the web UI answers. Address and port as the manager uses them:
# FSM_SERVER_IP / FSM_PORT, else server_ip / server_port from conf.json, else all
# addresses on port 80. Plain http first, then https for a manager with TLS enabled.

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

curl -fsk -o /dev/null --max-time 2 "http://$ip:${port:-80}/" ||
    curl -fsk -o /dev/null --max-time 2 "https://$ip:${port:-80}/"
