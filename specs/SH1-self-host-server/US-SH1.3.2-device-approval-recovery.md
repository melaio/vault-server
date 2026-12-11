---
id: US-SH1.3.2
title: Duyệt, thu hồi và khôi phục thiết bị
fr: FR-SH1.3
persona: USER
priority: M
status: done
after: [US-SH1.3.1]
touches: [internal/pair, internal/vault, internal/web, test/contract, docs/api, CHANGELOG.md, specs/SH1-self-host-server/US-SH1.4.1-entries-sync.md, specs/SH1-self-host-server/US-SH1.4.2-keys-identity-rotate.md]
---
# US-SH1.3.2 — Duyệt, thu hồi và khôi phục thiết bị

## User story

Là người dùng chưa có keyring tài khoản, tôi muốn duyệt một trình duyệt mới từ melaio-one hoặc từ một extension đã duyệt, hoặc tự khôi phục bằng recovery key, để mở được vault trên thiết bị mới. Khi đã có keyring, tôi vẫn muốn dùng recovery key để lấy lại khoá personal trên một trình duyệt đã ghép.

## Acceptance criteria

- [x] **AC1** `GET /api/vault/devices` (API-VAULT-DEVICES) dùng phiên app, trả mảng trần `[{id, name, publicKey, fingerprint, createdAt, approvedAt}]`; device token gọi vào thì nhận 403 `"a browser can't list devices"`. `DELETE /api/vault/devices/{id}` (API-VAULT-DEVICE-REVOKE) thu hồi: xoá token, code và device key; thiết bị người khác thì nhận 403; device token gọi vào nhận 403 `"use /api/extension/devices from a browser"`.
- [x] **AC2** `GET /api/extension/devices` (API-EXT-PENDING) chỉ dành cho extension đã duyệt và không phải web, trả `{devices:[{id, name, publicKey, fingerprint, createdAt}]}` gồm các thiết bị đang chờ; tài khoản đã có keyring thì luôn là `{devices:[]}`. Bị chặn thì nhận 403: `"only a paired browser approves browsers here"`, `"the web vault can't approve or deny browsers"`, `"a browser waiting for approval can't approve or deny others"`.
- [x] **AC3** `POST /api/extension/devices/{id}` (API-EXT-DEVICE-APPROVE) nhận `{keys:[{ownerKind, ownerId, keyVersion, wrappedKey}]}` với 1–64 key; `wrappedKey` là base64 dài tối đa 8192 ký tự, giải ra ít nhất 61 byte, nếu không thì nhận 400; key team cần người gọi là thành viên. Mọi key được kiểm trước khi ghi; sau đó trong một transaction, ghi device key, đặt `approved_at` và ghi audit, rồi trả `{ok:true, deviceId}`. Tự duyệt mình nhận 403 `"a browser can't approve or deny itself"`; thiết bị người khác nhận 403 `"that browser isn't yours"`; không có thì 404 `"that browser isn't there"`; đã duyệt nhận 409 `"that browser is approved already"`.
- [x] **AC4** `DELETE /api/extension/devices/{id}` (API-EXT-DEVICE-DENY) từ chối một thiết bị đang chờ, có audit `device.deny`. Gọi cho chính mình là thu hồi chính mình.
- [x] **AC5** `GET/PUT /api/vault/recovery` (API-VAULT-RECOVERY-GET, API-VAULT-RECOVERY-PUT): PUT kiểm verifier là 32 byte, blob là 61 byte với byte đầu `0x01`; sai thì nhận 400 `"that recovery key isn't valid"`; đúng thì trả `{ok:true, createdAt}` và ghi audit `recovery.set`. GET trả `{recovery: null | {createdAt, keyVersion}}`. Thiết bị web hoặc thiết bị đang chờ gọi PUT thì nhận 403. Server chỉ lưu `sha256` của verifier.
- [x] **AC6** `POST /api/extension/recovery` (API-EXT-RECOVER), cho thiết bị đang chờ, hoặc thiết bị đã duyệt của tài khoản có keyring (ví dụ sau khi gõ sai master password quá nhiều lần): blob chỉ chứa khoá personal. Không phải device token thì 403 `"only a browser waiting for approval uses a recovery key"`; thiết bị đã duyệt của tài khoản chưa có keyring thì 409 `"this browser is approved already"`:
  - Verifier sai thì nhận 403 `"that recovery key doesn't open this vault"` và ghi audit `recovery.fail`.
  - Sai từ 5 lần trong một giờ (đếm theo audit) thì nhận 429 `"too many wrong recovery keys: try again in an hour"`, kể cả sau khi khởi động lại.
  - Không gửi `wrappedKey` thì trả `{blob, keyVersion}`. Có `wrappedKey` (sai định dạng thì 400 `"that wrapped key isn't valid"`) thì trong một transaction: ghi device key personal ở `keyVersion` của blob (đã có thì ghi đè), đặt `approved_at` nếu còn trống, ghi audit `key.wrap` và `device.recover`; rồi trả `{ok:true, deviceId}`. Recovery key đổi giữa hai lần gọi thì nhận 409 `"the recovery key changed meanwhile: type it again"`.
