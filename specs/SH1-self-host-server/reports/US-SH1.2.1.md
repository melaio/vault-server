# Báo cáo US-SH1.2.1 — Tài khoản local và phiên đăng nhập

Trạng thái: `review`. Đã tick AC1–AC9.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | Mỗi lần khởi động mà chưa có tài khoản, `web.New` → `auth.StartSetup` tạo token 256 bit (base64url) và ghi log `WARN … setup_token=…`. `TestSetupTokenAtEachStart` kiểm: token ≥ 43 ký tự, lần khởi động sau cho token khác, token cũ bị 403, đã có tài khoản thì không log token và `GET /setup` → 404. `TestSetup` (auth) kiểm: thiếu, sai hoặc của lần trước → `ErrBadSetupToken`, không tạo tài khoản nào; 11 ký tự → `ErrShortPassword`; gọi lại → `ErrSetupDone`. Contract `TestAuthSetup` (SQLite, Postgres): thiếu token 403, sai token 403 `"that setup token isn't valid"`, 11 ký tự 400, đúng token 201 (role `root`), gọi lại 404, `GET /setup` 404. **Chạy lại trên repo (2026-12-09):** `go test -race -count=1 -run 'TestSetup$\|TestSetupTokenAtEachStart\|TestPasswordLengthEverywhere\|TestAuthSetup' ./internal/auth ./internal/web ./test/contract` → `TestSetup`, `TestSetupTokenAtEachStart`, `TestPasswordLengthEverywhere`, `TestAuthSetup/sqlite` PASS, 3 package ok. **End to end trên binary** (`go build ./cmd/vault-server`, khởi động 3 lần trên cùng một file SQLite): lần 1 và lần 2 log `level=WARN msg="this server has no account yet: …" setup_url=http://localhost:8080/setup setup_token=…`; token dài 43 ký tự, hai lần khác nhau. Không token → `403 {"error":"that setup token isn't valid"}`; token của lần 1 → 403; `GET /setup` vẫn 200 (chưa tạo gì); token của lần 2 → 201; dùng lại token đó → `404 {"error":"Not found"}`; `GET /setup` → 404; lần khởi động thứ 3 (đã có tài khoản) không log `setup_token`. |
| AC2 | Cookie `melaio_session` có `HttpOnly`, `SameSite=Lax`, `Path=/`, `Max-Age=604800`; `Secure` chỉ khi `PUBLIC_URL` là https (`TestSessionCookieAndRedirect`, chạy cả http lẫn https). Sai mật khẩu và email lạ nhận cùng một câu lỗi, 401 `"that email or password isn't right"` (`TestSignInErrorsAndLimit`). Sai 5 lần thì lần thứ 6 nhận 429 kèm `Retry-After: 900`; email khác hoặc IP khác không bị chặn; sau 15 phút hết chặn (`TestLimiter`, `TestSignInLimit`). Contract `TestAuthBearerSession` kiểm 401 và các cờ cookie. |
| AC3 | `HashPassword` dùng argon2id (`$argon2id$v=19$m=19456,t=2,p=1$…`): `TestHashPassword`, `TestPasswordStoredAsArgon2id`. `TestNoPlainPassword` quét mọi bảng SQLite và toàn bộ log sau khi setup, đăng nhập sai, đổi mật khẩu và đăng ký: không có mật khẩu rõ nào; DB có đúng 2 hash argon2id. |
| AC4 | Màn hình SCR-ADMIN-USERS và API-ADMIN-INVITE tạo link `PUBLIC_URL/auth/sign-up?invite=…`; DB chỉ lưu sha256 của token. `TestInvites`: hết hạn đúng 7 ngày (còn dùng được ở 7 ngày − 1 ms, hỏng ở 7 ngày); dùng lần hai → `ErrBadInvite`; không có link thì `ErrInviteNeeded`; có `OPEN_SIGNUP` thì đăng ký được. `TestAdminInviteAndLock`: link hiện trên trang (201); dùng lần hai → 410; không có link → 403; member không được mời (403). `TestOpenSignup` (config). Contract `TestAuthInviteLink`. |
| AC5 | `TestAppSignIn`: port `""`, `abc`, `0`, `1023`, `65536`, `8080.5`, `-1` → 400; chưa có phiên → 302 tới `https://vault.example.com/auth/sign-in?next=/app/sign-in%3Fport…`; có phiên (port 1024 và 65535) → 302 tới `http://127.0.0.1:<port>/callback?token=…&state=…` với một phiên riêng cho app, token này gọi được `/api/teams`; có `Cache-Control: no-store`. Contract `TestAuthBearerSession`: 302 tới `127.0.0.1:43210/callback`, port 80 → 400. |
| AC6 | Route chỉ cho phiên `GET /api/teams` (API-TEAM-LIST, làm sớm theo quyết định của anh) nhận cả bearer lẫn cookie. `TestSessionLifetime`: phiên sống 7 ngày, dùng thì gia hạn (tối đa 1 lần/giờ), bỏ không 7 ngày thì hết hạn. Sau khi gọi API-AUTH-SIGNOUT, token nhận 401 `{"error":"sign in first"}` (`TestBearerAndSignOut`, contract `TestAuthBearerSession` trên SQLite và Postgres). `/api/vault/identity` và `/api/vault/rotate` (US-SH1.4.2) sẽ dùng chung `requireSession`. |
| AC7 | `SetLocked` đặt `user.disabled_at` và xoá phiên; `SessionByToken` và `DeviceByToken` từ chối tài khoản bị khoá. `TestLock` (auth): phiên và device token bị từ chối ngay, đăng nhập bị từ chối, mở khoá thì device token chạy lại nhưng phiên cũ thì không; không tự khoá mình được. Ở tầng web, `TestAdminInviteAndLock` và contract `TestAuthInviteLink` (SQLite, Postgres): khoá xong, request kế tiếp nhận 401 `"sign in first"`. `TestLockRefusesDeviceToken`: device token của tài khoản bị khoá bị từ chối. Đường extension dùng `DeviceByToken` từ US-SH1.3.1. |
| AC8 | Mọi đường đặt mật khẩu đều nhận 400 `{"error":"use at least 12 characters"}` khi chỉ có 11 ký tự: `/setup`, link mời, `OPEN_SIGNUP` và đổi mật khẩu (`TestPasswordLengthEverywhere`). Đủ 12 ký tự thì qua; đếm theo ký tự, không theo byte (`TestCheckPassword`). Contract `TestAuthSetup` và `TestAuthInviteLink`. |
| AC9 | Redirect, link mời và cookie `Secure` đều lấy từ `PUBLIC_URL`, không theo `Host` (`TestSessionCookieAndRedirect` gửi `Host: evil.example`; `TestAppSignIn`; `TestAdminInviteAndLock`). Không có `TRUST_PROXY` thì `X-Forwarded-For` giả không thoát được giới hạn đăng nhập. Có `TRUST_PROXY` thì mỗi client sau proxy được đếm riêng, và `session.ip_address` lưu IP của client (`TestClientIPForLimitAndSession`). Log audit (`first admin created`, `invite link created`, `account lock changed`, `password changed`) ghi `ip` theo `ClientIP()`. OIDC callback vẫn là `config.OIDCCallbackURL()` (`TestPublicURL`; US-SH1.2.2 dùng nó). |

