# Báo cáo US-SH1.2.2 — Đăng nhập bằng OIDC

> **Bỏ 2026-12-11.** OIDC đã được bỏ hẳn khỏi server tự host; báo cáo này giữ làm lịch sử.

Trạng thái: `review`. Đã tick AC1–AC5.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | `config.parseOIDC`: ba biến `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` phải đặt cùng nhau, `OIDC_NAME` mặc định `SSO` (`TestOIDC`). SCR-AUTH-SIGNIN có `<a id="oidc" href="…/auth/oidc/start?next=…">Sign in with Acme SSO</a>` (`TestOIDCButtonAndRoutes`, contract `TestAuthOIDC`). API-AUTH-OIDC-START trả 302 tới `authorization_endpoint` với `response_type=code`, `code_challenge_method=S256`, `code_challenge`, `state`, `nonce`, `redirect_uri=https://vault.example.com/auth/oidc/callback`. Cookie luồng `melaio_oidc` là HttpOnly, Secure, SameSite=Lax, `Path=/auth/oidc`, `Max-Age=600`, đã niêm phong (`TestStartAndFinish`: trong cookie không đọc được `state`/`nonce`). IdP giả kiểm PKCE (S256), client secret và `redirect_uri` ở token endpoint; code chỉ dùng được một lần. |
| AC2 | go-oidc kiểm chữ ký (JWKS lấy từ discovery), `iss`, `aud`, `exp`; code của mình kiểm `nonce`. `TestTokenChecks`: sai khoá ký, sai `iss`, sai `aud`, hết hạn, không có `exp`, sai hoặc thiếu `nonce`, thiếu `sub` → đều `ErrBadToken`. `TestStateChecks`: không có cookie, cookie bị sửa, sai `state`, cookie của luồng khác hoặc của process khác, quá 10 phút → `ErrExpired`, và không đổi code lần nào. `TestOIDCTokenRefused` (qua HTTP): 5 trường hợp token sai → 401, SCR-AUTH-SIGNIN có `the sign-in provider's answer couldn't be verified: try again`; luồng của trình duyệt khác → 400; `error=access_denied` → 401. Không có `melaio_session`, số phiên và số tài khoản không đổi; log có lý do (`nonce doesn't match the flow`), không có token. Contract `TestAuthOIDC`: sai nonce → 401, không có phiên (SQLite, Postgres). |
| AC3 | `auth.LinkExternal` gắn theo `account(provider_id = "oidc:<issuer>", account_id = sub)`. `TestLinkExternal`: email đã xác minh trùng tài khoản local → gắn vào đó; lần sau gắn theo `(issuer, sub)`, kể cả khi email đổi; cùng `sub` nhưng khác issuer → người khác; email chưa xác minh trùng tài khoản local → từ chối, kể cả khi có auto signup; không có tài khoản, không auto signup → từ chối; có auto signup → tạo tài khoản member không có mật khẩu; tài khoản bị khoá → từ chối. `TestLinkExternalBeforeSetup`: chưa có admin thì không tạo tài khoản. `TestOIDCAccounts` (HTTP): các câu từ chối hiện trên SCR-AUTH-SIGNIN với 403. Contract `TestAuthOIDC` chạy cả auto signup lẫn gắn theo email trên SQLite và Postgres. |
| AC4 | `TestOIDCSignIn`: phiên OIDC có cookie `melaio_session` giống phiên local (HttpOnly, Lax, Max-Age=604800). `/app/sign-in?port=4000…` → 302 tới `127.0.0.1:4000/callback` với một phiên riêng cho app, token đó gọi được `/api/teams`; `get-session` và `/admin/users` cũng chạy. Contract: phiên OIDC dùng được làm bearer cho `get-session` và `/api/teams`. `/extension/connect` chưa có (US-SH1.3.1): theo quyết định của anh, phần này dựa vào việc route đó dùng chung `s.session`, giống `/app/sign-in`, vì phiên OIDC là cùng một dòng `session`. |
| AC5 | Không cấu hình OIDC: `s.oidc == nil`, trang đăng nhập không có nút; `GET /auth/oidc/start`, `/auth/oidc/callback` và `/auth/oidc/other` → 404 `{"error":"Not found"}` (`TestOIDCButtonAndRoutes`, contract `TestAuthOIDCOff` trên SQLite và Postgres). |

