# Báo cáo US-SH1.4.1 — Đồng bộ mục vault, thùng rác và dọn rác

Trạng thái: `doing`. Đã tick AC1; AC2–AC9 đang được chứng minh lại từng cái trên repo.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | Contract `TestVaultChanges` (SQLite, Postgres). Kiểm: thứ tự tăng dần theo `(updated_at, id)`; tombstone có `deleted:true`, không có `ciphertext`, có version+1; `since=<ms>|<id>` chỉ trả mục sau cursor. Có 202 mục cùng một mili-giây: trang đầu 200 mục, `nextCursor` = `<ms>|page-0199`; trang sau đúng 2 mục `page-0200`, `page-0201`, `nextCursor:null`. Các cursor `abc`, `123`, `|id`, `x|id`, `123|` nhận 400 `that cursor isn't valid`. Unit `TestDecodeCursor`. Chạy lại trên repo (2026-12-10): `go test -count=1 -v -run TestVaultChanges ./test/contract` → `--- PASS: TestVaultChanges/sqlite`, `--- PASS: TestVaultChanges/postgres` (Postgres 17 tạm trong Docker, cùng lệnh với `TEST_DATABASE_URL`); `go test -run TestDecodeCursor ./internal/vault` → PASS. |
| AC2 | Contract `TestVaultEntryPut`, mỗi dòng lỗi một check. Tạo với `If-None-Match: *` cho v1, `If-Match: 1` cho v2, gửi lại giống hệt cho 200 v2. Các lỗi đều đúng mã và câu: id sai (`short`, 65 ký tự, có dấu chấm) 400; folder có meta 400 `a folder's meta must be empty`; thiếu tên, tên trắng, tên 121 ký tự 400; url `javascript://`, `ftp://` 400 (host trần vẫn qua); ciphertext 1.000.000 ký tự 413 `that entry is too large`; mục thuộc vault team 403; mục đã xoá 409 kèm `current` là tombstone; lệch version 409 kèm `current` v2; `If-Match` cho id chưa có 409 `current:null`. Thêm meta niêm phong P108 (`that sealed meta isn't valid`, `that folder isn't in this vault`). Audit `entry.create`/`entry.update` (lần gửi lại không ghi). Required test "xung đột hai client": `TestVaultConflictTwoClients`, hai phiên A và B. Unit `TestParseBody`, `TestCheckMeta`. |
| AC3 | `TestVaultTrash`: DELETE hai lần đều `{ok:true}`, version thành 2 và chỉ có một dòng audit `entry.delete`. Mục không có: 404 `that entry doesn't exist`. `?purge=1` với mục còn sống: 409 `that entry isn't in the trash`. Với mục trong thùng rác: `{ok:true}`, sau đó mục biến mất khỏi changes; purge lần nữa thì 404. |
| AC4 | `TestVaultTrash`: restore trả mục có `ciphertext`, `version` 3 và `deleted:false`. Mục chưa xoá: 409 `that entry isn't in the trash`. Mục có `deleted_at` cách đây 30 ngày + 1 phút: 404 `that entry was purged`. Mỗi việc có đúng một dòng `vault_audit` `entry.restore` và `entry.purge` (actor = owner = tài khoản). |
| AC5 | `TestVaultTrash`: body không có chữ `ciphertext`, có `"nextCursor":null`. Sắp giảm dần (`trash-0003` trước `trash-0001`). Mỗi mục có `{id, kind, meta, version:2, keyVersion:1, deletedAt}`. `before=<ms>|trash-0003` chỉ còn `trash-0001`. `before=nope` nhận 400. Mục quá 30 ngày không còn trong danh sách. |
| AC6 | `TestVaultScope`: `scope=team` (thiếu hoặc rỗng `teamId`) 400; `scope=vault` và `scope=` 400 `scope is personal, team or org`; `scope=org` 400 `organizations aren't supported on this server` (`selfHostOnly`). Team lạ, `teamId` không phải UUID, team đã xoá mềm: 403 `you don't have access to that team`. Role `member` đọc được, và dòng `vault` của team được tạo với `key_version` của team. Member gửi PUT, DELETE, restore đều nhận 403 `{error:"you don't have access to that", code:"forbidden"}`. Đổi role thành `owner` thì ghi được. Unit `TestOwnerFrom`. |
| AC7 | `TestVaultLimits`: body 1.200.001 byte nhận 413 `that request is too large`; body không phải JSON nhận 400 `that request isn't JSON`; 60 request trong một phút đều qua, request thứ 61 nhận 429 `too many requests` kèm `Retry-After`. Unit `TestLimiter`: giới hạn theo từng tài khoản và hết chặn ở cửa sổ sau. |
| AC8 | Unit `TestPurgeExpired` (SQLite, Postgres): xoá tombstone 30 ngày + 1 phút; giữ mục xoá 29 ngày và mục còn sống. Team xoá mềm 31 ngày bị xoá cùng member, entry, member key, audit và dòng `vault`; team xoá 29 ngày vẫn giữ. `TestRunPurge`: job chạy ngay khi bắt đầu, chạy lại theo chu kỳ, và dừng khi context huỷ. `cmd/vault-server/main.go` chạy `vault.RunPurge(…, vault.PurgeEvery = 1h, …)` cùng server và dừng nó trước khi đóng store. Test `cmd/vault-server` vẫn qua. |
| AC9 | `TestVaultPendingBrowser`: browser đang chờ (tài khoản chưa có keyring) gọi cả 5 route đều nhận 403 `this browser isn't paired yet — unlock the Melaio app to approve it`. Không có auth thì 401 `sign in first`. Dùng `(*pair.Caller).RequirePaired` có sẵn. |