- AC7 (thiết bị đang chờ gọi route mục vault nhận 403) đã chuyển sang US-SH1.4.1 AC9 (xem Decisions bên dưới). Guard đã viết ở story này: `pair.ErrNotPaired`, `(*pair.Caller).RequirePaired`.

## Implementation notes

- Tài khoản đã có keyring thì không thiết bị nào chờ duyệt, nên AC2 và AC3 chỉ còn có tác dụng với tài khoản chưa có keyring. Vẫn phải làm, vì extension và melaio-one vẫn gọi các route này. AC6 thì dùng cho cả hai loại tài khoản.
- Giao thức gốc: `../melaio-web/src/lib/extension.ts` (`pendingDevicesFor`, `approveDevice`, `denyDevice`, `revokeDevice`) và `src/lib/recovery.ts`.
- So sánh verifier theo thời gian hằng (`subtle.ConstantTimeCompare`).
- Có SMTP thì gửi email báo chủ tài khoản sau khi khôi phục; không có thì chỉ ghi audit.

## Required tests

- Contract test cho cả ba đường duyệt (app wrap, extension duyệt chéo, recovery) và cho giới hạn số lần sai.
- Contract test recovery trên thiết bị đã duyệt: tài khoản có keyring nhận blob và ghi đè được device key; tài khoản chưa có keyring nhận 409.

## Decisions

- 2026-12-09 · AC7 cần các route mục vault của US-SH1.4.1 (còn `todo`). Làm sao? → Chuyển AC7 sang US-SH1.4.1 (thành AC9). Guard và unit test viết ở story này.
- 2026-12-09 · Đường duyệt "app wrap" cần API-VAULT-KEYS-WRAP của US-SH1.4.2 (chưa làm). Làm sao với required test? → Ở story này, test tạo trạng thái "app đã wrap" bằng DB. Contract test qua API thật nằm trong Required tests của US-SH1.4.2.
- 2026-12-09 · AC7 của US-SH1.3.2 (thiết bị đang chờ gọi route mục vault thì nhận 403 "this browser isn't paired yet…") chưa chứng minh được: các route mục vault (/api/vault, /api/vault/entries/{id}, trash, events…) thuộc US-SH1.4.1, còn todo. Xử lý AC7 thế nào? → Chuyển AC7 sang 4.1
- 2026-12-09 · Required test của US-SH1.3.2 đòi contract test cho đường duyệt "app wrap", nhưng app duyệt thiết bị bằng PUT /api/vault/keys có deviceId (API-VAULT-KEYS-WRAP), thuộc US-SH1.4.2 AC2, chưa làm. Làm sao với phần test này? → Giả lập DB, test thật ở 4.2
