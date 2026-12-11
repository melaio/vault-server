# Báo cáo US-SH1.3.1 — Ghép thiết bị và device token

Trạng thái: `review`. Đã tick AC1–AC6 và AC8–AC11. AC7 đã chuyển sang US-SH1.4.2 AC8 (xem "Còn lại").

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | Contract `TestPairConnectPage` (SQLite, Postgres). Chưa có phiên thì `GET /extension/connect?…` trả 302 tới `/auth/sign-in?next=/extension/connect?…`; `next` giữ nguyên `challenge` và `publicKey`. Có phiên thì 200, hiện tên thiết bị, `id="fingerprint">` + fingerprint, nút `Allow`, và link `Deny` (`role="button"`) tới `redirect?error=denied`. Redirect không hợp lệ thì trang báo lỗi và không có Allow. |
| AC2 | Contract `TestPairApprove`. Redirect `http://…chromiumapp.org`, có userinfo, domain lạ hoặc không phải URL: 400 `Bad redirect`. Chưa có phiên: 302 `?error=signin`. publicKey 31 byte hoặc thiếu padding: `the extension sent no usable key`. challenge 42 hoặc 129 ký tự: `the PKCE challenge isn't valid`. Sai fingerprint: `the fingerprint doesn't match the key`; fingerprint chữ thường vẫn qua. Thiết bị thứ 6: `an account keeps 5 browsers — revoke one first`. Hợp lệ: 302 tới `redirect?code=`. Code hết hạn sau 60 s: `TestExtTokenErrors` đặt `expires_at` về quá khứ. Unit `TestTarget`, `TestFingerprint` (vector `MZUHVLPY`), `TestValidPublicKey`. |
| AC3 | `TestPairApprove`: redirect `https://…chromiumapp.org/cb` cho kind `extension`; redirect là origin `PUBLIC_URL` cho kind `web`. Có đúng 2 dòng `vault_audit` `device.connect` (owner = actor = tài khoản). `TestTarget`: origin trong `WEB_ORIGINS` cho kind `web`. `TestWebOrigins` (config). |
| AC4 | Contract `TestExtTokenErrors`: trả 400 với câu lỗi giống bản gốc cho từng trường hợp: thiếu code hoặc verifier, code lạ, verifier sai (so với `base64url(sha256)`), publicKey sai, redirect sai, code đã dùng, code hết hạn, thiết bị đã thu hồi. Hợp lệ thì 200 `{token:"mld_…", deviceId, account:{id, email, name}}`. `TestPairFullChain` dựng chuỗi đầy đủ bằng client giả với verifier và challenge thật. |
| AC5 | `auth.DeviceByToken` tìm theo `sha256` hex và đẩy `token_expires_at` thành now + 90 ngày. `TestPairFullChain`: đặt hạn còn 1 giờ, gọi API-EXT-ME, hạn mới ≈ now + 90 ngày (sai số dưới 1 phút). Token hết hạn, token đã thu hồi và token lạ đều nhận 401 `{"error":"sign in first"}`. `TestLock` (auth) vẫn qua. |
| AC6 | Contract `TestExtMe`. Tài khoản trống: extension có `pending` true và `newAccount` true; web vault có `pending` true và `newAccount` false. Chỉ có khoá team: `newAccount` vẫn true, và `teams` có `{id, name, role:"owner"}`. Chỉ có device key `user` của một thiết bị khác: `newAccount` false. Có khoá personal: false. Có keyring: `pending` false. `recovered` rỗng khi thiết bị còn chờ; chỉ lấy 7 ngày gần nhất (dòng 8 ngày trước bị bỏ); bỏ thiết bị đang gọi; tối đa 10 dòng. Gọi bằng phiên thì không có `device`. `signIn` là `{password:true, providers:[]}`; với tài khoản OIDC, `TestExtMeOIDC` cho `{password:false, providers:["oidc"]}`. |
| AC8 | `TestPairApprove`: code decode được 32 byte (256 bit, ≥ 128). Contract `TestExtTokenLimit`: 10 lần sai đều 400, lần thứ 11 (dù code đúng) nhận 429 `"too many tries: wait a minute"` kèm `Retry-After: 60`. Unit `TestLimiter`: giới hạn theo từng IP và hết chặn sau 1 phút. IP lấy theo `config.ClientIP` (quy tắc `TRUST_PROXY`). |
| AC9 | `TestPairConnectPage`: trang connect có `nosniff`, `no-referrer`, `X-Frame-Options: DENY`, `frame-ancestors 'none'` và `default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self' https://abcdefghijklmnop.chromiumapp.org;`. Redirect không hợp lệ thì chỉ có `form-action 'self';`. `frame-ancestors 'none'` cùng `X-Frame-Options: DENY` khiến trình duyệt không hiện trang trong iframe ở origin khác. HSTS khi `PUBLIC_URL` là https: `TestSecurityHeaders` có từ trước. |
| AC10 | Contract `TestExtMeEpoch`: `epoch` không rỗng và giống nhau giữa device token và phiên. Sau `store.NewEpoch` (lệnh `new-epoch`) thì `epoch` đổi theo. Test có `selfHostOnly`, vì bản gốc không có `epoch`. |
| AC11 | Contract `TestP114PairFingerprint` (SQLite, Postgres): mã 26 ký tự, 8 ký tự (client cũ) và chữ thường đều ghép được; 25, 9, 27 ký tự, sai ký tự cuối, mã của key khác nhận `error=the fingerprint doesn't match the key`, không có `code`; thiết bị lưu đủ 26 ký tự (API-VAULT-DEVICES trả đúng mã, Postgres `vault_device.fingerprint` là `varchar(32)` sau migration `0003_p114`); trang connect hiện mã đã gửi theo nhóm 4 (`5RRF Q4ZR …`, và `ABCD EFGH` cho 8 ký tự). `TestPairConnectPage` cập nhật theo mã nhóm 4. Unit `internal/pair/pair_test.go` `TestFingerprint`: khớp vector của extension (`2CRrMk38…` → `5RRFQ4ZRRAPXS6LFFB44KGUQAW`), 8 ký tự vẫn là `MZUHVLPY`, `Group` đúng. |

