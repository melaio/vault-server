---
id: US-SH1.3.1
title: Ghép thiết bị và device token
fr: FR-SH1.3
persona: USER
priority: M
status: done
after: [US-SH1.2.1]
touches: [internal/pair, internal/web, internal/auth, internal/config, internal/store/migrations, test/contract, docs/api, CHANGELOG.md]
---
# US-SH1.3.1 — Ghép thiết bị và device token

## User story

Là người dùng, tôi muốn ghép extension hoặc web vault với server tự host, theo đúng luồng của melaio.com, để client không phải sửa gì ngoài API base.

## Acceptance criteria

- [x] **AC1** `GET /extension/connect?challenge&redirect&name&fingerprint&publicKey` (SCR-PAIR-CONNECT) khi chưa có phiên thì chuyển sang đăng nhập rồi quay lại. Khi có phiên thì hiện tên thiết bị, fingerprint và hai nút Allow / Deny.
- [x] **AC2** Allow (`POST /extension/connect/approve`, API-PAIR-APPROVE) kiểm đầu vào như `startPairing` của bản gốc:
  - publicKey là base64 chuẩn của đúng 32 byte; challenge dài 43–128.
  - fingerprint là 8 ký tự base32 đầu của `sha256(pk)`.
  - redirect là https trên `*.chromiumapp.org` hoặc là origin `PUBLIC_URL`/`WEB_ORIGINS`, không có userinfo.
  - Đã có 5 thiết bị chưa thu hồi thì báo lỗi `"an account keeps 5 browsers — revoke one first"`.
  Các câu lỗi khác giống bản gốc: `"the extension sent no usable key"`, `"the PKCE challenge isn't valid"`, `"the fingerprint doesn't match the key"`.
  Hợp lệ thì trả 302 tới `redirect?code=` (code sống 60 s); lỗi thì tới `redirect?error=`.
- [x] **AC3** Thiết bị mang kind `web` khi origin của redirect là origin của web vault, còn lại là `extension`. Có audit `device.connect`.
- [x] **AC4** `POST /api/extension/token` (API-EXT-TOKEN), không cần auth, nhận `{code, verifier, publicKey?, redirect?}` và trả `{token:"mld_…", deviceId, account:{id, email, name?}}`. Từng lỗi trả 400: code đã dùng, code hết hạn, `base64url(sha256(verifier))` khác challenge, sai publicKey, sai redirect, thiết bị đã thu hồi.
- [x] **AC5** Device token được tìm theo `sha256` hex. Mỗi lần dùng, hạn được đẩy thành 90 ngày kể từ lúc đó. Token đã thu hồi hoặc hết hạn nhận 401 `{"error":"sign in first"}`.
- [x] **AC11** (P114, M2) API-PAIR-APPROVE nhận `fingerprint` 8 hoặc 26 ký tự base32 đầu của `sha256(pk)` và kiểm theo đúng độ dài gửi lên; độ dài khác nhận 400 `"the fingerprint doesn't match the key"`. SCR-PAIR-CONNECT hiện đủ mã đã gửi theo nhóm 4 ký tự, và `vault_device.fingerprint` lưu được 26 ký tự trên cả SQLite lẫn Postgres.
- [x] **AC6** `GET /api/extension/me` (API-EXT-ME) trả `{account:{id, email, name?, signIn}, teams:[{id, name, role}], device?:{id, pending, newAccount}, recovered:[…]}`.
  - `recovered` chứa audit `device.recover` của 7 ngày gần nhất, tối đa 10 dòng, bỏ thiết bị đang gọi, và rỗng khi thiết bị đang gọi còn chờ duyệt.
  - `device.pending` là `true` khi thiết bị chưa được duyệt **và** tài khoản chưa có keyring (US-SH1.4.2): tài khoản đã có keyring thì thiết bị mới không bao giờ chờ duyệt.
  - `device.newAccount` là `true` khi thiết bị đang chờ, không phải web, và tài khoản chưa thiết lập: không có keyring, không có khoá personal bọc cho tài khoản hay cho thiết bị nào của nó (khoá team hay danh tính riêng thì không tính). Khi đó extension tự thiết lập vault (P110).
  - `account.signIn` là `{password, providers}`: `password` là `true` khi tài khoản có mật khẩu local; `providers` là các cách đăng nhập khác, không trùng (`["oidc"]` với tài khoản OIDC, US-SH1.2.2). Extension dùng nó để cảnh báo khi cách vào duy nhất lại nằm trong vault (P111).
