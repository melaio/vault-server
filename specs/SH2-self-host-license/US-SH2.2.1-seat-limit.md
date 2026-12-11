---
id: US-SH2.2.1
title: Đếm user và chặn thêm user khi vượt giới hạn
fr: FR-SH2.2
persona: USER
priority: M
status: done
after: [US-SH2.1.1]
touches: [internal/license, internal/auth, internal/admin, internal/web, test/contract, docs/api]
---
# US-SH2.2.1 — Đếm user và chặn thêm user khi vượt giới hạn

## User story

Là admin, tôi muốn server ngừng nhận user mới khi đã đủ số chỗ, nhưng không bao giờ làm user đang có mất quyền vào vault.

## Acceptance criteria

- [x] **AC1** Số user dùng = số tài khoản chưa bị khoá + số link mời tài khoản (API-ADMIN-INVITE) còn hạn và chưa dùng. Khoá một tài khoản thì trả lại một chỗ ngay.
- [x] **AC2** Khi số user dùng đã bằng giới hạn, tạo link mời tài khoản (API-ADMIN-INVITE), đăng ký khi `OPEN_SIGNUP=true` và tạo tài khoản mới qua OIDC (`OIDC_AUTO_SIGNUP=true`) đều nhận 402 `"this server has reached its user limit: ask your admin to add seats"`. Với OIDC, trang đăng nhập hiện câu đó và không tạo phiên.
- [x] **AC3** Mở khoá lại một tài khoản khi đã đủ chỗ nhận 402 với cùng câu lỗi.
- [x] **AC4** Khi đã vượt giới hạn (ví dụ key giảm số chỗ), mọi user đang có vẫn đăng nhập, mở vault, sync, sửa, xuất, ghép thiết bị và khôi phục được; mời thành viên vào team (API-TEAM-INVITE-CREATE) cho người đã có tài khoản không bị chặn.

## Implementation notes

- Kiểm giới hạn trong cùng transaction với việc tạo tài khoản hoặc link mời, để hai request song song không vượt quá một chỗ.

## Required tests

- Contract test: server không key tạo được 5 user và nhận 402 ở user thứ 6; khoá một user rồi tạo lại được; user cũ vẫn sync khi đã vượt giới hạn.
