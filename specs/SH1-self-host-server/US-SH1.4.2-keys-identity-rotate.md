---
id: US-SH1.4.2
title: Khoá, danh tính, keyring tài khoản và xoay khoá
fr: FR-SH1.4
persona: USER
priority: M
status: done
after: [US-SH1.3.1]
touches: [internal/vault/keys, internal/vault/keyring, internal/web, web/src/main.tsx, test/contract, docs/api, CHANGELOG.md]
---
# US-SH1.4.2 — Khoá, danh tính, keyring tài khoản và xoay khoá

## User story

Là người dùng, tôi muốn server giữ keyring tài khoản (đã bọc bằng passphrase), các key wrap và public key của tôi (không bao giờ giữ key rõ), để mỗi thiết bị mở được vault chỉ bằng đăng nhập và passphrase, và mỗi thành viên team mở được vault team.

## Acceptance criteria

- [x] **AC1** `GET /api/vault/keys` (API-VAULT-KEYS-LIST) trả `{keys:[{ownerKind, ownerId, keyVersion, wrappedKey, createdAt, wrappedFor}]}`, với `wrappedFor` là `"account"` hoặc `"device"`. Gọi bằng device token thì bỏ qua query và trả key wrap cho tài khoản cộng device key của chính thiết bị (`[]` khi đang chờ duyệt). Gọi bằng phiên app thì trả key wrap cho tài khoản, lọc được theo `ownerKind`/`ownerId` (`ownerId:"me"` là chính người gọi).
- [x] **AC2** `PUT /api/vault/keys` (API-VAULT-KEYS-WRAP) nhận `{ownerKind, ownerId, userId?, deviceId?, keyVersion, wrappedKey}`:
  - `wrappedKey` phải là base64 dài tối đa 8192 ký tự và giải ra ít nhất 61 byte.
  - Device token chỉ được ghi trong hai trường hợp, còn lại nhận 403 `"a browser can't wrap keys"`: (a) thiết bị đã duyệt, không phải web, tài khoản có keyring, không có `deviceId` và `userId` trống hoặc là chính mình: wrap lại cho tài khoản một key mà tài khoản hoặc thiết bị đã giữ ở đúng version đó, nếu không thì 403 `"this browser holds no key of that vault at that version"`; (b) Confirm thành viên team (US-SH1.5.1).
  - Ngoại lệ của (a), khoá personal đầu tiên (P110): `ownerKind:"user"`, `keyVersion` là 1, và tài khoản chưa có khoá personal nào (bọc cho tài khoản hay cho thiết bị nào). Server chỉ thêm mới, không bao giờ thay, ghi audit `key.wrap` và trả `{ok:true}`. Đã có khoá personal thì vẫn là 403 như trên; thua một lần ghi song song thì 409 `"this account already has a personal vault key: sync to get it"`.
  - Ngoại lệ thứ hai của (a), khoá đầu tiên của team: thiết bị đã duyệt, không phải web, là admin hoặc owner của team; `ownerKind:"team"`, `keyVersion` bằng `team.key_version` hiện tại, và chưa thành viên hay trình duyệt nào giữ wrap ở version đó. Server lưu wrap cho chính người gọi và ghi audit `key.wrap`; team đã có khoá ở version đó nhận 409 `"this team's vault already has a key: ask an admin who holds it to share it with you"`; không phải admin/owner hoặc version khác vẫn nhận 403 `"this browser holds no key of that vault at that version"`.
  - Có `deviceId` thì đó là device key, và lần wrap đầu tiên duyệt luôn thiết bị.
  - Key personal luôn thuộc người gọi; wrap cho tài khoản khác nhận 403 `"a personal key is wrapped only for its account"`. Key team cho người không trong team nhận 404 `"that person isn't in the team"`.