- AC7 (thử tay end-to-end) đã chuyển sang US-SH1.4.2 AC8 (xem Decisions bên dưới).
- [x] **AC8** `code` ở AC2 có ít nhất 128 bit ngẫu nhiên. API-EXT-TOKEN nhận tối đa 10 lần sai mỗi phút cho mỗi IP (lấy IP theo quy tắc `TRUST_PROXY`); quá thì nhận 429 `"too many tries: wait a minute"`.
- [x] **AC9** (từ US-SH1.1.1 AC8) Mọi response có `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` và CSP `frame-ancestors 'none'`; khi `PUBLIC_URL` là https thì thêm `Strict-Transport-Security: max-age=31536000`. Web vault và các trang Go render (`/setup`, `/admin*`, đăng nhập, `/extension/connect*`) có CSP `default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'`; riêng `/extension/connect*` cho phép thêm trong `form-action` đúng origin redirect hợp lệ của yêu cầu đó (AC2). Nhúng `/extension/connect` vào iframe ở origin khác thì trình duyệt không hiện trang. Phần nền có sẵn: `internal/web/headers.go` (`securityHeaders`, `AllowFormAction`).
- [x] **AC10** (từ US-SH1.1.1 AC9) `GET /api/extension/me` trả `epoch` hiện tại (lệnh `vault-server new-epoch` đổi nó sau khi khôi phục backup; lần chạy đầu tiên tạo nó), để client nhận ra dữ liệu đã bị quay lại (P115). Contract test ghi rõ đây là chỗ khác bản gốc. Phần nền có sẵn: `store.Epoch`, `store.NewEpoch`, lệnh `new-epoch`, quy trình khôi phục trong README.

## Implementation notes

- Giao thức gốc: `../melaio-web/src/lib/extension.ts` (`startPairing`, `exchangeCode`, `meFor`) và `src/app/[locale]/extension/connect`.
- Web vault mở trang connect qua `VITE_MELAIO_BASE`. Trên server tự host, trang này ở cùng origin.

## Required tests

- Contract test cho từng mã lỗi của API-EXT-TOKEN, cho 429 sau 10 lần sai, và cho chuỗi ghép đầy đủ dựng bằng một client giả (verifier/challenge thật).
- Contract test API-EXT-ME: `newAccount` đúng với tài khoản trống, sai khi đã có khoá personal (kể cả chỉ có device key), đúng khi chỉ có khoá team; `signIn` với tài khoản mật khẩu. (Tài khoản OIDC không còn từ 2026-12-11.)

## Decisions

- 2026-12-09 · US-SH1.3.1 chỉ còn thiếu AC7 (thử tay end-to-end với extension). Chưa làm được vì hai vế 'extension tự tạo keyring' và 'mở vault bằng passphrase' cần PUT /api/vault/keyring và /api/vault/keys của US-SH1.4.2, mà story đó chưa làm. Anh muốn xử lý AC7 thế nào? → Chờ US-SH1.4.2
- 2026-12-09 · AC7 của US-SH1.3.1 vẫn chưa chứng minh được: US-SH1.4.2 còn ở `todo`, server chưa có PUT /api/vault/keyring và /api/vault/keys. Vì vậy extension không tạo được keyring và không mở được vault bằng passphrase. Ngoài ra, AC7 là bài thử tay với extension thật. Giờ làm gì? → Làm US-SH1.4.2 trước
- 2026-12-09 · AC7 của US-SH1.3.1 và US-SH1.4.2 đang chờ lẫn nhau. AC7 cần keyring của US-SH1.4.2, còn US-SH1.4.2 lại có `after: [US-SH1.3.1]`, nên Melaio để nó ở trạng thái chờ US-SH1.3.1. Không sửa thì không story nào đi tiếp được. Anh muốn gỡ vòng này thế nào? → Chuyển AC7 sang US-SH1.4.2
- 2026-12-09 · AC7 của US-SH1.3.1 vẫn chưa chứng minh được, vì server chưa có endpoint keyring (US-SH1.4.2 còn `todo`). Decisions của story ghi anh đã chọn 'Chuyển AC7 sang US-SH1.4.2', nhưng các edit chuyển AC7 không có trong file. AC7 vẫn nằm ở US-SH1.3.1, US-SH1.4.2 chưa có AC8, và spec chưa ghi Decision. Anh muốn làm gì? → Chuyển lại AC7
