---
id: US-SH3.2.1
title: API quản lý user cho admin
fr: FR-SH3.2
persona: USER
priority: M
status: done
touches: [internal/auth, internal/web, internal/store/migrations, test/contract, docs/api]
---
# US-SH3.2.1 — API quản lý user cho admin

## User story

Là admin server, tôi muốn một API JSON đầy đủ để xem và quản lý user, để console (và script của tôi) làm được mọi việc mà trang HTML cũ làm, và hơn thế.

## Acceptance criteria

- [x] **AC1** `GET /api/admin/users` (API-ADMIN-USERS) trả `users[]` gồm `id`, `email`, `name`, `role`, `status` (`active`, `pending` hoặc `locked`), `createdAt`, `lastSeenAt`, `devices` (số thiết bị) và `teams` (số team); lọc được bằng `status` và `q` (email hoặc tên), phân trang bằng `cursor`, mỗi trang tối đa 50.
- [x] **AC2** `POST /api/admin/invites` (API-ADMIN-INVITE) nhận `email` tuỳ chọn, trả `url` và `expiresAt`; có SMTP và có `email` thì gửi luôn thư mời. `GET /api/admin/invites` liệt kê link còn hạn, `DELETE /api/admin/invites/{id}` thu hồi và trả lại seat ngay.
- [x] **AC3** `POST /api/admin/users/{id}/lock` và `/unlock` giữ đúng luật SH2 (mở khoá khi hết chỗ nhận 402); khoá xong mọi phiên và device token của user đó bị huỷ, request tiếp theo của họ nhận 401.
- [x] **AC4** `PATCH /api/admin/users/{id}` với `role: admin|user` đổi quyền; hạ quyền hay khoá admin cuối cùng nhận 409 `"the server needs at least one admin"`, tự khoá mình nhận 409 như hiện nay.
- [x] **AC5** Mọi route `/api/admin/*` trả 401 khi không có phiên và 403 khi không phải admin; request ghi từ cookie mà khác site nhận 403 như các route form hiện có.
- [x] **AC6** Trang Go SCR-ADMIN-USERS và các route `POST /admin/invites`, `POST /admin/users/{id}/lock|unlock` bị bỏ; `GET /admin/users` trả console (US-SH3.1.1).

## Implementation notes

- `lastSeenAt` cập nhật tối đa mỗi 5 phút một lần mỗi user, để không ghi DB ở mọi request.
- Migration mới cho cả SQLite và Postgres.

## Required tests

- Contract test cho AC1–AC5 trên SQLite và Postgres, kể cả hai admin hạ quyền nhau song song (chỉ một thành công).
