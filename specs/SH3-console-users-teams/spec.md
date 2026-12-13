---
id: SH3
title: Console quản trị, quản lý user, đăng ký chờ duyệt và quản lý team
status: approved
---
# SH3 — Console quản trị, quản lý user, đăng ký chờ duyệt và quản lý team

SH1 và SH2 cho server chạy đủ giao thức, nhưng phần người vận hành nhìn thấy còn thô: trang admin là HTML trơn do Go render (`internal/web/pages.go`), quản lý team chỉ có API, và muốn cho người lạ tự đăng ký thì chỉ có `OPEN_SIGNUP=true` (vào thẳng, không ai duyệt). Spec này đưa một console React thống nhất vào `web/` (sidebar Vault, Teams, Admin), cho admin quản lý user (mời, khoá, đổi quyền, duyệt đăng ký), thêm chế độ đăng ký chờ duyệt `SIGNUP_MODE=approve`, cho owner/admin của team quản lý team trên giao diện, và cho admin server xem mọi team, gỡ thành viên, thu hồi lời mời. Server vẫn không đọc được dữ liệu vault: những việc cần khoá (Confirm thành viên, xoay khoá) vẫn làm ở client bằng keyring.

**Done when:** với `SIGNUP_MODE=approve`, một người tự đăng ký, không đăng nhập được tới khi admin bấm Approve trong Admin › Users, rồi đăng nhập và mở vault được; owner tạo team, mời một user, user nhận lời mời và được Confirm, tất cả trên console; admin server gỡ được thành viên đó ở Admin › Teams; trang sign-in, setup, connect và console dùng chung một bộ style, và e2e của các luồng này qua trên SQLite lẫn Postgres.

## Functional requirements

### FR-SH3.1 Console và giao diện chung

- [US-SH3.1.1](US-SH3.1.1-console-shell.md) (M)

### FR-SH3.2 Quản lý user

- [US-SH3.2.1](US-SH3.2.1-admin-users-api.md) (M)
- [US-SH3.2.2](US-SH3.2.2-admin-users-screen.md) (M)

### FR-SH3.3 Đăng ký chờ duyệt

- [US-SH3.3.1](US-SH3.3.1-signup-mode.md) (M)
- [US-SH3.3.2](US-SH3.3.2-approve-reject.md) (M)

### FR-SH3.4 Quản lý team

- [US-SH3.4.1](US-SH3.4.1-teams-screen.md) (M)
- [US-SH3.4.2](US-SH3.4.2-admin-teams.md) (S)

## Non-functional requirements

- **Zero knowledge giữ nguyên:** không API mới nào trả hoặc nhận vault key, keyring mở, hay plaintext; admin server không bao giờ thêm người vào team hay Confirm thay team.
- **Không khoá dữ liệu:** user `pending` hay bị khoá không mất dữ liệu; Reject chỉ xoá tài khoản chưa từng được duyệt (chưa có vault).
- **Bảo mật:** API admin chỉ nhận phiên của admin (cookie cùng site hoặc bearer) hoặc device token của tài khoản admin như API-SERVER-INFO; mọi thao tác ghi đều ghi audit (`team_audit` cho team, log `info` có `userId` cho user).
- **Giao diện:** WCAG 2.1 AA (tương phản, focus, nhãn form), sáng/tối theo hệ thống, dùng được ở bề rộng 360 px, tiếng Anh và tiếng Việt qua `web/src/i18n.ts`.
- **Correlation ID:** màn mới có `SCR-…`, endpoint mới có `API-…` và tài liệu trong `docs/api/`, theo AGENTS.md.

## Out of scope

- Xoá tài khoản đã từng được duyệt (và vault của nó); chỉ khoá.
- Đặt lại mật khẩu đăng nhập qua email và 2FA (TOTP).
- Admin server đọc, sửa hay xuất dữ liệu team; thêm thành viên hay đổi owner team thay người dùng.
- SCIM, đồng bộ user từ LDAP/AD, group.
- Giao diện trong extension và melaio-one cho các tính năng này.
- Đổi giao thức vault hay contract với melaio-web.

## Decisions

- 2026-12-12 · Việc tiếp theo sau SH1, SH2? → Giao diện chuyên nghiệp, quản lý team, quản lý user, đăng ký và approve.
- 2026-12-12 · Giao diện làm bằng gì? → Console React trong `web/` có sidebar (Vault, Teams, Admin); trang Go (setup, sign-in, sign-up, password, connect) giữ lại nhưng dùng chung CSS và design token với console.
- 2026-12-12 · Đăng ký chờ duyệt hoạt động thế nào? → `SIGNUP_MODE=invite|approve|open`; ở `approve` tài khoản tự đăng ký là `pending`, không đăng nhập được, chưa tính seat tới khi admin Approve (402 nếu hết chỗ); Reject xoá tài khoản.
- 2026-12-12 · Admin server làm được gì với team của người khác? → Xem mọi team (tên, owner, số thành viên, lời mời), gỡ thành viên và thu hồi lời mời; thêm người và Confirm vẫn do owner/admin của team.
- 2026-12-12 · `OPEN_SIGNUP` cũ thì sao? → Assumed: vẫn nhận; `OPEN_SIGNUP=true` tương đương `SIGNUP_MODE=open`, đặt cả hai mà khác nhau thì server không khởi động.
- 2026-12-12 · Console nằm ở đường dẫn nào? → Assumed: SPA phục vụ `GET /admin/*` và `/teams/*`; API admin mới ở `/api/admin/*`; trang Go SCR-ADMIN-USERS, SCR-ADMIN-LICENSE và các route form `POST /admin/*` bị bỏ khi console thay được.
- 2026-12-12 · Admin gỡ thành viên team thì khoá team ra sao? → Assumed: giống team admin gỡ: server đánh dấu team cần xoay khoá, owner/admin của team thấy lời nhắc và xoay ở client.
- 2026-12-12 · Approved by MACALLAN-BE-Duke (cùng mockup design/sh3-console-quan-tri.bee.json) · spec_hash 0a995241e3ca
- 2026-12-12 · Confirm, khoá team đầu tiên, Rotate và nâng quyền admin/owner làm ở đâu? → Trong extension hoặc Melaio One: chúng cần signing key của keyring tài khoản (P114) mà web vault không giữ; web hiện fingerprint 26 ký tự, trạng thái chờ và lời nhắc xoay khoá, dẫn sang app (MACALLAN-BE-Duke chọn khi làm US-SH3.4.1).
- 2026-12-12 · Console gọi `/api/teams*` bằng gì? → Device token của browser đã duyệt (như `/api/admin/*`); nhận lời mời theo `id` từ API-TEAM-INVITES-MINE; thêm API-TEAM-INVITE-REVOKE cho admin/owner của team.