## Lệnh test và kết quả (2026-12-09)

Tôi chạy trên một bản sao của repo ở `/tmp/vs-sync`, có đúng nội dung các edit. Postgres 17 chạy trong Docker tạm (cổng 55434) và đã dừng sau khi chạy.

| Lệnh | Kết quả |
|---|---|
| `gofmt -l internal cmd test`; `go vet ./... && go vet -tags dev ./internal/web` | sạch |
| `TEST_DATABASE_URL=postgres://…:55434/vault go test -race -p 1 -count=1 -v ./internal/vault ./internal/web ./internal/pair ./cmd/... ./test/contract` | 5 package ok; 77 test top-level PASS, 0 FAIL, 0 SKIP |
| như trên, riêng story | `TestVaultEntryPut`, `TestVaultConflictTwoClients`, `TestVaultChanges`, `TestVaultTrash`, `TestVaultScope` (kể cả `/org`), `TestVaultLimits`, `TestVaultPendingBrowser`, `TestPurgeExpired`: PASS trên cả `sqlite` lẫn `postgres`; `TestDecodeCursor`, `TestOwnerFrom`, `TestParseBody`, `TestCheckMeta`, `TestLimiter`, `TestRunPurge` PASS |
| `go test -count=1 -tags dev ./internal/web` | ok |

Required tests: contract cho từng dòng lỗi ở AC2 (`TestVaultEntryPut`), phân trang có hai mục cùng mili-giây (`TestVaultChanges`), xung đột giữa hai client (`TestVaultConflictTwoClients`). Tất cả PASS trên SQLite và Postgres.

## Outside touches

- `internal/web`: thêm `vault.go` (handler của 5 route, guard browser đang chờ, limiter, body tối đa 1.200.000 byte), và đăng ký route cùng `API-…` trong `server.go`. Lý do: AC1–AC7 và AC9 là endpoint HTTP.
- `cmd/vault-server/main.go`: chạy job dọn rác mỗi giờ cùng server (AC8).
- `test/contract/vault_test.go`: contract test của story.
- `docs/api`: `API-VAULT-CHANGES.md`, `API-VAULT-ENTRY-PUT.md`, `API-VAULT-ENTRY-DELETE.md`, `API-VAULT-ENTRY-RESTORE.md`, `API-VAULT-TRASH.md`, theo AGENTS.md.
- `CHANGELOG.md`: thêm một mục Added.
- Không đổi schema hay migration. `internal/store` có trong `touches` nhưng story này không sửa nó.

## Ghi chú cho người duyệt

- **Khác bản gốc:**
  - Passkey chỉ được kiểm `name`, theo Implementation notes của story. Bản gốc (P104) còn đòi `rpId` và `credentialId` trong meta không niêm phong.
  - Hai client cùng tạo một id: client sau nhận 409 `someone else changed this entry`. Bản gốc trả 500 vì lỗi khoá chính.
  - Cập nhật dùng `WHERE version = ?`, nên ghi đồng thời không đè lên nhau.
  - 429 có `Retry-After` (`selfHostOnly`). `scope=org` nhận 400.
- Quyền theo role team, đúng Decision 2026-12-02: member đọc; admin/owner ghi, xoá, khôi phục, purge. Câu và `code` của 403 khi member ghi giống `forbidden()` của authz bản gốc.
- Job dọn team đã xoá mềm sau 30 ngày, giống `purgeDeletedTeams` của bản gốc. Ngoài ra nó xoá thêm `vault_device_key` và dòng `vault` của team, để không còn dòng mồ côi.
- Cursor có ms quá năm 9999 hoặc trước năm 1 được kẹp vào khoảng đó, vì SQLite so thời gian dạng text.
- Meta niêm phong (P108, `v:2`) được kiểm như bản gốc, kể cả `folderId`. Story không ghi riêng phần này, nhưng thiếu nó thì web vault đang gửi meta niêm phong sẽ bị từ chối.

## Còn lại

- AC2–AC9: có code và test, chưa tick; chứng minh lại từng cái trên repo.
