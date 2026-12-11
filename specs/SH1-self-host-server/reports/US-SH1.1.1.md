# Báo cáo US-SH1.1.1 — Docker image, cấu hình và lưu trữ

Trạng thái: `review`. Đã tick AC1, AC2, AC3, AC4, AC6, AC7; AC5, AC8, AC9, AC10 chuyển sang story sau (đánh dấu đã xử lý ở đây).

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | **Tick (2026-12-09).** Web vault nằm trong `web/` của repo; `Dockerfile` copy `web/`, chạy `pnpm install --frozen-lockfile` rồi `VITE_API_BASE='' pnpm build`, image chứa `/app/vault-server` và `/app/web/dist`. `bash scripts/image-test.sh` → `all checks passed`: `ok listens on :8080`, `ok GET /healthz 200 {"ok":true}`, `ok GET / serves index.html`, `ok /data/vault.db created` (chạy không biến môi trường nào, chỉ có volume). Lịch sử (trước khi gộp web vault): [Image test](US-SH1.1.1-image-test.log) qua 26/26 với web vault cục bộ phục vụ qua `git daemon`: `ok listens on :8080`, `ok /data/vault.db created`. **Test cục bộ không Docker (2026-12-09):** `VITE_API_BASE='' pnpm build` (pnpm 11.5.0) ra `dist/index.html` + `assets/index-DzAD6Li8.js`; `CGO_ENABLED=0 go build ./cmd/vault-server`; `env -i DATABASE_URL=sqlite://<tmp>/data/vault.db LISTEN_ADDR=127.0.0.1:28471 ./vault-server` → log `msg=listening addr=127.0.0.1:28471 … database=sqlite`, `/healthz` `{"ok":true}` 200, `GET /` và `/x/y` == `dist/index.html` (cmp), asset == file dist kèm `Cache-Control: public, max-age=31536000, immutable`, tạo `data/vault.db`; SIGTERM → `shutting down` rồi `stopped`. Chạy cục bộ không biến nào thì không được vì macOS không có `/data` (mặc định `:8080` và `sqlite:///data/vault.db` kiểm bằng `TestLoadDefaults`). Còn thiếu: clone từ `github.com/melaio/vault-web` public (chưa public, ../melaio-vault-web chưa có commit) bằng `WEB_VAULT_REF=<tag> scripts/image-test.sh`. |
| AC2 | `internal/web`: `TestHealth` (200 `{"ok":true}`; đóng DB → 503 `{"ok":false}`), `TestHealthBeforeMigrations` (503); contract `TestSysHealth/sqlite`, `TestSysHealth/postgres` PASS; image test `ok GET /healthz 200 {"ok":true}`. Tài liệu `docs/api/API-SYS-HEALTH.md`. |
| AC3 | **Tick (2026-12-09).** Postgres 17 (Docker, cổng 55432): `TEST_DATABASE_URL=… go test -race -p 1 -count=1 ./internal/store ./test/contract` → `ok internal/store`, `ok test/contract`, 0 FAIL (`TestSameMigrationsOnBothDatabases`, `TestMigrateAndTables`, `TestTimestampsHaveMilliseconds`, `TestEpoch`, `TestSysHealth`, `TestUnknownAPIPath` PASS trên SQLite và Postgres). Trước đó: `DATABASE_URL=postgres://…` dùng pgx; `TestSameMigrationsOnBothDatabases`, `TestMigrateAndTables/postgres`, `TestTimestampsHaveMilliseconds/postgres`, `TestEpoch/postgres`, contract `…/postgres` PASS trên Postgres 17 ở máy. Job CI (`ci.yml`, service Postgres) đã viết nhưng chưa chạy lần nào (repo chưa có commit/remote): chờ lần chạy CI đầu tiên. |
| AC4 | `TestSPA` (`/`, `/x/y` → `index.html`; `/assets/index-abc123.js` có `immutable`; asset thiếu → 404 không phải `index.html`), `TestGoPathsNeverServeIndex` (`/api/khong-co`, `/auth/*`, `/setup`, `/admin*`, `/app/sign-in`, `/extension/connect*`, GET/POST → 404 JSON `{"error":…}`), contract `TestUnknownAPIPath` (SQLite, Postgres); image test `ok GET /x/y serves index.html`, `ok asset … is immutable`, `ok GET /api/khong-co is JSON {"error":…}`. |
| AC5 | **Chuyển sang US-SH1.2.1 AC9.** Phần nền: `config.SecureCookies()`, `URL()`, `OIDCCallbackURL()` (`PUBLIC_URL/auth/oidc/callback`), `ClientIP()`/`Scheme()` chỉ tin `X-Forwarded-*` từ `TRUST_PROXY`: `TestPublicURL`, `TestClientIPAndScheme` (8 trường hợp) PASS. Chờ US-SH1.2.1/US-SH1.2.2/US-SH1.3.x dùng chúng cho redirect, cookie, OIDC và audit. |
| AC6 | `go test -tags dev ./internal/web`: `TestDevBuildSendsAPIID` (mọi route trong `Routes()` gửi đúng `X-Api-Id`) PASS; bản release: `TestReleaseBuildSendsNoAPIID` PASS; `TestEveryRouteHasAnID`. Image test: `ok release image sends no X-Api-Id`, `ok dev image sends X-Api-Id: API-SYS-HEALTH`. |
| AC7 | Image chạy `USER 65532:65532` (`ok image user is not root (65532:65532)`); `TestGracefulShutdown` (sau SIGTERM không nhận kết nối mới, request đang chạy xong 200, `run` trả nil), `TestShutdownWaitIsBounded` (quá hạn thì cắt, vẫn trả nil), `TestDefaultShutdownTimeoutIs10s`; image test `ok exit code 0 after SIGTERM`. |
| AC8 | **Chuyển sang US-SH1.3.1 AC9.** Phần nền: Mọi response có `nosniff`, `Referrer-Policy: no-referrer`, `X-Frame-Options: DENY`, CSP đầy đủ kèm `frame-ancestors 'none'`; HSTS khi `PUBLIC_URL` https: `TestSecurityHeaders` trên `/`, `/api/khong-co`, `/extension/connect`, …; `AllowFormAction` cho `/extension/connect*`: `TestAllowFormAction`; image test kiểm header trên 3 đường. Chờ các trang Go (`/setup`, đăng nhập, `/extension/connect`) và phép thử iframe trong trình duyệt. |
| AC9 | **Chuyển sang US-SH1.3.1 AC10.** Phần nền: Lần chạy đầu tạo `epoch`, `vault-server new-epoch` đổi nó: `TestEpoch` (SQLite, Postgres), `TestNewEpoch` (giữ qua khởi động lại, đổi sau lệnh); image test `ok new-epoch`; README có quy trình khôi phục. Chờ `epoch` trong `GET /api/extension/me` (API-EXT-ME, US-SH1.3.1) và ghi chú khác bản gốc trong contract test. |
| AC10 | **Chuyển sang US-SH1.5.1 AC11.** Phần nền: `.github/workflows/release.yml` (amd64+arm64, `:<version>` và `:latest`, SBOM, provenance, cosign keyless; chặn nếu `govulncheck`, contract test hoặc mục `CHANGELOG.md` không qua) và `CHANGELOG.md` đã viết; `govulncheck ./...` sạch ở máy. Chờ lần push tag `v*` đầu tiên và biến repository `WEB_VAULT_REF`. |

