---
id: US-SH3.4.2
title: Admin server xem team, gỡ thành viên, thu hồi lời mời
fr: FR-SH3.4
persona: USER
priority: S
status: done
after: [US-SH3.1.1, US-SH3.2.1]
touches: [internal/teams, internal/web, web/src, test/contract, docs/api]
---
# US-SH3.4.2 — Admin server xem team, gỡ thành viên, thu hồi lời mời

## User story

Là admin server, tôi muốn thấy mọi team trên server và gỡ người đã nghỉ việc khỏi team, kể cả khi owner team vắng mặt.

## Acceptance criteria

- [x] **AC1** `GET /api/admin/teams` (API-ADMIN-TEAMS) trả mọi team với `id`, `name`, `owner` (email), `members`, `pending`, `invites`, `createdAt`, lọc bằng `q`; không trả mục, khoá hay wrap nào.
- [x] **AC2** `GET /api/admin/teams/{id}` trả thành viên (email, vai trò, trạng thái) và lời mời còn hạn; `DELETE /api/admin/teams/{id}/members/{userId}` gỡ thành viên, `DELETE /api/admin/teams/{id}/invites/{inviteId}` thu hồi lời mời; gỡ owner nhận 409 `"transfer ownership before removing the owner"`.
- [x] **AC3** Gỡ thành viên xoá wrap khoá team của người đó, ghi `team_audit` với actor là admin server, và đánh dấu team cần xoay khoá như khi team admin gỡ.
- [x] **AC4** Màn SCR-ADMIN-TEAMS liệt kê team, mở chi tiết, có nút Remove và Revoke kèm hộp xác nhận nói rõ "the team's admins will be asked to rotate the key".
- [x] **AC5** User không phải admin gọi các route trên nhận 403; admin server không có route nào thêm thành viên hay Confirm.

## Required tests

- Contract test AC1–AC3, AC5 trên SQLite và Postgres; test component cho AC4.
