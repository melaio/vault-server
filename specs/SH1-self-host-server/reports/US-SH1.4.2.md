# Báo cáo US-SH1.4.2 — Khoá, danh tính, keyring tài khoản và xoay khoá

Trạng thái: `review`. Đã tick AC1–AC10. AC8 có bằng chứng là e2e (2026-12-11), làm thay cho thử tay theo yêu cầu của người dùng.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | `TestVaultKeys` (SQLite, Postgres). App wrap rồi đọc lại: `{ownerKind:"user", ownerId:<uid>, keyVersion:1, wrappedKey, createdAt (ISO ms), wrappedFor:"account"}`. Lọc `ownerKind=user&ownerId=me` và `ownerId=<uid>` ra 1 key; key team lọc theo `ownerId`. Personal của người khác: 403 `that vault isn't yours`. Team lạ: 403 `you don't have access to that team`. Không auth: 401. Browser đang chờ nhận `{keys:[]}`. Browser đã duyệt nhận 2 key `account` và 1 key `device`, kể cả khi query trỏ team lạ (query bị bỏ qua). |
| AC2 | `TestVaultKeys`: wrap 60 byte và wrap không phải base64 nhận 400 `that wrapped key isn't valid`; 8193 ký tự và `keyVersion:0` nhận 400 `that request isn't valid`; personal cho tài khoản khác 403 `a personal key is wrapped only for its account`; key team cho người ngoài 404 `that person isn't in the team`; member thường 403 `forbidden`. Browser đang chờ, browser đã duyệt nhưng tài khoản chưa có keyring, và web vault đều nhận 403 `a browser can't wrap keys`. Có `deviceId` thì duyệt luôn thiết bị (xem dòng "app wrap" bên dưới); `deviceId` lạ 404 `that browser isn't there`. `TestVaultPutOwnKey` (vế a): wrap lại key personal đang giữ ở v1 thì 200; v2 thì 403 `this browser holds no key of that vault at that version`; key team của team đang là member và đang giữ thì 200, chưa giữ thì 403; team lạ 404 `you aren't in that team`. Khoá personal đầu tiên khi đã có khoá personal (device key của thiết bị khác): 403. `TestVaultSelfSetup`: khoá personal đầu tiên v1 được thêm, ghi một dòng `key.wrap`. `TestVaultFirstPersonalKeyRace`: 4 browser cùng gửi khoá đầu tiên; chỉ có đúng một dòng khoá personal; mọi trả lời đều là 200, 403 hoặc 409 `this account already has a personal vault key: sync to get it`. Nhánh 409 chỉ xảy ra khi thua lúc insert (`ON CONFLICT DO NOTHING`, 0 dòng). |
| AC3 | `TestVaultIdentity`: device token gọi GET và PUT đều nhận 401 `sign in first`. Key 31 byte nhận 400 `that public key isn't valid`; 65 ký tự nhận 400 `that request isn't valid`. PUT rồi GET ra `{email, publicKey}`. `?email=` viết hoa vẫn tìm ra chính mình. Người ngoài, địa chỉ lạ, lời mời đã hết hạn: 404 `no vault key for that address`. Lời mời còn hạn (email khác hoa thường) và đồng đội: 200. Khi có keyring, PUT key khác nhận 409 `this account's identity is its keyring's: …`, PUT đúng key keyring thì 200, và GET trả key của keyring. |
| AC4 | `TestVaultKeyring`: trả đủ `{publicKey, wrappedPrivateKey, salt, iterations, version, createdAt, updatedAt, previous}`, với `"previous":null` lúc mới tạo. Sau khi bọc lại thì `previous` có `replacedAt`, `expiresAt = replacedAt + 30 ngày`. Lùi `previous_replaced_at` 30 ngày + 1 phút thì `previous` thành null. Browser khác của tài khoản đọc được. Chưa có keyring: 404 `this account has no keyring yet` (`TestVaultKeyringWaitingBrowser`: browser đang chờ cũng đọc được và nhận 404 này). |
| AC5 | `TestVaultKeyring`: 6 body sai (pk 31 byte, wrap 59 và 513 byte, salt 15 byte, 99999 iterations, version 0) đều nhận 400 `that keyring isn't valid`. Lần đầu trả `{ok:true, version:1}` và `vault_identity.public_key` bằng pk. Bọc lại thì wrap cũ thành `previous`. Bọc lần ba, rồi gửi y hệt lần nữa, `previous` vẫn là wrap đầu và `replacedAt` không đổi. Qua 30 ngày thì lần bọc kế mới đẩy wrap mới vào `previous`. pk khác hoặc version khác: 409 và keyring không đổi. Web vault: 403. `TestVaultKeyringWaitingBrowser`: 403 `a browser waiting for approval can't set up a keyring`. `TestVaultSelfSetup`: browser đang chờ của tài khoản trống (`newAccount:true`) tạo được keyring. Key team bọc cho danh tính cũ bị xoá; có đúng một sự kiện `member.keyring` cho team; browser hết chờ. Browser thứ hai nhận 409. Điều kiện nằm trong một câu `INSERT … ON CONFLICT (user_id) DO UPDATE … WHERE version = excluded.version AND public_key = excluded.public_key`. Câu này không trả dòng nào thì là 409. |
| AC6 | `TestVaultRotate`: device token nhận 401. Owner xoay từ v3 lên v4 với 2 wrap thì nhận `{keyVersion:4}`; `team.key_version`, `vault.key_version` = 4, có 2 wrap ở v4. v4 lần nữa: 409 `the team's key is already at that version`. v3: 409 `… moved past that version`. Wrap cho người ngoài: 404 `a wrapped key is for someone outside the team`, và không ghi gì (version vẫn 4, không có wrap v5). Wrap hỏng 400 `a wrapped key isn't valid`. `keyVersion:1`, `wraps:[]`, 1001 wrap, `ownerKind:"user"` đều nhận 400 `that request isn't valid`. Member thường: 403 `forbidden`. Team lạ: 403. |
| AC7 | Các test trên đếm `vault_audit` theo action: `key.wrap` (personal, team, device key có `target_device_id`, khoá personal đầu tiên), `device.approve` (đúng 1 khi app wrap cho thiết bị), `keyring.set` (1), `keyring.rewrap` (1 sau lần bọc lại đầu), `identity.update` (1), `key.rotate` (1). |
| AC8 | `npm run e2e:selfhost` ở ../melaio-vault-extension (`scripts/e2e-selfhost.mjs`). Script build server này và web vault `web/` (như Dockerfile, `VITE_API_BASE=''`), chạy server trên một cổng localhost với SQLite mới, tạo admin bằng `/setup`, rồi chạy Chromium thật. (1) Profile A có extension đã build, `apiBase` trỏ vào server, tài khoản admin chưa thiết lập gì: ghép qua trang connect và Allow của server, rồi extension tạo keyring (API-VAULT-KEYRING-GET 200) và khoá personal (KEYS-LIST có `ownerKind:"user"`). Vault mở: lưu một mục rồi đọc lại đúng mật khẩu. (2) Tài khoản B có khoá personal (đặt như Melaio One) nhưng chưa có keyring: không tạo keyring (404), vault không mở, thiết bị có trong API-VAULT-DEVICES với `approvedAt:null`. (3) Browser thứ hai A2 của A: passphrase mở vault ngay, sau `sync` đọc được mục A đã lưu. (4) Web vault cùng origin, đi qua UI: đặt master password → Connect → trang `/auth/sign-in` của server (form email và mật khẩu của B) → Allow → quay về `/?code=` (đã có token và `deviceId`) → unlock → màn chờ; thiết bị web có trong API-VAULT-DEVICES và chưa duyệt. Script đóng vai Melaio One: bọc khoá personal của B cho thiết bị đó (API-VAULT-KEYS-WRAP có `deviceId`, 200). Web vault tự hỏi lại, mở vault và hiện email của B. Kết quả: 12/12 `ok`. |
| AC9 | `test/contract/p114_test.go`, SQLite và Postgres. `TestP114WrapAuth`: wrap có `mac` (32 byte) và `signature` (64 byte) đọc lại đúng từng trường; ghi lại chỉ với `mac` thì `signature` thành `null`; `null` hoặc không gửi thì cả hai `null`; `mac` 31/33 byte, không base64, thiếu padding, rỗng, `signature` 63/65 byte, thiếu padding đều nhận 400 `that wrapped key isn't valid` và không đổi wrap đang lưu; wrap cho thiết bị (`deviceId`) giữ `mac`/`signature`, device token đọc lại được. `TestP114RotateAuth`: rotate với `mac`/`signature` ở từng wrap đọc lại đúng; `signature` 63 byte hoặc `mac` 31 byte nhận 400 `that wrapped key isn't valid`, không ghi wrap nào. Code: `internal/vault/keys.go` (`WrapAuth`, chỉ kiểm định dạng), migration `0003_p114.sql` (cột `mac`, `signature` ở `vault_member_key`, `vault_device_key`). |
| AC10 | `TestP114SigningKey` (SQLite, Postgres): keyring mới trả `"signingKey":null`; PUT có `signingKey` thì GET trả lại; PUT không có `signingKey` giữ bản cũ; `signingKey` khác thì thay; gửi lại cùng key không thêm audit; đúng 2 dòng `keyring.signing` (đặt lần đầu trên keyring có sẵn, thay); 31/33 byte, không base64, rỗng, thiếu padding nhận 400 `that keyring isn't valid`. Code: `internal/vault/keyring.go`, cột `vault_keyring.signing_key`. |