## Lệnh test và kết quả (2026-12-09, trên repo)

| Lệnh | Kết quả |
|---|---|
| `gofmt -l .`; `go vet ./... && go vet -tags dev ./...` | sạch |
| `go test -race -count=1 ./cmd/... ./internal/config ./internal/store ./internal/web ./test/contract` | 27 test PASS (13 subtest), 0 FAIL |
| `go test -race -count=1 -tags dev ./internal/web` | 8 test PASS, 0 FAIL |
| `TEST_DATABASE_URL=postgres://… go test -race -p 1 -count=1 ./internal/store ./test/contract` (Postgres 17) | 9 test PASS (10 subtest, SQLite + Postgres), 0 FAIL |
| `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` | không có lỗ hổng trong code được gọi |
| `bash scripts/image-test.sh` (web vault từ `web/`) | `all checks passed` ([log](US-SH1.1.1-image-test.log)) |

## Outside touches

- `go.mod`, `go.sum`: thêm driver `modernc.org/sqlite` v1.40.1 (BSD-3, không cần CGO) và `github.com/jackc/pgx/v5` v5.9.2 (MIT) cho AC1/AC3; pgx và `golang.org/x/text` v0.41.0 chọn để `govulncheck` sạch (AC10) mà vẫn build với Go 1.25.
- `test/contract`: bộ contract test mà AC3 và AC10 đòi (SQLite, Postgres qua `TEST_DATABASE_URL`, hoặc `BASE_URL`).
- `scripts/image-test.sh`: test tích hợp dựng image theo Required tests (AC1, AC2, AC4, AC6, AC7).
- `.dockerignore`: giữ `.env`, dữ liệu và `.git` ngoài build context của image (AC1).
- `.github/workflows/ci.yml`: service Postgres và test bản dev để contract test chạy trên cả hai DB trong CI (AC3, AC6).
- `CHANGELOG.md`: AC10 đòi mỗi release có mục trong đó.
- `docs/api/API-SYS-HEALTH.md`: Implementation notes và AGENTS.md đòi tài liệu cho endpoint mới.
- `.env.example`: thêm `WEB_DIR` cho đồng bộ với cấu hình code đọc (AGENTS.md).

## Ghi chú cho người duyệt

- Web vault được gộp vào `web/` của repo này (quyết định 2026-12-09); `WEB_VAULT_REF`/`WEB_VAULT_REPO` đã bỏ.
- Bảng mới không có ở bản gốc: `schema_migration` (theo dõi migration) và `server_meta` (giữ `epoch`, AC9).
- Biến môi trường mới `WEB_DIR` (mặc định `web/dist`, trong image `/app/web/dist`).
- Docker mặc định chờ 10 s rồi SIGKILL, bằng đúng thời gian server chờ request; README khuyên `--stop-timeout 15`.
- CSP của AC8 (`default-src 'self'`) chặt hơn thẻ meta CSP của web vault (`style-src 'unsafe-inline'`, `img-src data:`): web vault dùng `<style>` inline hay ảnh `data:` sẽ bị chặn.
