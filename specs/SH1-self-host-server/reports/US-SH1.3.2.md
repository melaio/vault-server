# Báo cáo US-SH1.3.2 — Duyệt, thu hồi và khôi phục thiết bị

Trạng thái: `review`. Đã tick AC1–AC6. AC7 đã chuyển sang US-SH1.4.1 AC9 (xem Decisions của story).

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | Contract `TestVaultDevices` (SQLite, Postgres). Phiên app nhận mảng trần `[{id, name, publicKey, fingerprint, createdAt, approvedAt}]`, cũ nhất trước, thiết bị chờ có `approvedAt: null`. Device token: 403 `a browser can't list devices` (GET) và 403 `use /api/extension/devices from a browser` (DELETE). Thiết bị tài khoản khác: 403 `that browser isn't yours`. Id lạ hoặc không phải UUID: 404 `that browser isn't there`. Thu hồi trả `{ok:true}`, token sau đó nhận 401. Sau khi thu hồi, DB còn 0 device key và 0 code, `token_hash` NULL, `revoked_at` có giá trị và có 1 dòng audit `device.revoke`. |
| AC2 | `TestExtDevicesApprove`. Phiên app: 403 `only a paired browser approves browsers here`. Web vault: 403 `the web vault can't approve or deny browsers`. Thiết bị đang chờ: 403 `a browser waiting for approval can't approve or deny others`. Extension đã duyệt nhận `{devices:[{id, name, publicKey, fingerprint, createdAt}]}` (không có `approvedAt`), gồm đúng các thiết bị đang chờ. Có keyring thì body là `{"devices":[]}`. |
| AC3 | `TestExtDevicesApprove`. Các body sau nhận 400 `that request isn't valid`: 0 hoặc 65 key, `keyVersion` 0 hoặc 1.5, `ownerKind` org, `wrappedKey` 8193 ký tự, không phải JSON. `wrappedKey` 60 byte, không phải base64 hoặc thiếu padding nhận 400 `that wrapped key isn't valid`. Key team của team mình không thuộc nhận 403 `you don't have access to that team`, và không có key nào được ghi. Tự duyệt mình: 403. Thiết bị người khác: 403. Thiết bị không có: 404. Duyệt hợp lệ trả `{ok:true, deviceId}`. Sau đó DB có 2 device key (personal ghi theo id tài khoản), 2 dòng `key.wrap` và 1 dòng `device.approve` (đều có actor/target device), và API-EXT-ME trả `pending` false. Duyệt lần hai: 409 `that browser is approved already`. Phần ghi nằm trong một transaction (`pair.Approve`). Unit `TestWrappedKeyOK`, `TestValidWraps`. |
| AC4 | `TestExtDeviceDeny`. Thiết bị đang chờ từ chối thiết bị khác: 403. Extension đã duyệt từ chối: `{ok:true}`, token bị từ chối nhận 401, có 1 dòng `device.deny` (actor a, target b). Từ chối lại: 404. Thiết bị gọi DELETE cho chính mình là tự thu hồi: token nhận 401, có 1 dòng `device.revoke`. |
| AC5 | `TestVaultRecovery`. Các body sau nhận 400 `that recovery key isn't valid`: verifier 31 byte, blob 60 hoặc 62 byte, blob có byte đầu 0x02, `keyVersion` 0 hoặc thiếu, thiếu verifier. Web vault: 403 `the web vault can't make a recovery key`. Thiết bị chờ: 403 `a browser waiting for approval can't make a recovery key`. PUT đúng trả `{ok:true, createdAt}`. GET trả `{"recovery":null}` khi chưa có, rồi `{createdAt, keyVersion}`; PUT lần hai thay `keyVersion` thành 2. DB chỉ có `verifier_hash = sha256(verifier)`, không có verifier gốc, và có 1 dòng `recovery.set`. Unit `TestValidRecovery`. |
| AC6 | `TestExtRecover`: phiên app nhận 403 `only a browser waiting for approval uses a recovery key`. Gửi verifier đúng trả `{blob, keyVersion}`. `keyVersion` khác: 409 `the recovery key changed meanwhile: type it again`. `wrappedKey` 60 byte: 400 `that wrapped key isn't valid`. Hợp lệ: `{ok:true, deviceId}`, có device key personal, `pending` false, mỗi dòng `key.wrap` và `device.recover` có 1 lần. Gọi lại khi chưa có keyring: 409 `this browser is approved already`. `TestExtRecoverLimit`: 5 lần sai đều 403 `that recovery key doesn't open this vault` (5 dòng `recovery.fail`). Lần 6, dù verifier đúng, nhận 429 `too many wrong recovery keys: try again in an hour`. Một server thứ hai mở trên cùng DB (như sau khi khởi động lại) vẫn trả 429. Lùi các dòng audit về 61 phút trước thì nhận 200. `TestExtRecoverApproved`: thiết bị đã duyệt, chưa có keyring nhận 409. Có keyring thì nhận blob và ghi đè device key personal (vẫn chỉ 1 key). Verifier so bằng `subtle.ConstantTimeCompare`. |