Required test "app wrap" (từ US-SH1.3.2), trong `TestVaultKeys`: app gọi API-VAULT-KEYS-WRAP với `deviceId` của browser `a` đang chờ. `a` có `pending:false` ở API-EXT-ME và `approvedAt` khác null ở API-VAULT-DEVICES. Sau đó `a` duyệt chéo `b` qua API-EXT-DEVICE-APPROVE (200), và `b` hết chờ.

## Lệnh test và kết quả (2026-12-10)

Tôi chạy trên bản sao `/tmp/vs-keys`, có đúng nội dung các edit này. Postgres 17 chạy trong Docker tạm (cổng 55435) và đã dừng sau khi chạy.

| Lệnh | Kết quả |
|---|---|
| `gofmt -l internal test cmd`; `go vet ./... && go vet -tags dev ./internal/web` | sạch |
| `TEST_DATABASE_URL=postgres://…:55435/vault go test -race -p 1 -count=1 -v ./test/contract -run 'TestVaultKeys\|TestVaultPutOwnKey\|TestVaultKeyring\|TestVaultSelfSetup\|TestVaultFirstPersonalKeyRace\|TestVaultIdentity\|TestVaultRotate'` | 8 test top-level PASS, mỗi test PASS trên cả `sqlite` lẫn `postgres` (16 subtest), 0 FAIL |
| `TEST_DATABASE_URL=… go test -race -p 1 -count=1 ./internal/vault ./internal/web ./internal/pair ./test/contract` | 4 package ok |
| `TEST_DATABASE_URL=… go test -p 1 -count=1 -v ./test/contract` | 36 test top-level PASS, 0 FAIL, 0 SKIP |
| `go test -count=1 -tags dev ./internal/web` | ok |

