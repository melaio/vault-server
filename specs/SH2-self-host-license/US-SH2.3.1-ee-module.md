---
id: US-SH2.3.1
title: Module EE và image chính thức
fr: FR-SH2.3
persona: DEV
priority: M
status: done
after: []
touches: [Dockerfile, internal/license, go.ee.mod, go.ee.overlay.json, test/contract, .github/workflows, README.md, .gitignore, .dockerignore, scripts/image-test.sh]
---
# US-SH2.3.1 — Module EE và image chính thức

## User story

Là developer của Melaio, tôi muốn phần kiểm key nằm ở một module riêng có license riêng, để core giữ AGPL còn image chính thức đọc được key.

## Acceptance criteria

- [x] **AC1** Repo `github.com/melaio/vault-server-ee` chứa bản `license.Checker` kiểm Ed25519 cùng public key, có file LICENSE thương mại riêng, và không chứa private key.
- [x] **AC2** `go build ./...` ở repo core không cần module EE và cho ra một server chạy được ở gói `free`.
- [x] **AC3** Dockerfile có build arg `EDITION` (`ee` mặc định, hoặc `core`). Với `ee`, image `ghcr.io/melaio/vault-server` có module EE theo một tag cố định; với `core`, image không có module.
- [x] **AC4** `GET /api/server/info` của image `ee` trả `edition: "ee"`, còn của bản `core` trả `edition: "core"`.
- [x] **AC5** (chuyển từ US-SH2.1.1 AC1) Key có dạng `MLV1.<payload base64url>.<chữ ký base64url>`. Payload là JSON `{licenseId, customer, seats, issuedAt, expiresAt}`, với `seats` là số nguyên ≥ 6 và thời gian theo ISO 8601 UTC.
- [x] **AC6** (chuyển từ US-SH2.1.1 AC2) Key đúng chữ ký (Ed25519, public key nhúng trong module EE) thì được nhận. Sai chữ ký, sai tiền tố, JSON hỏng hoặc thiếu trường thì bị từ chối với một câu lỗi, và server dùng giới hạn miễn phí.

## Implementation notes

- README ghi rõ image chính thức gồm code dưới hai license, và cách build bản `core` thuần AGPL.
- Go không cho module khác import `internal/license` của core. Module EE vì vậy không import core: nó có package public riêng (kiểu `Status` riêng, `Check(key, now)`, `Edition() == "ee"`). Core có một adapter nhỏ gọi `license.Register(...)`, chỉ được build khi `EDITION=ee`, để `go build ./...` và `go mod tidy` ở core không cần module EE.

## Required tests

- CI build cả hai edition và chạy bộ contract test trên cả hai.
- Ở repo EE: test key ký đúng (nhận); sai chữ ký, sai tiền tố, JSON hỏng, thiếu trường, `seats` < 6, thời gian không phải UTC (từ chối, status free); test chạy khi mạng bị chặn.