- [x] **AC3** `GET/PUT /api/vault/identity` (API-VAULT-IDENTITY-GET, API-VAULT-IDENTITY-PUT) chỉ nhận phiên, device token nhận 401. Public key phải là 32 byte. Khi tài khoản có keyring, public key của keyring là danh tính, và PUT một key khác nhận 409 `"this account's identity is its keyring's: open the keyring with your passphrase"`. `?email=` tìm không phân biệt hoa thường, và chỉ trả `{email, publicKey}` cho chính mình, đồng đội, hoặc địa chỉ có lời mời còn hạn vào team của người gọi; còn lại nhận 404 `"no vault key for that address"`.
- [x] **AC4** `GET /api/vault/keyring` (API-VAULT-KEYRING-GET), cho phiên app hoặc mọi device token (kể cả đang chờ), trả `{publicKey, wrappedPrivateKey, salt, iterations, version, createdAt, updatedAt, previous}`. `previous` là `{wrappedPrivateKey, salt, iterations, replacedAt, expiresAt}` trong 30 ngày sau lần bọc lại, ngoài ra là `null`. Chưa có keyring thì nhận 404 JSON `"this account has no keyring yet"`.
- [x] **AC5** `PUT /api/vault/keyring` (API-VAULT-KEYRING-PUT) nhận `{publicKey (32 byte), wrappedPrivateKey (60–512 byte), salt (16–64 byte), iterations (100000–10000000), version ≥ 1}` và trả `{ok:true, version}`:
  - Lần đầu thì tạo keyring, ghi `vault_identity.public_key` và một sự kiện `member.keyring` cho mỗi team của người gọi. Nếu tài khoản đã có danh tính với public key khác, các member key team của người gọi bị xoá trong cùng transaction: tài khoản chờ Confirm lại ở từng team (US-SH1.5.1).
  - Lần sau chỉ thay wrap, salt và iterations khi trùng `version` và `publicKey`; khác thì 409 `"this account has another keyring: read it again and open it with your passphrase"`. Điều kiện này nằm trong một câu upsert có điều kiện, không đọc rồi mới ghi.
  - Wrap cũ được giữ làm `previous`, và không bị ghi đè lần nữa trong 30 ngày. Gửi lại y hệt thì không đổi gì.
  - Thiết bị web nhận 403 `"the web vault can't set up a keyring"`; sai định dạng nhận 400 `"that keyring isn't valid"`.
  - Thiết bị đang chờ chỉ được tạo keyring khi tài khoản chưa thiết lập (như `newAccount`, US-SH1.3.1). Nếu không: tài khoản đã có keyring (một thiết bị khác vừa tạo) thì 409 `"this account has another keyring: read it again and open it with your passphrase"`; còn lại (khoá personal nằm ở nơi khác) thì 403 `"a browser waiting for approval can't set up a keyring"`.
- [x] **AC6** `POST /api/vault/rotate` (API-VAULT-ROTATE), chỉ cho phiên và admin hoặc owner của team, nhận `{ownerKind:"team", ownerId, keyVersion ≥ 2, wraps:[{userId, wrappedKey}]}` (1–1000 wrap). Version cũ hơn nhận 409 `"the team's key has already moved past that version"`; trùng version nhận 409 `"the team's key is already at that version"`; wrap cho người ngoài team nhận 404. Thành công thì cập nhật `team.key_version` và `vault.key_version`, trả `{keyVersion}`.
- [x] **AC7** Mọi lần ghi key đều để lại một dòng `vault_audit` với action như bản gốc (`key.wrap`, `key.rotate`, `identity.update`, `device.approve`, `keyring.set`, `keyring.rewrap`).
- [x] **AC9** (P114, C1) API-VAULT-KEYS-WRAP và mỗi phần tử `wraps` của API-VAULT-ROTATE nhận thêm `mac` (base64 của đúng 32 byte) và `signature` (base64 của đúng 64 byte), cả hai tuỳ chọn; sai định dạng nhận 400 `"that wrapped key isn't valid"`. API-VAULT-KEYS-LIST trả lại đúng các trường đã lưu (`null` khi không có). Server chỉ kiểm định dạng, không kiểm `mac` hay chữ ký. Ghi lại một wrap đã có thì `mac`/`signature` cũ được thay cùng `wrappedKey`.
- [x] **AC10** (P114) API-VAULT-KEYRING-PUT nhận `signingKey` (base64 của đúng 32 byte, tuỳ chọn) và API-VAULT-KEYRING-GET trả lại nó (`null` khi chưa có). Gửi `signingKey` khác với bản đang lưu thì thay luôn, có audit `keyring.signing`; sai định dạng nhận 400 `"that keyring isn't valid"`.
- [x] **AC8** (từ US-SH1.3.1 AC7) Thử tay end-to-end: extension với `apiBase` trỏ vào server, và web vault cùng origin, đều ghép được. Với tài khoản chưa thiết lập, extension tự tạo keyring và khoá personal rồi mở được vault; với tài khoản có khoá personal nhưng chưa có keyring, thiết bị ở trạng thái chờ duyệt; với tài khoản đã có keyring, extension mở được vault ngay bằng passphrase.