## Lệnh test và kết quả (2026-12-09)

Mình chạy trên một bản sao của repo ở `/tmp/vs-dev`, có đúng nội dung các edit. Postgres 17 chạy trong Docker tạm (cổng 55434) và đã dừng sau khi chạy.

| Lệnh | Kết quả |
|---|---|
| `gofmt -l .`; `go vet ./...`; `go vet -tags dev ./internal/web` | sạch |
| `TEST_DATABASE_URL=postgres://…:55434/vault go test -race -p 1 -count=1 -v ./internal/pair ./internal/web ./test/contract` | 3 package ok; 103 test và subtest PASS, 0 FAIL, 0 SKIP |
| `go test -count=1 -tags dev ./internal/web` | ok |
| AC1, chạy lại trên repo sau khi edit đã ghi: `TEST_DATABASE_URL=postgres://…:55435/vault go test -race -count=1 -v ./test/contract -run 'TestVaultDevices$'` | `TestVaultDevices/sqlite` PASS, `TestVaultDevices/postgres` PASS; `go vet` và `gofmt` sạch |

Required tests đều PASS trên SQLite và Postgres:
- Ba đường duyệt: app wrap (`TestVaultDevices`, `TestExtDevicesApprove`, trạng thái tạo bằng DB, xem Decisions), extension duyệt chéo (`TestExtDevicesApprove`), recovery (`TestExtRecover`).
- Giới hạn số lần sai: `TestExtRecoverLimit`.
- Recovery trên thiết bị đã duyệt: `TestExtRecoverApproved`.

## Outside touches

- `internal/web`:
  - `devices.go` (handler) và 8 route trong `server.go`. Lý do: mọi AC đều là endpoint HTTP.
  - `auth.go`: `fail` giữ `Retry-After` mà handler đã đặt, để 429 của API-EXT-RECOVER báo `3600` thay vì 900 của giới hạn đăng nhập.
- `test/contract/devices_test.go`: required tests. Thêm helper `restarted`, mở server thứ hai trên cùng DB để chứng minh vế "kể cả sau khi khởi động lại" của AC6.
- `docs/api`: 8 file, mỗi `API-…` một file (AGENTS.md bắt buộc).
- `CHANGELOG.md`: thêm một mục Added.
- `specs/…/US-SH1.4.1-entries-sync.md`: thêm AC9, chuyển từ AC7 của story này (theo lựa chọn của anh).
- `specs/…/US-SH1.4.2-keys-identity-rotate.md`: thêm required test cho đường duyệt app wrap qua API thật (theo lựa chọn của anh).

## Ghi chú cho người duyệt

- **Gửi email sau khi khôi phục:** server chưa có SMTP (không có biến cấu hình nào), nên chỉ ghi audit và log `vault opened with the recovery key`. Các thiết bị khác của tài khoản thấy sự kiện này qua `recovered` của API-EXT-ME. Có ghi trong `docs/api/API-EXT-RECOVER.md`.
- **Khác bản gốc:**
  - Có `Retry-After: 3600` trên 429.
  - Id thiết bị không phải UUID nhận 404, không để lỗi DB thành 500 trên Postgres.
  - API-EXT-DEVICE-APPROVE trả 409 nếu thiết bị bị duyệt hoặc thu hồi đúng lúc đang ghi (transaction rollback).
- **Chưa làm:** bản gốc giới hạn mỗi user bằng `allowRequest` (429 `"too many requests"`) trên các route này. Không AC nào yêu cầu.
- Các test cần DB (`approveByApp`, `foreignDevice`, `count`) bị skip khi dùng `BASE_URL`, như ở US-SH1.3.1.
- `spec.md` đang có conflict marker chưa giải quyết ở mục Decisions (do một conversation khác), nên mình không sửa. Hai quyết định của story này nằm trong Decisions của story.

## Còn lại

- AC7 làm ở US-SH1.4.1 AC9, dùng `RequirePaired` đã có.
