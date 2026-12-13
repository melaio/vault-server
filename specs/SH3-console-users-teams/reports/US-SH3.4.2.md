# Báo cáo US-SH3.4.2 — Admin server xem team, gỡ thành viên, thu hồi lời mời

Trạng thái: `review`. Đã tick AC1–AC5.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | API-ADMIN-TEAMS (`internal/teams/admin.go` `AdminTeams`): `id`, `name`, `owner`, `members`, `pending`, `invites`, `keyVersion`, `createdAt`, lọc `q` theo tên team hoặc email; không có trường khoá hay wrap. Contract `TestAdminTeams` (lọc theo tên và email thành viên, body không có `wrappedKey`/`publicKey`/`ciphertext`/`signingKey`) PASS SQLite + Postgres. |
| AC2 | API-ADMIN-TEAM (thành viên có `status` confirmed/pending/noKeyring, lời mời còn hạn), API-ADMIN-TEAM-MEMBER-REMOVE (owner → 409 `transfer ownership before removing the owner`), API-ADMIN-TEAM-INVITE-REVOKE. `TestAdminTeams` PASS. |
| AC3 | Gỡ xoá wrap của người đó và browser của họ (`drop`), tăng `key_version`, ghi `team_audit` `member.remove` với actor là admin server. `TestAdminTeams` (keyVersion +1, người bị gỡ không thấy team, 1 dòng audit) PASS. |
| AC4 | `web/src/adminteams.tsx` SCR-ADMIN-TEAMS: danh sách, chi tiết, Remove (không cho owner) và Revoke có xác nhận; câu Remove nói "the team's admins will be asked to rotate the key". `web/test/adminteams.test.tsx` (6 test) PASS. |
| AC5 | User không phải admin gọi 4 route → 403; không có route admin nào thêm người hay Confirm; màn không có nút Add/Invite/Confirm. `TestAdminTeams` (owner team không phải admin server → 403 cả 4 route), `adminteams.test.tsx` › *no way to add or confirm* PASS. |

## Lệnh test và kết quả (2026-12-12)

| Lệnh | Kết quả |
|---|---|
| `go test ./internal/... -count=1`; `go test -race ./internal/teams ./internal/web` | PASS |
| `go test ./test/contract` (SQLite) và trên Postgres 17 (container tạm) | ok; `TestAdminTeams/sqlite`, `TestAdminTeams/postgres` PASS |
| `cd web && pnpm test` | 69 test PASS |

## Outside touches

- `internal/teams/invites.go`: tách `openInvites` để dùng chung.
- `docs/api/API-ADMIN-TEAMS.md`, `API-ADMIN-TEAM.md`, `API-ADMIN-TEAM-MEMBER-REMOVE.md`, `API-ADMIN-TEAM-INVITE-REVOKE.md`.