### P114 (AC9, AC10), 2026-12-10

| Lệnh | Kết quả |
|---|---|
| `go vet ./...` | sạch |
| `go test -count=1 ./internal/...` | 8 package ok |
| `go test -count=1 ./test/contract` (SQLite) | ok |
| `TEST_DATABASE_URL=postgres://…:55432/postgres go test -count=1 ./test/contract -run P114 -v` (Postgres 16 trong container tạm) | `TestP114WrapAuth`, `TestP114RotateAuth`, `TestP114SigningKey`, `TestP114PairFingerprint` PASS trên `sqlite` và `postgres` |
| `TEST_DATABASE_URL=… go test -p 1 -count=1 ./internal/store ./test/contract` | 2 package ok (cả suite, có migration `0003_p114`) |

Chạy không `-p 1` thì `internal/store` và `test/contract` cùng xoá một DB Postgres, ra lỗi `relation "schema_migration" does not exist`; CI đã chạy `-p 1`.

### AC8, 2026-12-11

| Lệnh | Kết quả |
|---|---|
| `npm run build && CI=1 npm run e2e:selfhost` (../melaio-vault-extension, Chromium for Testing headless) | 12 dòng `ok`: API-SERVER-INFO; khoá của B; AC8 (1) ×3; (2) ×2; (3); (4) ×3 và bước duyệt; `e2e:selfhost ok` |
| `go test ./... -count=1` | 12 package ok (có `TestNullOriginForms` mới) |
| `cd web && pnpm typecheck && pnpm test` | sạch; 33/33 |

Hai lỗi e2e tìm ra, đã sửa (chỉ lộ ra trong trình duyệt thật):

