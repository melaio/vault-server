# Báo cáo US-SH3.3.2 — Duyệt hoặc từ chối đăng ký

Trạng thái: `review`. Đã tick AC1–AC5 (AC5 sau e2e ngày 2026-12-13; phần tạo keyring là của extension, xem AC5).

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | `Approve` giữ seat trong cùng transaction (`takeSeat`, advisory lock 7302114401 trên Postgres). Contract `TestSignupApproval`: hai Approve cùng lúc cho seat cuối → đúng một 200, một 402 với câu SH2 và tài khoản vẫn `pending`; duyệt lại tài khoản đã `active` → 409 `this account isn't waiting for approval`. PASS SQLite + Postgres. |
| AC2 | `Reject` xoá tài khoản `pending` (cascade). `TestSignupApproval`: reject → 200, đăng nhập sau đó 401, reject lại → 404; reject tài khoản `active` → 409 `only a pending sign-up can be rejected`. PASS. |
| AC3 | `notifySignup` gửi mỗi admin tối đa một thư mỗi 10 phút, link `/admin/users?status=pending`; Approve gửi thư kèm link đăng nhập; Reject không gửi. `TestSignupApproval` với `mailertest`: 3 đăng ký → đúng 1 thư báo; thư "Your Melaio Vault account is ready…" có `/auth/sign-in`; người bị reject không nhận thư. PASS. |
| AC4 | Tab Pending của SCR-ADMIN-USERS có Approve và Reject (Reject hỏi xác nhận); sidebar hiện số `pending` (`badges`). `web/test/adminusers.test.tsx` › *pending: Approve and Reject…*, *Lock, Unlock, Make admin, Remove admin and Reject ask first…*, *the sidebar shows the badge* PASS. |
| AC5 | **Tick (2026-12-13).** Sau Approve người đó đăng nhập được và tính seat ngay (seat cuối hết sau 1 Approve trong `TestSignupApproval`). `web/e2e/users.spec.ts` › *US-SH3.3.2 AC5: approved from the Pending tab, the person signs in and opens their vault* PASS: server `SIGNUP_MODE=approve`, đăng ký → 202, sidebar admin hiện `1` cạnh Users, Approve ở tab Pending, người đó đăng nhập (200), ghép browser và mở vault (màn Vault). Keyring tài khoản do extension tạo, e2e này không kiểm phần đó. |

## Lệnh test và kết quả (2026-12-12)

| Lệnh | Kết quả |
|---|---|
| `go test ./test/contract -count=1` (SQLite) | ok |
| `TEST_DATABASE_URL=… go test -p 1 -count=1 ./test/contract` (Postgres 17, container tạm) | ok; `TestSignupApproval/sqlite`, `TestSignupApproval/postgres` PASS |
| `cd web && pnpm test` | 9 file, 69 test PASS |
| `cd web && pnpm e2e` (2026-12-13) | 8 passed, gồm AC5 ở trên |

## Outside touches

- `docs/api/API-ADMIN-USER-APPROVE.md`, `API-ADMIN-USER-REJECT.md`.
