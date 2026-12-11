---
id: US-SH1.5.1
title: Team, thành viên, lời mời và Confirm
fr: FR-SH1.5
persona: USER
priority: M
status: done
after: [US-SH1.4.2]
touches: [internal/teams, internal/vault, internal/mailer, internal/config]
---
# US-SH1.5.1 — Team, thành viên, lời mời và Confirm

## User story

Là chủ một team, tôi muốn tạo team, mời người, đặt vai trò và Confirm thành viên mới bằng fingerprint trên server của mình, để cả team dùng chung một vault mà vẫn zero-knowledge.

## Acceptance criteria

- [x] **AC1** `GET /api/teams` (API-TEAM-LIST) trả mảng trần `[{id, name, slug, keyVersion, autoConfirm, role, createdAt, members}]`. `POST /api/teams` (API-TEAM-CREATE) nhận `{name}` dài 2–80 ký tự, trả 201 và người tạo thành owner.
- [x] **AC2** `PATCH /api/teams/{id}` (API-TEAM-RENAME) dành cho admin trở lên. `DELETE` (API-TEAM-DELETE) chỉ owner gọi được, là xoá mềm, trả `{ok:true}`.
- [x] **AC3** `GET /api/teams/{id}/members` (API-TEAM-MEMBERS) trả mảng trần `[{userId, role, joinedAt, name, email, signingKey, endorsement}]` cho mọi thành viên (`signingKey` lấy từ keyring, US-SH1.4.2 AC10; hai trường là `null` khi chưa có). Đổi role (API-TEAM-MEMBER-ROLE) chỉ owner làm được, và team luôn còn ít nhất một owner (nếu không thì nhận 409). Nâng lên admin hoặc owner nhận thêm `endorsement` (base64 của đúng 64 byte, tuỳ chọn, P114.3.2 AC3), lưu theo thành viên và xoá khi hạ xuống member; sai định dạng nhận 400.
- [x] **AC4** Rời hoặc bị xoá khỏi team (API-TEAM-MEMBER-REMOVE) thì member key và device key team của người đó bị xoá, và `team.key_version` tăng 1 (`vault.key_version` chỉ đổi khi xoay khoá). Xoá người cùng cấp nhận 403 `"you can't remove someone at your level"`; owner cuối cùng rời đi nhận 409 `"make someone else owner before you leave"`.
- [x] **AC5** `POST /api/teams/{id}/invites` (API-TEAM-INVITE-CREATE) nhận `{email, role, locale}`, trả 201 `{id, email, role, expiresAt, link, mailed}` (có SMTP thì gửi thêm email). `GET /api/teams/invites` (API-TEAM-INVITES-MINE) liệt kê lời mời của tôi. `POST /api/teams/invites/{token}` (API-TEAM-INVITE-ACCEPT): hết hạn nhận 410, sai email nhận 403, đã dùng hoặc đã là thành viên nhận 409; chấp nhận thành công ghi sự kiện `member.join`.
- [x] **AC6** Với melaio-one trỏ vào server, các lệnh team (danh sách team, thành viên, xoay khoá, Confirm) chạy được mà không cần sửa client.
- [x] **AC7** `GET /api/vault/teams/{id}/pending` (API-VAULT-TEAM-PENDING), chỉ cho admin hoặc owner (khác thì 403 `"you don't have access to that team"`), trả `{teamId, keyVersion, autoConfirm, keyed, pending:[{userId, name, email, role, joinedAt, publicKey, fingerprint, signingKey}], noKeyring:[{userId, name, email, role, joinedAt}]}`. `pending` là thành viên có keyring nhưng chưa có wrap ở `keyVersion` hiện tại; `noKeyring` là thành viên chưa có keyring; `keyed` là `true` khi có ít nhất một thành viên giữ wrap ở `keyVersion` hiện tại; fingerprint là 26 ký tự base32 đầu của `sha256(publicKey)` (128 bit, P114 M2).
- [x] **AC8** Confirm là `PUT /api/vault/keys` (API-VAULT-KEYS-WRAP) với `{ownerKind:"team", ownerId, userId, keyVersion, wrappedKey, signature?, mac?}` (`signature` là chữ ký Ed25519 của admin, US-SH1.4.2 AC9; server lưu và trả, không kiểm), gọi bằng phiên app hoặc extension đã duyệt và không phải web, khi người được Confirm đã có keyring và không có `deviceId`. Người gọi phải là admin hoặc owner. Admin chưa giữ wrap ở version đó chỉ được công bố key đầu tiên của team; khi team đã có key thì nhận 409 `"this team's vault already has a key: ask an admin who holds it to share it with you"`.
- [x] **AC9** `PATCH /api/vault/teams/{id}` (API-VAULT-TEAM-AUTOCONFIRM), chỉ owner, nhận `{autoConfirm: boolean}` và trả `{id, autoConfirm}`; không phải owner nhận 403, body sai nhận 400 `"autoConfirm is true or false"`. Server không bao giờ tự Confirm: cờ này chỉ để client của admin đọc.
- [x] **AC10** `GET /api/vault/events?since=<id>` (API-VAULT-EVENTS) trả `{events:[{id, teamId, kind, userId, at}], cursor, more}`, với `kind` là `member.join` hoặc `member.keyring`, chỉ của các team mà người gọi là admin hoặc owner, mỗi trang 200. `since` không phải số nhận 400 `"since is an event id"`.
- [x] **AC11** (từ US-SH1.1.1 AC10; kiểm ở máy, Decision 2026-12-11) `.github/workflows/release.yml` chạy khi push tag `v*`: build image `linux/amd64` và `linux/arm64`, đẩy `ghcr.io/melaio/vault-server:<version>` và `:latest`, ký bằng cosign (keyless) và kèm SBOM; release chỉ chạy khi `govulncheck`, bộ contract test và mục `CHANGELOG.md` của version đều qua. Ở máy: workflow đọc được và có đủ các bước đó; `govulncheck` sạch; contract `-race` qua; cổng CHANGELOG từ chối tag không có mục và nhận tag có mục; `docker buildx` build được image cho cả hai nền tảng, kèm SBOM và provenance. Cosign và đẩy lên ghcr.io chỉ kiểm được ở lần push tag đầu trên GitHub.

