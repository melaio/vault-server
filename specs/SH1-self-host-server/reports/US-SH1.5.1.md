# Báo cáo US-SH1.5.1 — Team, thành viên, lời mời và Confirm

Trạng thái: `review`. Đã tick AC1–AC11 (AC11 kiểm ở máy, Decision 2026-12-11).

Bộ contract: `test/contract/teams_test.go`. `TestTeamLifecycle` chạy trên self-host trong tiến trình (SQLite, Postgres) và trên melaio-web dev (`BASE_URL`, `CONTRACT_UPSTREAM=1`, `SESSION_TOKEN`, `UPSTREAM_DATABASE_URL` để đánh dấu email đã xác minh cho các tài khoản phụ tạo bằng better-auth). Cùng một test cho cùng kết quả trên hai server.

## Bằng chứng theo AC

| AC | Bằng chứng | Còn thiếu |
|---|---|---|
| AC1 | `TestTeamLifecycle`: tên 1 ký tự nhận 400 `a team needs a name of at least 2 characters`. Tạo trả 201 với tên đã gọn khoảng trắng, `role: owner`, `members: 1`. Team mới có trong GET /api/teams (mảng trần) với `keyVersion`, `autoConfirm: false`, `role: owner`. | không |
| AC2 | Đổi tên trả `{id, name}`. Admin xoá team nhận 403. Owner xoá team nhận `{ok:true}`, và team biến khỏi danh sách (xoá mềm: `deleted_at`, `internal/teams/manage.go`). | không |
| AC3 | Danh sách thành viên là mảng trần, có `signingKey` (lấy từ keyring) và `endorsement` (`null` trước khi nâng role). `endorsement` 3 byte nhận 400 `that endorsement isn't valid`. Admin đổi role nhận 403. Nâng lên admin kèm `endorsement` 64 byte thì đọc lại đúng giá trị; hạ xuống member thì về `null`. Owner cuối cùng tự hạ role nhận 409 `a team keeps at least one owner`. | không |
| AC4 | Admin xoá admin nhận 403 `you can't remove someone at your level`. Xoá member thì `keyVersion` +1, số thành viên giảm, member biến khỏi danh sách, và (self-host) không còn dòng `vault_member_key` của người đó. Owner cuối cùng rời đi nhận 409 `make someone else owner before you leave`. `TestTeamRemoveDevicesAndEventPages` PASS (sqlite, postgres): sau khi xoá member, browser của member không còn wrap team (`vault_device_key`), browser của owner vẫn giữ 1. | không |
| AC5 | Mời với role owner nhận 400. Lời mời trả 201 `{id, email, role, expiresAt, link, mailed}`. Lời mời có trong `GET /api/teams/invites` của người được mời và trong danh sách lời mời đang mở của team. Sai email nhận 403, dùng lại nhận 409, có sự kiện `member.join`. `TestTeamInviteRefusals` (chỉ self-host): hết hạn nhận 410, đã là thành viên nhận 409. Email qua `SMTP_URL` (Decision 2026-12-10, Gmail): `TestTeamInviteMail` PASS (sqlite, postgres): có SMTP thì `mailed: true`, mail từ `SMTP_FROM` tới đúng người, tiêu đề có dấu giải mã đúng, phần text và HTML có link; SMTP sập thì vẫn 201, `mailed: false`, có link. Unit `internal/mailer` (STARTTLS, smtps, không gửi mật khẩu khi không có TLS, sai mật khẩu, không user, chèn header) và `internal/config` (`TestSMTPURL`, `TestSMTPRefused`: lỗi không lộ mật khẩu) PASS. | không |
| AC6 | Melaio-one so fingerprint đủ 26 ký tự (`codeAgrees`, `internal/vault/members.go`). Test live `melaio-one/internal/core/selfhost_teams_live_test.go` (`TestSelfHostTeamsLive`) đã viết: `core` (CreateTeam, Teams, InviteTeamMember, TeamMembers, RemoveTeamMember, DeleteTeam) và `vault.Cloud` (Members, PendingMembers + `KeyCode`, PutKey Confirm, SetTeamAutoConfirm, Rotate, Keys + `UnwrapKey`). 2026-12-11: chạy với self-host build từ code hiện tại (SQLite tạm, cổng 8093, admin qua `/setup`): `MELAIO_SELFHOST_URL=http://localhost:8093 MELAIO_SELFHOST_TOKEN=… go test -count=1 -run TestSelfHostTeamsLive -v ./internal/core` → `--- PASS: TestSelfHostTeamsLive`. Không sửa dòng nào của client. | không |
| AC7 | Member gọi pending nhận 403 `you don't have access to that team`. Trước khi có keyring: member nằm trong `noKeyring`, không có trong `pending`, `keyed: false`. Sau keyring: member nằm trong `pending` với `publicKey`, fingerprint 26 ký tự base32 của sha256, `signingKey`, `email`, `role`. Sau Confirm: `keyed: true`, member rời khỏi `pending`. | không |
| AC8 | Owner công bố key đầu tiên rồi Confirm member kèm `signature` 64 byte và `mac` 32 byte. KEYS-LIST của member trả lại đúng hai giá trị. Admin thứ hai chưa giữ wrap mà công bố key nhận 409 `this team's vault already has a key: ask an admin who holds it to share it with you`. | không |
| AC9 | Admin bật cờ nhận 403. Body `"yes"` nhận 400 `autoConfirm is true or false`. Owner bật cờ thì nhận `{id, autoConfirm: true}`, và pending trả `autoConfirm: true`. | không |
| AC10 | Có sự kiện `member.join` sau khi chấp nhận, `member.keyring` sau khi tạo keyring. Đọc theo `cursor`/`more`. `since=abc` nhận 400 `since is an event id`. `TestTeamRemoveDevicesAndEventPages` PASS (sqlite, postgres): 201 sự kiện sau `cursor` cho trang đầu 200 mục, `more: true`, cursor tăng; trang sau 1 mục, `more: false`. | không |
| AC11 | Workflow `.github/workflows/release.yml` có sẵn từ US-SH1.1.1 (amd64+arm64, `:<version>` và `:latest`, SBOM, provenance, cosign keyless; chặn khi `govulncheck`, contract hoặc mục CHANGELOG không qua). US-SH2.3.1 còn `todo`, không ai sửa file này cùng lúc. Ở máy (2026-12-10): `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` → *No vulnerabilities found*; `go test -race -count=1 ./test/contract` (SQLite) → `ok`. 2026-12-11, kiểm ở máy theo AC11 mới: `ruby -ryaml` đọc được workflow, có job `check` và `image`, các bước checkout, setup-qemu, setup-buildx, login, metadata, build-push (sbom, provenance), cosign-installer, sign. Cổng CHANGELOG (đúng đoạn shell của workflow): `v0.1.0` với CHANGELOG hiện tại báo *has no '## [0.1.0]' section*, exit 1; với bản sao có `## [0.1.0]` thì `ok`, exit 0. `docker builder prune -f` (người dùng đồng ý), rồi `docker buildx build --builder <docker-container tạm> --platform linux/amd64,linux/arm64 --build-arg VERSION=0.1.0 --sbom=true --provenance=mode=max --output type=oci,…` thành công: index có image `linux/amd64` và `linux/arm64`, mỗi image có attestation `https://spdx.dev/Document` và `https://slsa.dev/provenance/v1`. Builder tạm và file OCI đã xoá. | Cosign keyless và việc đẩy lên ghcr.io: chỉ kiểm được ở lần push tag đầu trên GitHub (ngoài AC11 mới). |

