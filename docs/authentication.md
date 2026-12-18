# Authentication and HTTPS

`auth_mode` (`--auth-mode`, `FSM_AUTH_MODE`) selects how users are authenticated. The session cookie and `secure`
only matter for `local`.

| Mode | Behaviour |
|---|---|
| `local` (default) | Login form with users stored by the manager (`sqlite.db`). |
| `proxy` | A reverse proxy authenticates the user (Authelia, Authentik, ...) and passes the user name in a header. |
| `none` | No authentication. Everybody who can reach the manager has full control. Only for a trusted LAN; a warning is logged at startup. |

## Local mode

* On the first start a user `admin` with a random password is created and the password is printed in the log
  (`docker logs <container>` for Docker). Change it after logging in.
* Users have the role `admin` or `user`. **Only admins manage users** (list, add, remove); every user can change their own
  password. The last admin and your own user cannot be removed.
* Passwords are stored as bcrypt hashes. Sessions are cookies signed with `cookie_encryption_key`.
* Lost the password? See [FAQ](faq.md#i-lost-the-admin-password).

## Proxy mode

```json
{ "auth_mode": "proxy", "proxy_auth_header": "Remote-User", "proxy_trusted_cidrs": ["172.18.0.0/16"] }
```

* `proxy_trusted_cidrs` is **required** (no default): the IPs/CIDRs of your reverse proxies, e.g.
  `FSM_PROXY_TRUSTED_CIDRS=10.0.0.5,172.18.0.0/16`. The header is only honored when the direct peer address of the
  connection is in that list. `X-Forwarded-For` is never consulted. Other requests get 401.
* Make the list as narrow as possible. A whole Docker bridge network lets every container on it impersonate any user.
* The proxy must **overwrite** any client-supplied copy of the header, and the manager must not be reachable directly.
* The first time a user name is seen an `admin` user is created for it (with an unusable random password): everybody the
  proxy lets through may manage the server.
* Local login, password change and user management endpoints return 403 and are hidden in the UI.
* State-changing browser requests marked `Sec-Fetch-Site: cross-site` are rejected in `proxy` and `none` mode.
* Switching back to `local` later creates a new `admin` login (password in the log) if no user has a password.

### Traefik + Authelia

```yaml
http:
  middlewares:
    authelia:
      forwardAuth:
        address: "http://authelia:9091/api/authz/forward-auth"
        trustForwardHeader: true
        authResponseHeaders: ["Remote-User", "Remote-Groups", "Remote-Email"]
  routers:
    fsm:
      rule: Host(`fsm.example.com`)
      middlewares: [authelia]
      service: fsm
```

Authentik: use its forward-auth outpost with `authResponseHeaders=X-authentik-username` and set
`proxy_auth_header` to `X-authentik-username`.

### nginx (`auth_request`)

```nginx
location / {
    auth_request /auth;
    auth_request_set $user $upstream_http_remote_user;
    proxy_set_header Remote-User $user;   # overwrites a client supplied header
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;     # web socket (console)
    proxy_set_header Connection "upgrade";
}
```

### Caddy (`forward_auth`)

```
fsm.example.com {
    forward_auth authelia:9091 {
        uri /api/authz/forward-auth
        copy_headers Remote-User
    }
    reverse_proxy factorio-server-manager:80
}
```

Set `FSM_PROXY_TRUSTED_CIDRS` to the address of the proxy as the manager sees it.

## None mode

`/api/user/status` reports a synthetic `anonymous` administrator and the user endpoints are disabled. Use it only on a
trusted network or behind something that already protects the whole site (VPN, basic auth at the proxy).

## HTTPS

Either let a reverse proxy terminate TLS (and set `"secure": true` so the cookie gets the `Secure` flag), or serve
HTTPS with the manager itself:

```
./factorio-server-manager --tls-cert cert.pem --tls-key key.pem --port 8443
```

* Set both `tls_cert` and `tls_key` (PEM). One of them alone, or unreadable/mismatching files, stops the manager with an
  error.
* With TLS the cookie is always `Secure` and the web socket uses `wss://`.
* **Behaviour change:** the `secure` cookie flag defaults to `false` (older docs said `true`). A reverse proxy
  setup with HTTPS in front should set `"secure": true`.
* Quick self-signed certificate for testing:
  ```
  openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj "/CN=localhost" -keyout key.pem -out cert.pem
  ```
* Docker: mount the certificate and set `FSM_TLS_CERT`/`FSM_TLS_KEY`, see [Docker](docker.md#built-in-https).