## Implementation notes

- Giao thức gốc: `../melaio-web/src/lib/teams.ts`, `src/app/api/teams`, và trong `src/lib/vault.ts` các hàm `pendingMembersFor`, `eventsFor`, `putMemberKey`, cùng route `src/app/api/vault/teams/[id]` và `src/app/api/vault/events`. Thứ hạng role: member 1, admin 2, owner 3.
- Phía client: extension `src/lib/members.ts` và `src/lib/api.ts` (`pendingMembers`, `putKey`), melaio-one `internal/vault/members.go`.
- Không có organizations/departments: các cột `organization_id`, `department_id` và `parent_team_id` bỏ trống.
- P114: làm sau US-P114.4.1 (../melaio-vault-extension), để Confirm, xoay khoá và danh sách thành viên có `signature`, `signingKey`, `endorsement` ngay từ đầu. Migration thêm cột `endorsement` cho `team_member`. Member ghim khoá ký của admin và kiểm chữ ký ở client (US-P114.3.2).

## Required tests

- Contract test cho vòng đời team: tạo → mời → chấp nhận (có sự kiện `member.join`) → thành viên tạo keyring (có sự kiện `member.keyring`, hiện trong `pending`) → admin Confirm (rời khỏi `pending`) → đổi role → xoá thành viên (`team.key_version` tăng) → xoá team.
- Contract test: admin thứ hai công bố key thứ hai cho team đã có key (409); bật/tắt `autoConfirm` bởi admin (403) và owner (200).
- (P114) Contract test: Confirm có `signature` thì API-VAULT-KEYS-LIST của member trả lại đúng chữ ký; pending có fingerprint 26 ký tự và `signingKey`; nâng lên admin kèm `endorsement` rồi đọc lại trong API-TEAM-MEMBERS; hạ xuống member thì `endorsement` thành `null`.

## Decisions

- 2026-12-10: AC5 làm luôn phần email trong story này (người dùng: SMTP đang dùng Gmail). Cấu hình bằng `SMTP_URL` và `SMTP_FROM`, hai biến README và `.env.example` đã ghi từ trước, không chép `SMTP_HOST`/`SMTP_*` của melaio-web. Mật khẩu chỉ gửi qua TLS. Gửi mail lỗi thì lời mời vẫn được tạo, trả `mailed: false`, giống melaio.com.
- 2026-12-11: AC11 đổi sang kiểm ở máy (người dùng: "đổi AC, tương tác local thôi"). Lý do: repo chưa có commit hay remote GitHub, nên không push được tag `v*` thật. Cosign keyless và việc đẩy lên ghcr.io chỉ chứng minh được ở lần release đầu trên GitHub.