## Lệnh test và kết quả (2026-12-10)

| Lệnh | Kết quả |
|---|---|
| `go vet ./test/contract`, `gofmt -l internal test` | sạch |
| `TEST_DATABASE_URL=… go test -count=1 -p 1 -v ./test/contract -run 'TestTeam\|TestP114'` (SQLite + Postgres 16 tạm) | `TestTeamLifecycle`, `TestTeamInviteRefusals` và 4 test P114 PASS trên `sqlite` và `postgres` |
| `go test -count=1 -p 1 ./internal/... ./test/contract` (SQLite) | mọi package `ok` |
| `BASE_URL=http://localhost:3999 CONTRACT_UPSTREAM=1 SESSION_TOKEN=… UPSTREAM_DATABASE_URL=… go test -count=1 -v ./test/contract -run 'TestTeam\|TestP114'` (melaio-web `next dev` trên Postgres tạm) | `TestTeamLifecycle/remote` PASS; `TestTeamInviteRefusals` SKIP (khác giao thức gốc, cố ý) |
| `go vet ./...`; `go test -count=1 ./internal/config ./internal/mailer/... ./internal/web ./internal/teams` | sạch; `ok` |
| `TEST_DATABASE_URL=… go test -count=1 -p 1 -v ./test/contract -run 'TestTeam\|TestP114'` (lần 2, sau SMTP) | 8 test PASS trên `sqlite` và `postgres`, gồm `TestTeamInviteMail`, `TestTeamRemoveDevicesAndEventPages` |
| `go test -count=1 -p 1 ./...` (SQLite); `TEST_DATABASE_URL=… go test -p 1 ./internal/store ./test/contract` | mọi package `ok` |
| melaio-web dev, lần 2 | `TestTeamLifecycle/remote`, `TestP114RotateAuth/remote` PASS; `TestTeamInviteMail`, `TestTeamRemoveDevicesAndEventPages` SKIP (cần cấu hình hoặc DB của self-host) |

## Khác melaio.com (cố ý)

- Route tạo lời mời đăng ký là `POST /api/teams/{id}/{action}` để tránh trùng với `POST /api/teams/invites/{token}` trong Go ServeMux. Handler chỉ nhận `invites`, còn lại trả 404. Client không phải sửa gì.
- Chấp nhận lời mời khi đã là thành viên nhận 409 `you're already in that team` (theo AC5); melaio-web bỏ qua mà không báo lỗi.
- Slug chỉ giữ chữ ASCII.

## Ghi chú cho người duyệt

- `internal/teams` không import `pair` hay `vault` (tránh import vòng). Fingerprint 26 ký tự được chép lại và có test vector P114 (`internal/teams/confirm_test.go`).
- Server chỉ kiểm định dạng của `signingKey`, `endorsement`, `signature`, `mac`; không kiểm chữ ký.