1. Web vault trong image trỏ Connect về `https://melaio.com` (`web/src/main.tsx`, `melaioBase` mặc định), nên không ghép được với chính server. Giờ mặc định là `''`: trang connect cùng origin. `VITE_MELAIO_BASE` vẫn đổi được.
2. Trang của server gửi `Referrer-Policy: no-referrer`, nên Chrome POST mọi form với `Origin: null`, cả khi cùng origin. `fromThisSite` (`internal/web/auth.go`) so `null` với `PUBLIC_URL` và từ chối "that request came from another site": `/setup`, đăng nhập, đăng ký, đổi mật khẩu, invite, sign-out và Allow (`pair.go`) đều hỏng trong trình duyệt. Giờ `Origin: null` chỉ được nhận khi có `Sec-Fetch-Site: same-origin`. `TestNullOriginForms`: `null` + `same-origin` đăng nhập được (303); `null` + `cross-site`, `same-site`, `none` hay không có header thì 403, và sign-out bị từ chối không kết thúc phiên. Phần này thuộc US-SH1.2.1 (đã `done`); spec của nó không bị sửa.

## Outside touches

- `internal/web/keys.go` (mới) và `internal/web/server.go`: handler của 7 route và đăng ký route cùng `API-…`. Lý do: AC1–AC6 là endpoint HTTP.
- `test/contract/keys_test.go`: contract test của story (Required tests).
- `docs/api/`: `API-VAULT-KEYS-LIST.md`, `API-VAULT-KEYS-WRAP.md`, `API-VAULT-IDENTITY-GET.md`, `API-VAULT-IDENTITY-PUT.md`, `API-VAULT-KEYRING-GET.md`, `API-VAULT-KEYRING-PUT.md`, `API-VAULT-ROTATE.md`, theo AGENTS.md.
- `CHANGELOG.md`: thêm một mục Added.
- (AC8) `web/src/main.tsx`, `web/src/vite-env.d.ts`: `melaioBase` mặc định cùng origin. `internal/web/auth.go` (`fromThisSite`) và `internal/web/auth_test.go` (`TestNullOriginForms`): nhận form cùng origin gửi `Origin: null`. Ở ../melaio-vault-extension: `scripts/e2e-selfhost.mjs` và script `e2e:selfhost` trong `package.json`. Không thêm CHANGELOG cho hai lỗi vì chúng nằm trong code chưa phát hành.
- Không đổi schema hay migration: các bảng `vault_keyring`, `vault_identity`, `vault_member_key`, `vault_device_key`, `vault_team_event` đã có trong `0001_init.sql`.

## Ghi chú cho người duyệt

- **Khác bản gốc:**
  - `ownerId=me` ở API-VAULT-KEYS-LIST được hiểu là chính người gọi, đúng theo AC1. Bản gốc chỉ dùng `me` để kiểm quyền, còn khi lọc thì so với chữ `"me"`, nên trả `[]`.
  - `ownerKind:"org"` nhận 400 `organizations aren't supported on this server`, theo Decision 2026-12-02.
  - Xoay khoá kiểm hết mọi wrap trước rồi ghi tất cả trong một transaction. Bản gốc ghi dần, nên có thể dừng giữa chừng khi gặp wrap lỗi.
  - Dòng audit `device.approve` và `key.wrap` cho device key có ghi `target_device_id`.
- Trùng version ở API-VAULT-ROTATE: theo bản gốc, chỉ nhận 409 khi đã có wrap ở version đó. Version vừa bị tăng khi bỏ một thành viên (chưa ai wrap) thì vẫn xoay được ở chính version đó.
- "Gửi lại y hệt thì không đổi gì" (AC5): `previous`, wrap, salt và iterations không đổi. Như bản gốc, `updated_at` vẫn được cập nhật và vẫn ghi một dòng `keyring.rewrap`.
- Cách biết keyring mới tạo hay đã có: Postgres dùng `RETURNING (xmax = 0)`. Với SQLite, đọc trước trong cùng transaction là đủ, vì transaction lấy khoá ghi ngay lúc BEGIN (`_txlock=immediate`).
- Vế (b) của AC2 (Confirm thành viên bằng device token) đã có cổng kiểm như bản gốc: key team, có `userId`, tài khoản đích có keyring, sau đó phải là admin/owner. Test đầy đủ cho Confirm thuộc US-SH1.5.1.

## Còn lại

- Người duyệt: xem có cần mở lại US-SH1.2.1 vì lỗi `Origin: null` (đã sửa ở đây) không.
- Chữ trên màn Connect và Waiting của `web/` vẫn ghi "melaio.com" và "duyệt trong extension (Cài đặt › Thiết bị)". Chữ này sai cho self-host nhưng không chặn luồng.