## Implementation notes

- AC8 dùng phần ghép đã có của US-SH1.3.1 (API-PAIR-APPROVE, API-EXT-TOKEN, API-EXT-ME với `pending` và `newAccount`). Hai vế cần keyring (tự tạo keyring, mở bằng passphrase) dùng API-VAULT-KEYRING-PUT và API-VAULT-KEYS-* của story này.

- Giao thức gốc: `../melaio-web/src/lib/vault.ts` (`keysFor`, `putOwnKey`, `putDeviceKey`, `putMemberKey`, `putKeyring`, `rotateTeamKey`) và `src/app/api/vault/keys/route.ts`. melaio-one gọi theo `internal/vault/cloud.go` (`PutKey`, `PutDeviceKey`, `Rotate`) và `internal/vault/account.go` (`Keyring`, `PutKeyring`); extension theo `src/lib/api.ts` (`keyring`, `putKeyring`, `putKey`).
- Định dạng keyring (KEK PBKDF2, AAD `melaio/account-key/v1|…`) là việc của client; server chỉ kiểm độ dài và không bao giờ mở nó.
- Tài khoản có keyring thì thiết bị mới không chờ duyệt (US-SH1.3.1).
- AC9, AC10 theo US-P114.4.1 AC1–AC2 (../melaio-vault-extension/specs/P114-…): migration thêm cột `mac`, `signature` cho `vault_member_key`/`vault_device_key` và `signing_key` cho `vault_keyring`. Định dạng `mac` (HMAC-SHA256 trên các trường của wrap) và chữ ký Ed25519 là việc của client (`docs/wrap-mac.md` ở extension).

## Required tests

- Contract test: wrap rồi đọc lại (có `wrappedFor`); `putOwnKey` đúng và sai version; xoay khoá với version cũ hoặc trùng; device token gọi vào route chỉ dành cho phiên.
- Contract test keyring: tạo, đọc, bọc lại (có `previous`), ghi đè khác `publicKey` hoặc `version` (409), web (403), thiết bị đang chờ của tài khoản đã có khoá personal (403), `identity?email=` với người ngoài team (404).
- Contract test tự thiết lập (P110): thiết bị đang chờ của tài khoản trống tạo keyring rồi khoá personal version 1; thiết bị đang chờ thứ hai sau đó nhận 409; keyring khác danh tính cũ xoá member key team; khoá personal đầu tiên khi đã có khoá personal nhận 403.
- (P114) Contract test: wrap có `mac` và `signature` rồi đọc lại đúng từng trường; wrap không có hai trường trả `null`; `mac` không phải 32 byte hoặc `signature` không phải 64 byte nhận 400; xoay khoá với `signature` ở từng wrap; keyring có `signingKey`, đổi `signingKey`, `signingKey` sai độ dài (400). Chạy được với `BASE_URL` trỏ vào melaio-web bản dev.
- (từ US-SH1.3.2) Contract test đường duyệt "app wrap": app gọi API-VAULT-KEYS-WRAP với `deviceId` cho một thiết bị đang chờ. Thiết bị được duyệt (`pending` false ở API-EXT-ME, `approvedAt` khác null ở API-VAULT-DEVICES) và duyệt chéo được thiết bị khác (API-EXT-DEVICE-APPROVE).

## Decisions

- 2026-12-10 · Chỉ còn AC8 của US-SH1.4.2: thử tay extension và web vault với server chạy ở localhost:8080. Anh/chị đã thử chưa, kết quả thế nào? → Chưa thử, để sau
- 2026-12-11 · AC8 thử tay thế nào? → Dựng e2e thay cho thử tay (`npm run e2e:selfhost` ở ../melaio-vault-extension): extension thật và web vault của server, trên Chromium, với server thật build từ repo này.
- 2026-12-10 · P114 (wrap có xác thực) đổi gì ở story này? → Thêm AC9 (`mac`, `signature` khi ghi key và xoay khoá) và AC10 (`signingKey` của keyring); server chỉ lưu và trả, không kiểm.
- 2026-12-13 · Team tạo ở web vault thì ai tạo khoá đầu tiên? → Trình duyệt đã duyệt của admin/owner, qua API-VAULT-KEYS-WRAP như ngoại lệ thứ hai của (a): extension có nút "Set up the … vault" và trên self-host không client nào khác làm việc đó; khoá do chính trình duyệt tạo nên không có khoá nào bị chiếm.