## Lệnh test và kết quả (2026-12-09)

Các lệnh chạy trên một bản sao của repo ở `/tmp/vs-check`. Bản sao này có đúng nội dung các edit, cộng thêm `go get golang.org/x/crypto@v0.46.0 && go mod tidy`. Postgres 17 chạy trong Docker tạm (cổng 55432) và đã xoá sau khi chạy xong.

| Lệnh | Kết quả |
|---|---|
| `gofmt -l .`; `go vet ./... && go vet -tags dev ./internal/web` | sạch |
| `TEST_DATABASE_URL=postgres://…:55432/vault go test -race -p 1 -count=1 ./internal/auth ./internal/config ./internal/store ./internal/web ./cmd/... ./test/contract` | 6 package ok: 55 test PASS, 26 subtest PASS, 0 FAIL, 0 SKIP |
| `go test -race -count=1 -tags dev ./internal/web` | ok (có `TestDevBuildShowsScreenID`) |

Required tests: unit test băm mật khẩu và giới hạn số lần sai (`TestHashPassword`, `TestCheckPassword`, `TestLimiter`, `TestSignInLimit`); contract `/setup` (`TestAuthSetup`) và 11 ký tự ở link mời (`TestAuthInviteLink`); contract setup → sign-in → `/app/sign-in` → `GET /api/teams` bằng bearer → sign-out → 401 (`TestAuthBearerSession`). Tất cả PASS trên SQLite và Postgres.

## Outside touches

- `internal/teams` (mới): API-TEAM-LIST (`GET /api/teams`), làm sớm theo quyết định của anh, để AC6 và Required test có route chỉ cho phiên. US-SH1.5.1 dùng lại.
- `internal/store`: migration `0002_local_accounts.sql` (SQLite và Postgres) thêm `user.disabled_at` (AC7) và bảng `signup_invite` (AC4), theo quyết định của anh; `Stamp`, `TimeText` và `TimeLayout` để đọc và ghi thời gian giống nhau trên hai loại DB; `store_test` kiểm bảng và cột mới.
- `internal/config`: đọc `OPEN_SIGNUP` (AC4). README và `.env.example` đã có biến này từ trước.
- `go.mod`, `go.sum`: thêm `golang.org/x/crypto` v0.46.0 (BSD-3-Clause) cho argon2id (AC3); `golang.org/x/sys` lên v0.39.0 theo `go mod tidy`.
- `test/contract`: lấy setup token từ log của server chạy trong tiến trình (hoặc `SETUP_TOKEN` khi dùng `BASE_URL`); thêm `auth_test.go`.
- `docs/api`: 11 tài liệu cho các `API-…` mới, theo AGENTS.md.
- `CHANGELOG.md`: thêm các mục Added.
- `README.md`: thêm một câu ở Quick start, nói setup token nằm ở đâu trong log (AC1).

## Ghi chú cho người duyệt

- **ID mới ngoài story:** SCR-AUTH-SIGNUP, SCR-AUTH-PASSWORD, API-AUTH-SIGNUP, API-AUTH-PASSWORD, API-AUTH-SESSION, API-ADMIN-USER-LOCK, API-ADMIN-USER-UNLOCK. AC4 và AC8 cần đăng ký và đổi mật khẩu, AC7 cần khoá/mở khoá. `/api/auth/get-session` và `/api/auth/sign-out` giữ đúng đường dẫn melaio-one đang gọi.
- **POST nhận hai dạng body:** form thì trả HTML, JSON thì trả `{"error":…}`. Mọi POST làm thay đổi trạng thái đều kiểm `Origin` khớp `PUBLIC_URL` (`TestOtherSiteRefused`).
- **Giới hạn của bằng chứng AC7:** chưa có route nào dùng device token, nên bằng chứng là `auth.DeviceByToken`, với dòng `vault_device` chèn thẳng vào DB. US-SH1.3.1 phải dùng hàm này.
- **Hai chỗ chưa làm:** chưa chạy `doc_lint` cho `docs/api`. Các trang chưa có CSS: CSP không cho inline style, và một route phục vụ file CSS thì không AC nào cần.
