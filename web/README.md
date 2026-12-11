# Web vault

The static web vault the server serves at the same origin: a React + Vite app
in TypeScript (screens `SCR-VAULTWEB-*`). All encryption happens here; the
server only sees ciphertext.

## Build and test

```sh
pnpm install
pnpm typecheck
pnpm test
pnpm build      # dist/
```

The image builds `dist/` and the server serves it (in the image:
`/app/web/dist`; locally, run the server with `WEB_DIR=web/dist`).

## Development

`pnpm dev` serves the app on <http://localhost:5173> and forwards `/api` to
`MELAIO_DEV_API` (default `http://localhost:8080`, the server's default
address). Set `VITE_API_BASE` to call another server; when that server is on a
different origin, add this app's origin to its `CORS_ORIGINS`, and to
`WEB_ORIGINS` so a pairing can send the code back here.

The unlock flow is the account keyring (P106): connect the browser, open the
keyring with the master password, then read the vault. The unlocked keys stay
in memory; a reload or 10 idle minutes lock it.
