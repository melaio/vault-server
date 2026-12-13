---
id: US-SH3.3.1
title: SIGNUP_MODE và tài khoản chờ duyệt
fr: FR-SH3.3
persona: USER
priority: M
status: done
touches: [internal/config, internal/auth, internal/web, internal/store/migrations, test/contract, docs, README.md, docker-compose.yml]
---
# US-SH3.3.1 — SIGNUP_MODE và tài khoản chờ duyệt

## User story

Là admin server, tôi muốn cho người trong công ty tự đăng ký mà không phải gửi link mời từng người, nhưng vẫn là tôi quyết định ai được vào.

## Acceptance criteria

- [x] **AC1** `SIGNUP_MODE` nhận `invite` (mặc định), `approve` hoặc `open`; giá trị khác làm server dừng lúc khởi động với lỗi nêu tên biến. `OPEN_SIGNUP=true` tương đương `open`; đặt cả hai mà mâu thuẫn thì server dừng.
- [x] **AC2** Ở `approve`, `POST /auth/sign-up` không có link mời tạo tài khoản `status=pending`, không tạo phiên, và trang hiện "Your account is waiting for an admin to approve it"; đăng ký bằng link mời còn hạn vẫn vào thẳng như hiện nay.
- [x] **AC3** Tài khoản `pending` đăng nhập (API-AUTH-SIGNIN, API-EXT-TOKEN, ghép extension) nhận 403 `"your account is waiting for an admin"`, không tạo phiên hay device token.
- [x] **AC4** Tài khoản `pending` không tính seat (US-SH2.2.1 AC1); đăng ký ở `approve` không bị 402 dù server hết chỗ. Số `pending` chưa duyệt tối đa 100; vượt thì đăng ký nhận 429 `"too many sign-ups are waiting: try again later"`.
- [x] **AC5** Ở `invite`, trang sign-up không có link mời hiện "Sign-up needs an invite from your admin"; `GET /auth/sign-up?signup=1` (P116) hiện trang đăng ký ở `approve`, `open`, và trang đăng nhập ở `invite`.
- [x] **AC6** API-SERVER-INFO trả thêm `signupMode`, để client biết có nên hiện nút Tạo tài khoản.

## Implementation notes

- Thêm cột `status` hoặc `approved_at` cho `"user"` qua migration mới ở cả hai dialect; tài khoản đang có là `active`.
- Cập nhật README, `.env.example` và `docker-compose.yml` với `SIGNUP_MODE`.

## Required tests

- Test config cho AC1; contract test AC2–AC6 trên SQLite và Postgres.
