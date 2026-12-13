# Báo cáo US-SH3.3.1 — Chế độ đăng ký

Trạng thái: `review`. Đã tick AC1–AC6.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | `internal/config` `parseSignupMode`: `invite` mặc định, `approve`, `open`; giá trị khác hoặc mâu thuẫn với `OPEN_SIGNUP` thì `config.Load` lỗi nêu tên biến. `TestSignupMode` PASS. |
| AC2 | `SignUpMode` ở `approve` tạo tài khoản `pending_at` đặt, không phiên; JSON 202 `{"pending":true}`, trang hiện "Your account is waiting for an admin to approve it." `internal/web` `TestSignUpApproveMode`, `internal/auth` `TestApproveModeSignUp` PASS; contract `TestSignupApproval` (202, không token) PASS SQLite + Postgres. Đăng ký bằng link mời vẫn vào thẳng: `TestAdminInviteAPI` PASS. |
| AC3 | Đăng nhập đúng mật khẩu → 403 `your account is waiting for an admin`, sai mật khẩu vẫn 401; `SessionByToken`/`DeviceByToken` lọc `pending_at IS NULL`, nên không có phiên để ghép extension hay lấy device token. `TestSignUpApproveMode`, contract `TestSignupApproval` PASS. |
| AC4 | `used()` không tính `pending`; tối đa 100 đăng ký chờ, quá thì 429. `internal/auth` `TestTooManyPending`, `TestApproveModeSignUp` PASS; contract `TestSignupApproval` (3 đăng ký chờ với license 3 seat đã dùng 1) PASS. |
| AC5 | `invite`: trang sign-up không link hiện "Sign-up needs an invite from your admin."; `?signup=1` hiện trang đăng nhập ở `invite`, trang đăng ký ở `approve`/`open`. `TestSignUpParamInviteMode`, `TestSignUpApproveMode`, `TestPagesShareTheStylesheet` PASS. |
| AC6 | API-SERVER-INFO có `signupMode`. `internal/web` `TestServerInfo`, contract `TestServerInfo`, `TestServerInfoLicense` PASS SQLite + Postgres. |

## Lệnh test và kết quả (2026-12-12)

| Lệnh | Kết quả |
|---|---|
| `go test ./internal/... -count=1`; `go test -race ./internal/web ./internal/auth` | PASS |
| `go test ./test/contract` (SQLite) và trên Postgres 17 (container tạm) | ok |

## Outside touches

- `internal/store/migrations/{sqlite,postgres}/0005_signup_approval.sql`: `pending_at`, `last_seen_at`.
- `.env.example`, `README.md`, `docker-compose.yml`, `docs/api/API-AUTH-SIGNUP.md`, `docs/api/API-SERVER-INFO.md`.
