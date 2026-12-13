---
id: US-SH3.2.2
title: Màn Admin › Users
fr: FR-SH3.2
persona: USER
priority: M
status: done
after: [US-SH3.1.1, US-SH3.2.1]
touches: [web/src, web/test]
---
# US-SH3.2.2 — Màn Admin › Users

## User story

Là admin server, tôi muốn thấy toàn bộ user, seat còn lại và mời, khoá, đổi quyền ngay trên một màn hình.

## Acceptance criteria

- [x] **AC1** Màn SCR-ADMIN-USERS có tab Pending, Active, Locked kèm số đếm, ô tìm theo email/tên và bảng cột Email, Name, Role, Last seen, Devices, Teams, Actions; cuộn tới cuối thì tải trang tiếp.
- [x] **AC2** Đầu màn hiện thanh seat "N / M seats" từ API-SERVER-INFO; khi hết chỗ, nút Invite và Approve bị tắt và có link tới Admin › License.
- [x] **AC3** Nút Invite mở hộp thoại nhập email (tuỳ chọn); xong thì hiện link có nút Copy và ghi "Email sent" khi server đã gửi thư; danh sách link còn hạn có nút Revoke.
- [x] **AC4** Lock, Unlock, Make admin, Remove admin hỏi xác nhận trước khi gọi API, cập nhật hàng ngay khi thành công và hiện đúng câu lỗi của server (402, 409) khi thất bại; hàng của chính mình không có Lock.

## Required tests

- Test component với API giả cho AC1–AC4; e2e: mời, khoá, mở khoá một user trên server thật.
