---
id: US-SH2.1.1
title: Định dạng license key và kiểm offline
fr: FR-SH2.1
persona: USER
priority: M
status: done
touches: [internal/license]
---
# US-SH2.1.1 — Định dạng license key và kiểm offline

## User story

Là admin một server self-host, tôi muốn server tự kiểm license key mà không cần ra internet, để server chạy được trong mạng kín.

## Acceptance criteria

- AC1, AC2 (định dạng key và kiểm Ed25519) đã chuyển sang [US-SH2.3.1](US-SH2.3.1-ee-module.md) AC5, AC6, làm ở repo EE riêng.
- [x] **AC3** Core định nghĩa interface `license.Checker`. Bản build không có module EE dùng bản mặc định: luôn trả gói `free` với 5 user, và mọi key bị từ chối với câu `"this build can't read license keys: use the official image"`.
- [x] **AC4** Kiểm key không mở kết nối mạng nào: test chạy với mạng bị chặn vẫn qua.

## Implementation notes

- `internal/license`: interface `Checker`, kiểu `Status{plan, seats, licenseId, customer, expiresAt, grace}` và bản `free` mặc định. Module EE đăng ký bản của nó lúc khởi động (build tag hoặc `init`).

## Required tests

- Unit test cho bản `free` mặc định và cho việc từ chối key khi không có module EE.

## Decisions

- 2026-12-09 · US-SH2.1.1: AC3 is proved by the core code and tests (5/5 pass). AC1 (key format) and AC2 (Ed25519 check with the public key embedded in the EE module) can't be proved in this repo, because spec SH2 says the key-checking code and public key live in github.com/melaio/vault-server-ee. That repo doesn't exist yet: US-SH2.3.1 creates it. How should I handle AC1/AC2? → Block on EE repo
- 2026-12-11 · Gỡ block US-SH2.1.1 thế nào mà vẫn tách repo EE? → Chuyển AC1/AC2 sang US-SH2.3.1 (AC5/AC6, làm ở repo `melaio-vault-server-ee`); story này chỉ giữ phần core (AC3, AC4), để US-SH2.1.2 và US-SH2.2.1 không còn chờ repo EE.
