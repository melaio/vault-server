# Báo cáo US-SH3.1.1 — Khung console và bộ style chung

Trạng thái: `review`. Đã tick AC1–AC7 (AC6 sau e2e Playwright + axe ngày 2026-12-13).

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | `web/src/console.tsx` (`ConsoleShell`, SCR-CONSOLE-SHELL): sidebar Vault, Teams, nhóm Admin (Users, Teams, License) chỉ khi admin; header có tên server + host, email, chọn ngôn ngữ, Lock, Sign out. `web/test/console.test.tsx` › *a user gets Vault and Teams; an admin also gets Users, Teams and License*, *the header shows the server, the account…* PASS. |
| AC2 | Admin nhận biết qua `GET /api/server/info` (seat chỉ trả cho admin), nên người không phải admin không gọi `/api/admin/*`; `/admin/*` hiện SCR-CONSOLE-DENIED. `console.test.tsx` › *admins are known from the server info…* PASS; contract `TestAdminTeams` (AC5 của US-SH3.4.2), `TestAdminInviteAPI` (user gọi `/api/admin/users`, `/api/admin/invites` nhận 403) PASS. |
| AC3 | `web/src/lib/route.ts` (`routeOf`, `useRoute` với History API): `/vault`, `/teams`, `/admin/users`, `/admin/teams`, `/admin/license`; `isGoPath` thôi coi `GET /admin/*` là của Go. `console.test.tsx` › *paths map to screens* PASS; `internal/web` `TestGoPathsNeverServeIndex` (GET `/admin/teams`, `/admin/license` trả web vault; POST `/admin/nope` vẫn 404 JSON) PASS. |
| AC4 | `web/public/base.css` là nguồn duy nhất của token (sáng/tối) và style cơ bản; Vite chép vào `dist/` (`pnpm build` → `dist/base.css`), `index.html` và layout Go cùng link `/base.css`, không CDN. `internal/web/pages_test.go` `TestPagesShareTheStylesheet` (setup, sign-in, sign-up link `PUBLIC_URL/base.css`, không URL host khác, class `go-page`/`screen`, `/base.css` phục vụ `text/css`) PASS. |
| AC5 | SCR-ADMIN-LICENSE trong console (`LicenseScreen`), gọi API-ADMIN-LICENSE-GET/PUT/DELETE (nay nhận device token của admin); key từ `LICENSE_KEY` không có form và có ghi chú. `console.test.tsx` › 3 test AC5 PASS; `internal/web` `TestAdminLicensePage` (JSON qua API) PASS; trang Go `GET /admin/license` và form bị gỡ. |
| AC6 | **Tick (2026-12-13).** `prefers-color-scheme: dark` trong `base.css`; dưới 720 px sidebar thành hàng ngang và bảng thành thẻ (`styles.css`); focus ring, nhãn `sr-only`; `--brand` sáng đổi `#2b8861` → `#237552` để chữ trắng trên brand và brand trên nền trắng đạt ≥ 4.5:1. `web/e2e/console.spec.ts` › *AC6: axe finds nothing serious on any screen (light)*, *(dark)* (5 màn, không vi phạm serious/critical), *AC6: nothing scrolls sideways at 360 px* (`scrollWidth ≤ 360` trên 5 màn) PASS. |
| AC7 | Chuỗi en/vi trong `web/src/i18n.ts`; mặc định theo trình duyệt, đổi ở header, nhớ qua `initLang(window.localStorage)` trong `main.tsx` (giữ test P108: chỉ `main.tsx` chạm storage). `console.test.tsx` › *every console string has both; switching changes the words* PASS. |

## Lệnh test và kết quả (2026-12-12)

| Lệnh | Kết quả |
|---|---|
| `go vet ./...`; `gofmt -l .` | sạch |
| `go test ./internal/... -count=1`; `go test -race -count=1 ./internal/web` ; `-tags dev ./internal/web` | PASS |
| `cd web && pnpm typecheck && pnpm test && pnpm build` | sạch; 9 file, 69 test PASS; build OK, có `dist/base.css` |
| `cd web && pnpm e2e` (2026-12-13; vault-server thật trên SQLite tạm, Chromium) | 8 passed; `console.spec.ts` › AC1/AC3 (5 màn, tải lại `/admin/license` về đúng màn sau unlock), AC2 (Admins only, 0 request `/api/admin/*`), AC6 (axe sáng, tối; 360 px) PASS |

## Outside touches

- `internal/web/license.go`: các route license nhận device token của admin (`adminActor`), bỏ form/trang Go (AC5).
- `internal/web/server.go`: `isGoPath(method, path)` (Implementation notes).
- `web/src/lib/api.ts`: `ConsoleHttp`, để mọi request của web vault vẫn đi từ `api.ts` (test bảo vệ P108).
- `README.md`: mục Admin console.
- `web/package.json`: `@playwright/test`, `@axe-core/playwright` (devDependencies), script `e2e`; `web/playwright.config.ts`, `web/e2e/` (harness chạy vault-server thật); `.gitignore`: `.e2e/`, `web/test-results/`, `web/playwright-report/` (Required tests).
