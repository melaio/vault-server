# Báo cáo US-SH3.4.1 — Màn Teams

Trạng thái: `review`. Đã tick AC1–AC5 theo bản AC đã sửa ngày 2026-12-12 (Decisions: Confirm, khoá đầu tiên, Rotate, nâng quyền làm trong extension hoặc Melaio One vì cần signing key P114). E2E hai người dùng PASS ngày 2026-12-13, trừ bước Confirm và "người kia thấy mục team" (làm trong app theo Decisions).

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | `web/src/teams.tsx` SCR-TEAMS-LIST: team của tôi với vai trò, số thành viên, số chờ Confirm; New team (API-TEAM-CREATE) rồi nhắc tạo khoá trong app; lời mời của tôi ở đầu với Accept (theo id); link mời trong email (`/{locale}/account/teams/invite?token=`) mở màn này. `web/test/teamsscreen.test.tsx` › AC1 (2 test), *states, the key notice…* (route của link mời) PASS; contract `TestTeamsFromTheConsole` (device token tạo/liệt kê/đổi tên; Accept theo id, người khác 403, lần hai 409) PASS SQLite + Postgres. |
| AC2 | SCR-TEAMS-DETAIL tab Members/Invites/Settings; owner hạ admin về member, admin/owner gỡ người thấp hơn, mời theo email + vai trò, thu hồi (API-TEAM-INVITE-REVOKE mới); member chỉ xem. `teamsscreen.test.tsx` › *a team for its owner* (3 test), *a plain member only looks* PASS; contract `TestTeamsFromTheConsole` (member thu hồi → 403, owner → 200, lần hai 404) PASS. |
| AC3 | Người chờ hiện fingerprint 26 ký tự nhóm 4 và lời dẫn Confirm trong app; không có nút Confirm. `teamsscreen.test.tsx` › *members with their state; a waiting one shows the fingerprint…* PASS. |
| AC4 | Settings của owner: đổi tên, auto-confirm (`switchTeamAuto`, có cảnh báo), xoá khi gõ đúng tên; lời nhắc xoay khoá (key version > 1 mà chưa ai giữ khoá) hoặc tạo khoá đầu tiên. `teamsscreen.test.tsx` › *AC4: settings…*, `keyNotice`, `deleteAllowed` PASS. |
| AC5 | Lỗi server hiện đúng câu; `TeamsClient` (qua `ConsoleHttp`) chỉ gửi `name`, `email`, `role`, `autoConfirm`, không gọi `/api/vault/keys|rotate|keyring|entries`, luôn `credentials: 'omit'`. `teamsscreen.test.tsx` › *AC5 — the client sends no key, wrap or item* (bắt 14 request) PASS; test bảo vệ P108 (`metaenc-vault.test.tsx`: chỉ `api.ts` gọi `fetch`/`PUT`) PASS. |

## Lệnh test và kết quả (2026-12-12)

| Lệnh | Kết quả |
|---|---|
| `go test ./test/contract` (SQLite) và trên Postgres 17 (container tạm) | ok; `TestTeamsFromTheConsole` PASS cả hai; `TestTeamLifecycle`, `TestTeamInviteRefusals` vẫn PASS |
| `cd web && pnpm typecheck && pnpm test && pnpm build` | sạch; 69 test PASS; build OK |

| `cd web && pnpm e2e` (2026-12-13) | `web/e2e/teams.spec.ts` › *create, invite, accept, see the member waiting, remove and the rotation notice* PASS: owner tạo Ops (lời nhắc tạo khoá đầu tiên), mời B ở tab Invites; B mở console của mình, Accept, thấy Ops vai trò Member; owner thấy B "No vault yet", Remove (hỏi xác nhận), hàng biến mất, hiện lời nhắc xoay khoá. |

Không có trong e2e: owner Confirm và B thấy mục của team, vì Confirm cần signing key và làm trong extension hoặc Melaio One (Decisions).

## Outside touches

- `internal/web/teams.go` `requireAccount`: 12 route `/api/teams*` nhận device token của browser đã duyệt (browser đang chờ → 403).
- `internal/teams/invites.go`: Accept nhận id lời mời; `internal/teams/admin.go`: `RevokeInvite` cho admin/owner team.
- `docs/api/API-TEAM-INVITE-REVOKE.md` mới; các doc `API-TEAM-*` ghi device token và màn console.
- `spec.md`, US-SH3.4.1: 2 quyết định mới, AC1–AC4 sửa theo.
