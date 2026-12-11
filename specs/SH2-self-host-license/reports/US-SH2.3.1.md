# Báo cáo US-SH2.3.1 — Module EE và image chính thức

Trạng thái: `review`. Đã tick AC1–AC6. Ngày 2026-12-11.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | Repo EE: `checker/checker.go` kiểm chữ ký Ed25519 bằng `publicKey` nhúng từ `checker/signing.pub` (`ed25519.Verify`); `TestEmbeddedPublicKey` PASS. `LICENSE` là license thương mại riêng (`LicenseRef-Melaio-EE`), không phải AGPL. Không có private key: `find` không thấy `*.key/*.pem/*.der/*.p8`, `.gitignore` chặn `*.key`, và `TestNoSigningKeyInRepo` PASS (quét cả repo, bỏ `.git`/`bin`). Bản test đầu tiên tự bắt chuỗi "PRIVATE" + " KEY" trong chính source của nó; đã sửa để ghép marker từ hai phần, lần chạy này trên file đã sửa. |
| AC2 | Core: `go build ./...` exit 0, `go vet ./...` exit 0, `go mod tidy -diff` không khác biệt. Binary core chạy được và trả `{"edition":"core","selfHosted":true,"version":"dev"}`; `go version -m` của binary core có 0 dep `vault-server-ee`. Contract suite core PASS. Giới hạn free 5 chỗ là mặc định của core (đã có test ở `internal/license` và contract). |
| AC3 | `Dockerfile` có `ARG EDITION=ee` (mặc định) và hai stage `server-core`/`server-ee`; stage ee lấy module từ build context `ee` (`COPY --from=ee`), `ARG EE_VERSION=v0.1.0`, `go.ee.mod` require `v0.1.0`. Build core: binary trong image có 0 dep EE. Build ee: `go version -m` trong image có `dep github.com/melaio/vault-server-ee v0.1.0` và `=> ./vault-server-ee`. CI/release checkout repo EE ở `ref: v0.1.0` và truyền context `ee`. |
| AC4 | Chạy hai image: core trả `{"edition":"core","selfHosted":true,"version":"dev"}`, ee trả `{"edition":"ee","selfHosted":true,"version":"dev"}` từ `GET /api/server/info`. Contract bản ee có `TestEditionIsEE` PASS. `scripts/image-test.sh` kiểm `edition` cho cả hai edition, "all checks passed". |
| AC5 | `checker/checker.go`: key `MLV1.<payload base64url>.<chữ ký base64url>` (`Prefix`, tách 3 phần bằng `.`), payload JSON `{licenseId, customer, seats, issuedAt, expiresAt}`, `seats` là JSON integer ≥ 6 (`MinSeats`, `strconv.Atoi`), thời gian RFC 3339 UTC bắt buộc hậu tố `Z` (`parseUTC`), `expiresAt` phải sau `issuedAt`. `TestValidKeyAccepted`, `TestSignWritesUTC` PASS. |
| AC6 | `TestRefusals` PASS cho: sai chữ ký, payload bị sửa, sai tiền tố (`MLV2`, `mlv1`), không phải key, sai số phần, chữ ký/payload không base64url, JSON hỏng, JSON không phải object, field sai kiểu, thiếu/null từng field, `seats` 5/0/6.5/"20", thời gian có offset/`+00:00`/không zone/chỉ ngày, hết hạn trước cấp — mọi ca trả `Free()` và đúng một câu lỗi, một dòng, không lặp key. `TestCheckOffline` PASS (mạng bị chặn) và `TestNoNetImports` PASS. |

## Lệnh test và kết quả (2026-12-11)

| Lệnh | Kết quả |
|---|---|
| `go build ./...` (core) | exit 0 |
| `go vet ./...` (core) | exit 0 |
| `go mod tidy -diff` (core) | không in gì |
| `go test -race -count=1 ./test/contract` (core, SQLite) | `ok go.…/test/contract 22.494s` |
| `go test -race -count=1 -overlay=go.ee.overlay.json -modfile=<ee.mod> -tags ee ./test/contract` (ee, SQLite) | `ok go.…/test/contract 22.101s` |
| `go test -race -count=1 … -tags ee ./test/contract -run 'TestServerInfo\|TestEditionIsEE' -v` | `TestEditionIsEE` PASS, `TestServerInfo` PASS |
| `go test ./...` ở repo EE (bản sao có file test AC1 đã sửa) | `checker` ok, `cmd/licensegen` ok |
| `go test ./checker -run 'TestValidKeyAccepted\|TestRefusals\|TestExpiry\|TestSignRefusesInvalidPayload\|TestMissingFieldNamesTheField\|TestEmptyKeyIsFree\|TestPastedKeyWithSpaces' -v` | 7 PASS, 0 FAIL |
| `docker build --build-arg EDITION=core -t vault-server:ac3-core .` | ok |
| `docker build --build-context ee=../melaio-vault-server-ee -t vault-server:ac3-ee .` | ok |
| `EDITION=core bash scripts/image-test.sh` | all checks passed |
| `EDITION=ee EE_CONTEXT=../melaio-vault-server-ee bash scripts/image-test.sh` | all checks passed |
| `gofmt -l` (hai file `.ee`), `bash -n scripts/image-test.sh`, parse YAML hai workflow | sạch |

Ở máy repo EE chưa publish nên `./vault-server-ee` chưa tồn tại; các lệnh build/contract bản ee ở trên chạy với modfile tạm (`-modfile=/tmp/go.ee.local.mod`, `replace` tuyệt đối tới `../melaio-vault-server-ee`). CI dùng đúng `go.ee.mod` với checkout `./vault-server-ee` ở tag `v0.1.0`.

## Outside touches

- `go.ee.mod` — module file của bản ee; giữ module EE ngoài `go.mod` để `go build ./...`/`go mod tidy` của core không cần nó (AC2/AC3).
- `go.ee.overlay.json` — đưa adapter và test `.ee` vào build ee mà không để file `.go` trong core (AC3/AC4).
- `test/contract/edition_ee_test.go.ee` — contract test riêng của bản ee, khẳng định `edition: ee` (AC4).
- `README.md` — Implementation notes yêu cầu ghi hai license và cách build `core`; thêm cách chạy contract bản ee.
- `.gitignore`, `.dockerignore` — bỏ qua checkout `vault-server-ee/` và `go.ee.sum` sinh ra khi build ee.
- `scripts/image-test.sh` — nhận `EDITION`/`EE_CONTEXT` và kiểm `edition` trên `/api/server/info` (AC3/AC4).
- `melaio-vault-server-ee/checker/no_secrets_test.go` — test AC1 ở repo EE (repo khác, không nằm trong `touches` của core).

## Ghi chú cho người duyệt

- Repo EE chưa có commit/tag và chưa publish; `ref: v0.1.0` trong CI/release chỉ chạy sau khi đẩy repo EE lên GitHub với tag `v0.1.0` (đổi tag ở `ci.yml`, `release.yml`, `go.ee.mod`, `EE_VERSION` nếu muốn tag khác). Bằng chứng ở máy dùng working tree làm context `ee`.
- Adapter EE dùng `-overlay` + `-modfile` để không đụng `go.mod`; `go mod tidy -diff` của core sạch.
- `scripts/image-test.sh` mặc định `EDITION=core` để chạy được khi không có repo EE.
- Exec bit của `scripts/image-test.sh` bị mất khi file được lưu qua công cụ; chạy `chmod +x scripts/image-test.sh`.
