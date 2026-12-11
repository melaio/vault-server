# Báo cáo US-SH2.2.1 — Đếm user và chặn thêm user khi vượt giới hạn

Trạng thái: `review`. Đã tick AC1–AC4. Ngày 2026-12-11.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | `internal/auth/seats.go`: `Used` đếm `"user" WHERE disabled_at IS NULL` cộng `signup_invite WHERE used_at IS NULL AND expires_at > now`; tài khoản bị khoá ra khỏi phép đếm nên khoá là trả chỗ ngay. `TestSeatLimit` PASS (khoá member → mời lại được; mở khoá khi đầy → `ErrSeatsFull`); `TestUsedCountsLiveInvitesOnly` PASS (link đã dùng không bị đếm hai lần, link hết hạn không giữ chỗ). |
| AC2 | `CreateInvite` (`internal/auth/auth.go`), nhánh `OPEN_SIGNUP` của `SignUp` và nhánh tạo tài khoản mới của `LinkExternal` (`internal/auth/link.go`) gọi `takeSeat` trong cùng transaction; Postgres lấy `pg_advisory_xact_lock`, SQLite chạy `_txlock=immediate`. `ErrSeatsFull` → 402 ở `errStatus` (`internal/web/auth.go`). `TestSeatLimit` PASS (invite thứ 6 và open sign-up thứ 6 → 402), contract `TestSeatLimit` PASS, `TestOIDCSeatsFull` PASS (callback OIDC → 402, câu lỗi trong `<p id="error">` của SCR-AUTH-SIGNIN, không có cookie phiên, số session không đổi). |
| AC3 | `SetLocked` khi mở khoá gọi `takeSeat` trong transaction (`internal/auth/auth.go`). `TestSeatLimit` PASS (`SetLocked(..., false)` → `ErrSeatsFull`); contract `TestSeatLimit` PASS (unlock khi đầy → 402 đúng câu). |
| AC4 | Không route đọc/ghi/sync/xuất/ghép thiết bị/khôi phục nào kiểm seat; `teams.CreateInvite` không kiểm. Contract `TestSeatLimitOverLimit` PASS: key `TEST.2.30` (2 chỗ) với 4 tài khoản — 3 member đăng nhập lại 200, PUT `entry-0001` 200, GET `/api/vault` 200, ghép browser, PUT recovery, tạo team và mời `m1@example.com` vào team 201; chỉ invite mới 402. `TestOIDCSeatsFull` PASS: OIDC của tài khoản admin có sẵn vẫn 302 kèm session khi đầy. |

## Lệnh test và kết quả (2026-12-11)

| Lệnh | Kết quả |
|---|---|
| `go test ./internal/auth -run 'TestSeatLimit|TestUsedCountsLiveInvitesOnly' -count=1 -v` | 2 PASS, 0 FAIL |
| `go test ./internal/web -run 'TestOIDCSeatsFull' -count=1 -v` | 1 PASS, 0 FAIL |
| `go test ./test/contract -run 'TestSeatLimit$|TestSeatLimitOverLimit$' -count=1 -v` | 2 PASS (2 subtest sqlite), 0 FAIL |
| `go test ./internal/license -count=1` | ok |

Lần chạy đầu, `TestSeatLimitOverLimit` đỏ với `400 {"error":"that entry id isn't valid"}` vì test dùng `e1` (dưới 8 ký tự, `entryIDRE = ^[A-Za-z0-9_-]{8,64}$`); đổi sang `entry-0001` thì PASS.

## Outside touches

- `internal/web`, `internal/web/seats_test.go` — route admin (API-ADMIN-INVITE, API-ADMIN-USER-UNLOCK) và callback OIDC nằm ở package `web`; `internal/admin` trong `touches` không tồn tại. Test 402 của OIDC phải ở đây.
- `test/contract/license_test.go` — contract test theo `## Required tests`.
- `docs/api/API-ADMIN-INVITE.md`, `docs/api/API-AUTH-SIGNUP.md`, `docs/api/API-AUTH-OIDC-CALLBACK.md`, `docs/api/API-ADMIN-USER-UNLOCK.md` — AGENTS.md bắt buộc cập nhật tài liệu endpoint khi hành vi đổi: thêm dòng 402.

## Ghi chú cho người duyệt

- Phần code AC1–AC4 đã có trong repo khi lượt này bắt đầu; lượt này bổ sung bằng chứng còn thiếu (đếm link mời sống/đã dùng/hết hạn, OIDC 402, vượt giới hạn), tài liệu API và chạy test.
- Không đổi schema; public API chỉ thêm 402 ở các route tạo user mới, đúng Decision 2026-12-07 của spec.
