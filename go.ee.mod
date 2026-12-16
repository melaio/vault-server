// This is the module file of the ee edition (EDITION=ee, US-SH2.3.1).
// Build it with `go build -modfile=go.ee.mod -overlay=go.ee.overlay.json
// -tags ee ./...`: go.mod itself never names the EE module, so the core
// build and `go mod tidy` stay free of it.

module github.com/melaio/vault-server

go 1.27.5

require (
	github.com/coreos/go-oidc/v3 v3.21.0
	github.com/jackc/pgx/v5 v5.9.2
	github.com/melaio/vault-server-ee v0.1.1
	golang.org/x/crypto v0.46.0
	golang.org/x/oauth2 v0.36.0
	modernc.org/sqlite v1.40.1
	rsc.io/qr v0.2.0
)

require (
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/go-jose/go-jose/v4 v4.1.4 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.2 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/ncruces/go-strftime v0.1.9 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/exp v0.0.0-20250620022241-b7579e27df2b // indirect
	golang.org/x/sync v0.22.0 // indirect
	golang.org/x/sys v0.39.0 // indirect
	golang.org/x/text v0.41.0 // indirect
	modernc.org/libc v1.66.10 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.11.0 // indirect
)

// The EE source is the "ee" build context of the Dockerfile (or a checkout
// in ./vault-server-ee), not a download from the module proxy. The Dockerfile
// pins its version to the fixed tag in EE_VERSION.
replace github.com/melaio/vault-server-ee => ./vault-server-ee
