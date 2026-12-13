# Báo cáo US-SH3.2.2 — Màn Admin › Users

Trạng thái: `review`. Đã tick AC1–AC4; e2e trên server thật (mời, khoá, mở khoá) PASS ngày 2026-12-13.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | `web/src/adminusers.tsx` `UsersScreen` (SCR-ADMIN-USERS): tab Pending/Active/Locked có số đếm, ô tìm (debounce 250 ms), bảng Email, Name, Role, Last seen, Devices, Teams, Actions; cuộn tới cuối tải trang tiếp (`IntersectionObserver`, nút Load more dự phòng). `web/test/adminusers.test.tsx` › *Pending, Active, Locked with counts, the search, the columns…* PASS. |
| AC2 | `SeatBar` "N / M seats" từ API-SERVER-INFO; hết chỗ thì Invite, Approve, Unlock tắt và có link sang License. `adminusers.test.tsx` › *every seat taken: Invite is off…*, *AC2: with every seat taken, Approve and Unlock are off* PASS. |
| AC3 | `InviteBox` (email tuỳ chọn, link + Copy, "Email sent" khi `mailed`), `InviteList` có Revoke (hỏi xác nhận). `adminusers.test.tsx` › 2 test AC3 PASS. |
| AC4 | `runAction`: Lock, Unlock, Make admin, Remove admin, Reject hỏi xác nhận; thành công cập nhật hàng và số đếm (`moveCount`); lỗi hiện đúng câu server (402, 409); hàng của mình không có Lock. `adminusers.test.tsx` › 6 test AC4 PASS. |

## Lệnh test và kết quả (2026-12-12)

| Lệnh | Kết quả |
|---|---|
| `cd web && pnpm typecheck && pnpm test && pnpm build` | sạch; 9 file, 69 test PASS; build OK |

| `cd web && pnpm e2e` (2026-12-13) | `web/e2e/users.spec.ts` › *invite through the dialog, then lock and unlock the new account* PASS: thanh seat `/ 5 seats`; hộp mời trả link, người đó đăng ký bằng link (201); Lock hỏi xác nhận, hàng rời tab Active, token của họ nhận 401; tab Locked › Unlock, tài khoản trở lại `active`. |

## Outside touches

- `web/src/lib/admin.ts`: `UsersApi` và các lệnh gọi `/api/admin/users*`, `/api/admin/invites*` (qua `ConsoleHttp`).
- `web/src/console.tsx`: `Panel` có `wide`, `ConsoleShell` có `badges` (dùng cho US-SH3.3.2 AC4).
