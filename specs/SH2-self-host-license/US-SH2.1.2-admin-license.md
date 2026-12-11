---
id: US-SH2.1.2
title: Admin dán và xem license
fr: FR-SH2.1
persona: USER
priority: M
status: done
after: [US-SH2.1.1]
touches: [internal/license, internal/web, test/contract, docs/api, README.md, .env.example]
---
# US-SH2.1.2 — Admin dán và xem license

## User story

Là admin, tôi muốn dán license key trong trang admin và thấy server đang ở gói nào, còn bao nhiêu chỗ, hết hạn khi nào, để biết lúc nào cần mua thêm.

## Acceptance criteria

- [x] **AC1** Trang `SCR-ADMIN-LICENSE` ở `/admin/license` hiện gói, số user đang dùng / giới hạn, `customer`, `licenseId`, ngày hết hạn và cảnh báo khi còn ≤ 30 ngày hoặc đang trong thời gian gia hạn.
- [x] **AC2** `GET /api/admin/license` (API-ADMIN-LICENSE-GET) trả `{plan, seats, used, licenseId, customer, expiresAt, grace, source}`, với `source` là `env`, `admin` hoặc `none`. Không phải admin thì nhận 403.
- [x] **AC3** `PUT /api/admin/license` (API-ADMIN-LICENSE-PUT) nhận `{key}`. Key hợp lệ thì lưu vào DB và trả trạng thái mới; key sai thì nhận 400 kèm câu lỗi của US-SH2.1.1, và key cũ vẫn giữ nguyên.
- [x] **AC4** `DELETE /api/admin/license` (API-ADMIN-LICENSE-DELETE) xoá key đã lưu và trả trạng thái gói `free`. Khi đặt `LICENSE_KEY` thì biến này được ưu tiên, và `PUT`/`DELETE` nhận 409 `"the license is set by LICENSE_KEY"`.

## Implementation notes

- Thêm `LICENSE_KEY` vào README và `.env.example`. Mỗi endpoint mới có tài liệu trong `docs/api/`.

## Required tests

- Contract test cho GET/PUT/DELETE với key hợp lệ, key sai, người không phải admin và khi có `LICENSE_KEY`.
