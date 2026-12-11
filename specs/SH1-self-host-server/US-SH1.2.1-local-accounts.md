---
id: US-SH1.2.1
title: Tài khoản local và phiên đăng nhập
fr: FR-SH1.2
persona: USER
priority: M
status: done
after: [US-SH1.1.1]
touches: [internal/auth, internal/web, internal/teams, internal/store, internal/config, go.mod, go.sum, test/contract, docs/api, CHANGELOG.md, README.md]
---
# US-SH1.2.1 — Tài khoản local và phiên đăng nhập

## User story

Là admin hoặc thành viên, tôi muốn đăng nhập bằng email và mật khẩu trên server của mình, để ghép thiết bị và để melaio-one lấy được bearer token như trên melaio.com.

## Acceptance criteria

- [x] **AC1** Server mới chưa có tài khoản nào: lúc khởi động, server in ra log một setup token ngẫu nhiên (≥ 128 bit), mỗi lần khởi động một token. `/setup` (SCR-AUTH-SETUP, API-AUTH-SETUP) đòi token đó rồi mới tạo admin đầu tiên (email, mật khẩu ≥ 12 ký tự); thiếu hoặc sai token thì nhận 403 `"that setup token isn't valid"` và không tạo gì. Token hết hiệu lực khi admin đầu tiên được tạo. Đã có tài khoản thì `/setup` trả 404.
- [x] **AC2** Đăng nhập (SCR-AUTH-SIGNIN, API-AUTH-SIGNIN) đúng thì đặt cookie phiên `HttpOnly`, `SameSite=Lax` (thêm `Secure` khi `PUBLIC_URL` là https). Sai thì nhận một câu lỗi chung. Sai 5 lần trong 15 phút cho cùng email + IP thì nhận 429.
- [x] **AC3** Mật khẩu lưu bằng argon2id; không có mật khẩu dạng rõ trong DB hay trong log.
- [x] **AC4** Admin tạo link mời tài khoản (SCR-ADMIN-USERS, API-ADMIN-INVITE), dùng một lần, hết hạn sau 7 ngày. Không có link thì không đăng ký được, trừ khi đặt `OPEN_SIGNUP=true`.
- [x] **AC5** `GET /app/sign-in?port=&state=` (API-AUTH-APP-SIGNIN) khi có phiên thì trả 302 tới `http://127.0.0.1:<port>/callback?token=<session token>&state=`. Port không phải số trong 1024–65535 thì trả 400. Chưa có phiên thì chuyển sang trang đăng nhập rồi quay lại.
- [x] **AC6** `Authorization: Bearer <session token>` được chấp nhận trên các route chỉ cho phiên (`/api/vault/identity`, `/api/vault/rotate`, `/api/teams/*`). Phiên sống 7 ngày, tự gia hạn khi được dùng. Sau khi đăng xuất (API-AUTH-SIGNOUT), token cũ nhận 401 `{"error":"sign in first"}`.
- [x] **AC7** Admin khoá một tài khoản thì mọi phiên và mọi device token của tài khoản đó nhận 401 ngay ở request kế tiếp.
- [x] **AC8** Mọi tài khoản local (tạo qua `/setup`, link mời hay `OPEN_SIGNUP`) và mọi lần đổi mật khẩu đều cần mật khẩu ≥ 12 ký tự; ngắn hơn thì nhận 400 `"use at least 12 characters"`.
- [x] **AC9** (từ US-SH1.1.1 AC5) `PUBLIC_URL` được dùng cho redirect và cookie `Secure`. `X-Forwarded-For/Proto` chỉ được tin khi `TRUST_PROXY` khớp IP của proxy; IP ghi vào audit lấy theo quy tắc đó. Phần nền có sẵn: `config.URL()`, `SecureCookies()`, `ClientIP()`, `Scheme()`. (OIDC callback đã bỏ 2026-12-11 cùng US-SH1.2.2.)

## Implementation notes

- Bảng `session(token, user_id, expires_at)` giống better-auth, để giữ cách melaio-one dùng session token làm bearer (`cloud.go` gửi `Authorization: Bearer`).
- Trang render phía server (html/template), không dùng chung bundle với web vault.

## Required tests

- Unit test băm mật khẩu và giới hạn số lần sai.
- Contract test `/setup`: không token, sai token (403), đúng token (tạo admin), gọi lại sau đó (404); mật khẩu 11 ký tự bị từ chối ở `/setup` và ở link mời.
- Contract test: setup → đăng nhập → `/app/sign-in` → gọi `GET /api/teams` bằng bearer → đăng xuất → 401.

## Decisions

- 2026-12-09 · US-SH1.2.1 cần lưu 2 thứ mà schema 0001 chưa có: (a) khoá tài khoản (AC7) và (b) link mời tạo tài khoản dùng một lần, 7 ngày (AC4; team_invite gắn với team nên không dùng được). Làm sao? → Thêm migration 0002
- 2026-12-09 · Required test gọi `GET /api/teams` bằng bearer, nhưng route này là API-TEAM-LIST của US-SH1.5.1 (chưa làm; AC6 cũng nhắc `/api/vault/identity`, `/api/vault/rotate` của US-SH1.4.2). Làm sao? → Làm API-TEAM-LIST ngay