Required tests (IdP giả có issuer, discovery và JWKS: `internal/auth/oidc/oidctest`): luồng đúng (`TestOIDCSignIn`, `TestStartAndFinish`, `TestAuthOIDC`), sai `nonce`, token hết hạn (`TestOIDCTokenRefused`, `TestTokenChecks`), email chưa xác minh (`TestOIDCAccounts`, `TestLinkExternal`, `TestAuthOIDC`).

## Lệnh test và kết quả (2026-12-09)

Các lệnh chạy trên một bản sao của repo ở `/tmp/vs-oidc`, có đúng nội dung các edit này (`go.mod`/`go.sum` lấy từ `go mod tidy` ở đó). Postgres 17 chạy trong Docker tạm (cổng 55433) và đã xoá sau khi chạy.

| Lệnh | Kết quả |
|---|---|
| `gofmt -l .`; `go vet ./... && go vet -tags dev ./internal/web` | sạch |
| `TEST_DATABASE_URL=postgres://…:55433/vault go test -race -p 1 -count=1 ./internal/auth ./internal/auth/oidc/... ./internal/config ./internal/web ./test/contract` | 5 package ok: 58 test PASS, 24 subtest PASS, 0 FAIL, 0 SKIP |
| `go test -race -count=1 -tags dev ./internal/web` | ok (`TestDevBuildSendsAPIID` gồm cả 2 route mới) |
| Thử cố ý tắt chỗ kiểm `nonce` | `TestOIDCTokenRefused` FAIL (`wrong nonce = 302, want 401`, `made a session`), tức là test bắt được lỗi; sau đó đã trả code về như cũ |

## Outside touches

- `internal/auth` (`link.go`, `link_test.go`): `LinkExternal` cho AC3; dùng lại `newID`, `cleanEmail`, `stamp` và cột `disabled_at` của US-SH1.2.1. Không đổi schema: dùng bảng `account` sẵn có (`provider_id = oidc:<issuer>`, `account_id = sub`).
- `internal/config`: đọc `OIDC_*` (AC1, AC5); `TestOIDC`.
- `go.mod`, `go.sum`: `github.com/coreos/go-oidc/v3` v3.21.0 (Apache-2.0) và `golang.org/x/oauth2` v0.36.0 (BSD-3-Clause), theo Implementation notes; kéo theo gián tiếp `github.com/go-jose/go-jose/v4` v4.1.4 (Apache-2.0).
- `test/contract`: `targetsWith` và tham số `extra` của `startServer`, để server trong tiến trình có cấu hình OIDC; `oidc_test.go`.
- `docs/api`: `API-AUTH-OIDC-START.md`, `API-AUTH-OIDC-CALLBACK.md` (AGENTS.md).
- `README.md`, `.env.example`: mô tả các biến OIDC, giữ đồng bộ với code (AGENTS.md).
- `CHANGELOG.md`: thêm một mục Added.

## Ghi chú cho người duyệt

- **Cookie niêm phong, không lưu trạng thái ở server:** `state`, `nonce`, PKCE verifier và `next` nằm trong cookie được mã hoá AES-GCM bằng khoá của process. Gọi `start` liên tục không tốn bộ nhớ của server. Khởi động lại thì các lần đăng nhập đang dở phải làm lại (phù hợp với NFR "Một instance").
- **Không có unique index trên `account(provider_id, account_id)`:** hai lần đăng nhập đầu tiên chạy cùng lúc với cùng `sub` có thể tạo hai dòng liên kết. Thêm index là đổi migration, nên mình chưa làm, chờ anh quyết.
- **Trước `/setup`:** OIDC không tạo tài khoản khi server chưa có admin. Nếu tạo, `/setup` sẽ không còn dùng được.
- **Discovery chạy lười:** server vẫn khởi động khi IdP đang sập. Lần đăng nhập nào gặp lỗi discovery thì trả 502, và lần sau thử lại.
- **Chưa làm:** chưa chạy `doc_lint` cho 2 tài liệu mới.
