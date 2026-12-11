---
id: US-SH2.3.2
title: Công cụ ký license key
fr: FR-SH2.3
persona: DEV
priority: S
status: done
after: [US-SH2.3.1]
touches: [cmd/licensegen]
---
# US-SH2.3.2 — Công cụ ký license key

## User story

Là developer của Melaio, tôi muốn một công cụ dòng lệnh ký license key, để melaio.com (hoặc người vận hành) cấp key cho khách.

## Acceptance criteria

- [x] **AC1** `licensegen --customer <tên> --seats <n> --months <m>` nằm trong repo EE, đọc private key từ biến `LICENSE_SIGNING_KEY` và in ra một key đúng định dạng của US-SH2.1.1. Thiếu biến hoặc `seats` < 6 thì thoát với mã khác 0 và một câu lỗi.
- [x] **AC2** Key do công cụ ký được server image `ee` nhận, và có `licenseId` mới (ngẫu nhiên) mỗi lần chạy.
- [x] **AC3** Có lệnh `licensegen keypair` tạo cặp khoá mới, in private key ra stdout và không ghi file nào.

## Required tests

- Test vòng tròn: ký bằng `licensegen` rồi kiểm bằng `license.Checker` của EE.
