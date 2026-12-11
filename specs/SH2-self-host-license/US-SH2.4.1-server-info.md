---
id: US-SH2.4.1
title: Trạng thái server cho client
fr: FR-SH2.4
persona: USER
priority: M
status: done
after: [US-SH2.2.2]
touches: [internal/web, internal/version, docs/api, test/contract, Dockerfile, .github/workflows/release.yml, CHANGELOG.md]
---
# US-SH2.4.1 — Trạng thái server cho client

## User story

Là người dùng extension trên server self-host, tôi muốn client biết server có giới hạn gì mà không phải hỏi melaio.com, để admin được nhắc khi hết chỗ còn member thì không bị làm phiền.

## Acceptance criteria

- [x] **AC1** `GET /api/server/info` (API-SERVER-INFO) không cần đăng nhập, trả `{selfHosted: true, edition, version}`.
- [x] **AC2** Với phiên app hoặc device token (`Authorization: Bearer mld_…`, US-SH1.3.1) của một tài khoản admin, body có thêm `{plan, seats, used, inviteBlocked, grace, expiresAt}`; `inviteBlocked` là `true` khi `used >= seats`.
- [x] **AC3** Với phiên hoặc device token của user không phải admin, hay token sai hoặc hết hạn, body chỉ như AC1: không có `seats`, `used`, `customer` hay `licenseId`, và không trả 401.
- [x] **AC4** Tính năng cá nhân (TOTP, đính kèm, emergency access…) không bị gắn với license: không có trường nào trong body làm client ẩn tính năng cá nhân.
- [x] **AC5** `plan` chỉ là một trong `free`, `team`, `expired`; `expired` là khi đã quá 14 ngày gia hạn (US-SH2.2.2 AC2).

## Implementation notes

- Client đọc endpoint này để hiện nhắc cho admin; phần client là spec riêng ở từng repo.

## Required tests

- Contract test cho các trường hợp: không đăng nhập, token sai, member, admin bằng phiên app, admin bằng device token.

## Decisions

- 2026-12-10 · US-SH2.4.1: AC1 làm trước, không chờ US-SH2.2.2, vì extension (src/lib/api.ts, serverInfo) chỉ nhận server trả `selfHosted: true` nên chưa kết nối được self-host. AC1 không cần license. AC2–AC5 vẫn chờ US-SH2.2.2; story giữ `doing` tới lúc đó. → Decision trong story, không tách story
