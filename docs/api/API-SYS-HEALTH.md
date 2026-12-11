---
id: API-SYS-HEALTH
title: Health check
method: GET
path: /healthz
screens: []
---
# API-SYS-HEALTH — Health check

`GET /healthz`

Tells a container runtime, a load balancer or a monitor whether the server can
serve requests. No screen of the Melaio clients calls it.

This endpoint exists only on the self-hosted server; melaio.com has no
equivalent.

## Request

No authentication, no parameters, no body.

## Responses

| Status | Body | When |
|---|---|---|
| `200` | `{"ok":true}` | The migrations have run and the database answers. |
| `503` | `{"ok":false}` | The migrations have not finished, or the database does not answer within 2 seconds. |

Both responses are `application/json; charset=utf-8` with
`Cache-Control: no-store`. The reason of a `503` is written to the server's
log, never to the response.

In a dev build the response carries `X-Api-Id: API-SYS-HEALTH`.

## Example

```sh
$ curl -s http://localhost:8080/healthz
{"ok":true}
```

## Tests

- Contract: `test/contract/sys_test.go` (`TestSysHealth`), on SQLite and
  PostgreSQL.
- Unit: `internal/web/server_test.go` (`TestHealth`,
  `TestHealthBeforeMigrations`).