## Lệnh test và kết quả (2026-12-09)

Tôi chạy trên một bản sao của repo ở `/tmp/vs-pair`, có đúng nội dung các edit. Postgres 17 chạy trong Docker tạm (cổng 55433) và đã dừng sau khi chạy.

| Lệnh | Kết quả |
|---|---|
| `gofmt -l .`; `go vet ./... && go vet -tags dev ./internal/web` | sạch |
| `TEST_DATABASE_URL=postgres://…:55433/vault go test -race -p 1 -count=1 ./internal/auth ./internal/config ./internal/pair ./internal/web ./test/contract` | 5 package ok |
| như trên, `-v`, đếm | 66 test PASS, 40 subtest PASS, 0 FAIL, 0 SKIP |
| `go test -count=1 -tags dev ./internal/web` | ok |
| Chạy lại trên repo (sau khi edit đã ghi): `gofmt -l . ; go vet ./... && go test -count=1 ./internal/auth ./internal/config ./internal/pair ./internal/web ./test/contract` | sạch; 5 package ok (SQLite) |

AC11 (2026-12-10): `go test -count=1 ./internal/pair` ok; `go test -count=1 ./test/contract` (SQLite) ok; `TEST_DATABASE_URL=… go test -count=1 ./test/contract -run P114 -v` → `TestP114PairFingerprint/sqlite` và `/postgres` PASS; `TEST_DATABASE_URL=… go test -p 1 -count=1 ./internal/store ./test/contract` ok.

Required tests: contract cho từng mã lỗi của API-EXT-TOKEN (`TestExtTokenErrors`), cho 429 sau 10 lần sai (`TestExtTokenLimit`), cho chuỗi ghép đầy đủ (`TestPairFullChain`), và API-EXT-ME (`TestExtMe`, `TestExtMeOIDC`). Tất cả PASS trên SQLite và Postgres.

## Outside touches

- `internal/auth`: `DeviceByToken` đẩy hạn token thành 90 ngày mỗi lần dùng, và có hằng `DeviceTokenTTL` (AC5). Report US-SH1.2.1 đã ghi là story này phải dùng hàm đó.
- `internal/config`: đọc `WEB_ORIGINS` và thêm `WebVaultOrigins()` (AC2, AC3). README và `.env.example` đã có biến này từ trước. Có thêm `TestWebOrigins`.
- `test/contract`: target chạy trong tiến trình được truy cập DB (`needStore`, `exec`). Lý do: chưa có endpoint nào tạo khoá, keyring hay audit `device.recover` (việc của US-SH1.3.2 và US-SH1.4.x), và test code hết hạn không thể chờ 60 s. Khi dùng `BASE_URL` thì các check này bị skip. Thêm `pair_test.go`.
- `internal/web/server_test.go`: `TestGoPathsNeverServeIndex` bỏ `/extension/connect`, vì giờ đây là trang thật. Thay bằng `/extension/connect/approve/x`.
- `docs/api`: `API-PAIR-APPROVE.md`, `API-EXT-TOKEN.md`, `API-EXT-ME.md`.
- `CHANGELOG.md`: thêm một mục Added.

## Ghi chú cho người duyệt

- **Khác bản gốc:**
  - Approve trả 302 thay vì 307 của Next.js, theo đúng AC2.
  - Approve kiểm thêm `Origin` (403 nếu đến từ site khác), để chặn một trang lạ tự post form ghép thiết bị của nó vào tài khoản người dùng.
  - Có thêm limiter 429 và trường `epoch`.
  - Các chỗ này đều có `selfHostOnly` hoặc được ghi trong `docs/api`.
- `teams` trong API-EXT-ME có thêm `autoConfirm`, giống bản gốc (P106).
- Bản gốc có giới hạn 429 theo user trên API-EXT-ME (`allowRequest`). Tôi chưa làm, vì không AC nào yêu cầu.

## Còn lại

- **AC7** (thử tay end-to-end) chưa làm được:
  - Vế "extension tự tạo keyring và khoá personal" và vế "mở vault ngay bằng passphrase" cần `PUT /api/vault/keyring` và `/api/vault/keys`. Hai endpoint này thuộc US-SH1.4.2, chưa làm.
  - Thử tay cần extension thật, do người dùng chạy.
  - Phần ghép và trạng thái chờ duyệt đã có contract test (`TestPairFullChain`, `TestExtMe`).
- **Quyết định 2026-12-09 (anh), thay quyết định trước:** US-SH1.4.2 có `after: [US-SH1.3.1]`, nên giữ AC7 ở đây thì hai story chờ lẫn nhau. AC7 chuyển sang US-SH1.4.2 thành AC8 (ghi trong Decisions của story). US-SH1.3.1 không còn AC mở và chuyển sang `review`.
