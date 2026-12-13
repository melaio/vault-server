# Báo cáo US-SH3.2.1 — API quản lý user cho admin

Trạng thái: `review`. Đã tick AC1–AC6. Lệch spec cần xem ở AC3 (device token bị từ chối, không bị xoá).

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | API-ADMIN-USERS (`internal/auth/admin.go` `AdminUsers`, trang 50, `cursor` base64url của email cuối, `counts`). `internal/web` `TestAdminUsersAPI` PASS; contract `TestSignupApproval` (lọc `status=pending`, `counts`), `TestAdminRoleRace` (`status=active`) PASS trên SQLite và Postgres. |
| AC2 | API-ADMIN-INVITE (email tuỳ chọn, `url`, `mailed`), API-ADMIN-INVITES, API-ADMIN-INVITE-REVOKE. Contract `TestAdminInviteAPI` (gửi thư qua `mailertest`, link không email cho người tự gõ, thu hồi → 404 lần hai, link đã thu hồi không dùng được) PASS SQLite + Postgres; `TestSeatLimit` (seat của link) PASS. |
| AC3 | Lock/unlock giữ luật SH2: `TestSeatLimit` (mở khoá khi hết chỗ → 402) PASS; khoá xong phiên bị xoá và request kế tiếp 401: `TestAuthInviteLink`, `internal/web` `TestAdminInviteAndLock` PASS; device token bị từ chối khi khoá: `TestLockRefusesDeviceToken` PASS. **Lệch spec:** device token không bị xoá mà chỉ bị từ chối khi tài khoản còn khoá, mở khoá thì dùng lại được (đã báo khi làm). |
| AC4 | API-ADMIN-USER-ROLE; `keepAnAdmin` có advisory lock 7302114402 trên Postgres. Contract `TestAdminRoleRace` (hai admin hạ quyền nhau cùng lúc → đúng một 200, còn một admin; hạ hoặc khoá admin cuối → 409 `the server needs at least one admin`) PASS SQLite + Postgres. |
| AC5 | `adminAPI`: 401 không phiên, 403 không phải admin, 403 ghi từ site khác. `TestAdminInviteAndLock` (401/403), `TestOtherSiteRefused` (`/api/admin/invites`) PASS; contract `TestAdminInviteAPI` (user → 403) PASS. |
| AC6 | Bỏ trang Go SCR-ADMIN-USERS và `POST /admin/invites`, `POST /admin/users/{id}/lock|unlock` (cùng `POST /admin/license`); `GET /admin/users` trả console. `TestGoPathsNeverServeIndex` PASS; contract test đã chuyển sang `/api/admin`. |

## Lệnh test và kết quả (2026-12-12)

| Lệnh | Kết quả |
|---|---|
| `go test ./internal/... -count=1`; `go test -race ./internal/web ./internal/auth` | PASS |
| `go test ./test/contract -count=1` (SQLite) | ok |
| `TEST_DATABASE_URL=postgres://…@127.0.0.1:55432/postgres go test -p 1 -count=1 ./internal/store ./test/contract` (Postgres 17, container tạm) | ok; `TestAdminRoleRace`, `TestAdminInviteAPI`, `TestSignupApproval`, `TestAuthInviteLink`, `TestSeatLimit` PASS cả `sqlite` và `postgres` |

## Outside touches

- `docs/api/`: API-ADMIN-USERS, -USER-ROLE, -INVITES, -INVITE-REVOKE mới; -INVITE, -USER-LOCK, -USER-UNLOCK sang `/api/admin`. Các doc `*-FORM` xoá cùng route.
- `internal/web/serverinfo_test.go`, `test/contract/server_test.go`, `test/contract/license_test.go`: server info có thêm `signupMode` (US-SH3.3.1 AC6).
