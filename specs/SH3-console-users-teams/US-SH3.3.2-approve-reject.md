---
id: US-SH3.3.2
title: Duyệt hoặc từ chối đăng ký
fr: FR-SH3.3
persona: USER
priority: M
status: done
after: [US-SH3.3.1, US-SH3.2.1, US-SH3.2.2]
touches: [internal/auth, internal/web, internal/mailer, web/src, test/contract, docs/api]
---
# US-SH3.3.2 — Duyệt hoặc từ chối đăng ký

## User story

Là admin server, tôi muốn được báo khi có người đăng ký và duyệt hay từ chối họ chỉ bằng một nút.

## Acceptance criteria

- [x] **AC1** `POST /api/admin/users/{id}/approve` (API-ADMIN-USER-APPROVE) chuyển `pending` thành `active` trong cùng transaction với việc kiểm seat; hết chỗ thì 402 với câu lỗi SH2 và tài khoản vẫn `pending`. Duyệt tài khoản không phải `pending` nhận 409.
- [x] **AC2** `POST /api/admin/users/{id}/reject` (API-ADMIN-USER-REJECT) xoá hẳn tài khoản `pending` (user, account, mọi dữ liệu kèm); áp vào tài khoản đã `active` hay `locked` nhận 409 `"only a pending sign-up can be rejected"`.
- [x] **AC3** Có SMTP thì mỗi đăng ký mới gửi một thư tới mọi admin (gộp tối đa một thư mỗi 10 phút) có link tới Admin › Users tab Pending; Approve gửi thư báo người đăng ký kèm link đăng nhập; Reject không gửi gì.
- [x] **AC4** Tab Pending của SCR-ADMIN-USERS có nút Approve và Reject cho từng hàng (Reject hỏi xác nhận); sidebar hiện chấm đếm số `pending` cho admin.
- [x] **AC5** Sau Approve, người đăng ký đăng nhập, tạo keyring và mở vault được; tài khoản đó tính một seat ngay.

## Required tests

- Contract test AC1, AC2, AC5 kể cả hai Approve song song khi chỉ còn một seat (chỉ một thành công); test mailer bằng `mailertest` cho AC3; test component cho AC4.
