---
id: US-SH1.4.1
title: Đồng bộ mục vault, thùng rác và dọn rác
fr: FR-SH1.4
persona: USER
priority: M
status: done
after: [US-SH1.3.1]
touches: [internal/vault, internal/store, internal/web, cmd/vault-server, test/contract, docs/api, CHANGELOG.md]
---
# US-SH1.4.1 — Đồng bộ mục vault, thùng rác và dọn rác

## User story

Là người dùng, tôi muốn các thiết bị đồng bộ mục vault personal và team qua server của mình, có phát hiện xung đột, để không mất dữ liệu.

## Acceptance criteria

- [x] **AC1** `GET /api/vault?scope&teamId&since` (API-VAULT-CHANGES) trả các mục, kể cả tombstone, có `(updated_at, id)` lớn hơn cursor `<ms>|<id>`, sắp tăng dần, mỗi trang 200. `nextCursor` chỉ có khi còn trang sau. Cursor sai nhận 400 `"that cursor isn't valid"`.
- [x] **AC2** `PUT /api/vault/entries/{id}` (API-VAULT-ENTRY-PUT) tạo mục với `If-None-Match: *` (version 1) và cập nhật với `If-Match: <version>` (version+1), trả 200 `{id, version, updatedAt}`. Các lỗi có đúng mã và câu như bản gốc:
  - id không khớp `^[A-Za-z0-9_-]{8,64}$`: 400.
  - `kind: folder` có meta khác `{}`: 400 `"a folder's meta must be empty"`.
  - kind khác thiếu `meta.name` hoặc tên dài quá 120 ký tự: 400.
  - `meta.url` có scheme mà không phải http(s): 400.
  - lớn hơn 1.000.000 byte: 413 `"that entry is too large"`.
  - mục thuộc vault khác: 403 `"that entry belongs to another vault"`.
  - mục đã xoá: 409 `"that entry was deleted"` kèm `current`.
  - lệch version: 409 `"someone else changed this entry"` kèm `current`. Riêng lần gửi lại giống hệt thì trả 200.
  - `If-Match` cho mục chưa có: 409 `"this entry doesn't exist yet"`.
- [x] **AC3** `DELETE /api/vault/entries/{id}` (API-VAULT-ENTRY-DELETE) xoá mềm: version+1, gọi lại thì vẫn trả `{ok:true}`; mục không có thì 404 `"that entry doesn't exist"`. Thêm `?purge=1` thì xoá hẳn, nhưng chỉ với mục đang trong thùng rác; nếu không thì nhận 409 `"that entry isn't in the trash"`.
- [x] **AC4** `POST /api/vault/entries/{id}/restore` (API-VAULT-ENTRY-RESTORE) trả lại mục kèm ciphertext, version+1. Mục chưa xoá nhận 409 `"that entry isn't in the trash"`; mục đã xoá từ 30 ngày trở lên nhận 404 `"that entry was purged"`. Restore và purge ghi audit `entry.restore` / `entry.purge`.
- [x] **AC5** `GET /api/vault/trash?before=` (API-VAULT-TRASH) trả `{entries:[{id, kind, meta, version, keyVersion, deletedAt}], nextCursor}` sắp giảm dần, không bao giờ có ciphertext. `version` và `keyVersion` để client mở meta đã mã hoá (P108): meta được niêm phong ở `version - 1`, vì lần xoá đã tăng version.
- [x] **AC6** Scope: mặc định là `personal`; `team` mà thiếu `teamId` nhận 400 `"teamId is required for a team vault"`; `org` nhận 400 `"organizations aren't supported on this server"`; giá trị khác nhận 400 `"scope is personal, team or org"`. Không phải thành viên team nhận 403 `"you don't have access to that team"`. Thành viên role `member` ghi vào nhận 403 `{error, code:"forbidden"}`.
- [x] **AC7** Mỗi tài khoản được 60 request mỗi phút, quá thì nhận 429. Body lớn hơn 1.200.000 byte nhận 413; không phải JSON nhận 400.
- [x] **AC8** Một job chạy mỗi giờ, xoá hẳn tombstone quá 30 ngày và team đã xoá mềm.
- [x] **AC9** (từ US-SH1.3.2 AC7) Thiết bị đang chờ gọi các route mục vault (API-VAULT-CHANGES, API-VAULT-ENTRY-PUT, API-VAULT-ENTRY-DELETE, API-VAULT-ENTRY-RESTORE, API-VAULT-TRASH) thì nhận 403 `"this browser isn't paired yet — unlock the Melaio app to approve it"`. Guard có sẵn từ US-SH1.3.2: `(*pair.Caller).RequirePaired` trả `pair.ErrNotPaired`.

## Implementation notes

- Giao thức gốc: `../melaio-web/src/lib/vault.ts` (`changesFor`, `putEntry`, `deleteEntry`, `restoreEntry`, `trashFor`) và `src/lib/vault-row.ts`.
- `id` của mục là duy nhất trên toàn server, không theo từng owner.
- Bản gốc kiểm quyền qua dòng `vault` của scope và authz (viewer/editor/manager, resource grant). Server này chỉ theo role team: member đọc; admin/owner ghi, xoá, khôi phục, purge (P102). Dòng `vault` vẫn được tạo lần đầu scope được dùng.
- Folder (P102) là mục `kind: folder`, tên nằm trong ciphertext. Passkey (P103/P104) là mục `kind: passkey`, không có kiểm tra riêng ngoài `name`. Chia sẻ sang team là client tạo mục mới bằng `If-None-Match: *`, không có route riêng.
- Mỗi thao tác ghi đều có audit `entry.*`.

## Required tests

- Contract test cho từng dòng lỗi ở AC2, phân trang có hai mục cùng mili-giây, và xung đột giữa hai client.
