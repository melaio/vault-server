---
id: US-SH1.1.1
title: Docker image, cấu hình và lưu trữ
fr: FR-SH1.1
persona: OPERATOR
priority: M
status: done
after: []
touches: [Dockerfile, cmd/vault-server, internal/config, internal/store, internal/web, .github/workflows/release.yml, README.md, go.mod, go.sum, test/contract, scripts/image-test.sh, .dockerignore, .github/workflows/ci.yml, CHANGELOG.md, docs/api/API-SYS-HEALTH.md, .env.example]
---
# US-SH1.1.1 — Docker image, cấu hình và lưu trữ

## User story

Là người vận hành, tôi muốn chạy một container duy nhất với một volume, để có Melaio Vault của riêng mình, sao lưu bằng cách chép một file hoặc dùng Postgres có sẵn.

## Acceptance criteria

- [x] **AC1** `docker build` tạo image `ghcr.io/melaio/vault-server`, chứa binary Go và `dist` của web vault. Web vault nằm ở thư mục `web/` của repo này và được build bằng `pnpm` với `VITE_API_BASE=''` ngay trong Dockerfile; không dùng bản build có sẵn. `docker run -p 8080:8080 -v vault:/data` khi không đặt biến môi trường nào thì nghe ở `:8080` và tạo `/data/vault.db`.
- [x] **AC2** `GET /healthz` (API-SYS-HEALTH) trả 200 `{"ok":true}` khi migration đã chạy xong và DB trả lời được; DB không với tới được thì trả 503.
- [x] **AC3** Đặt `DATABASE_URL=postgres://…` thì server dùng Postgres với cùng bộ migration. Bộ contract test qua trên cả SQLite lẫn Postgres (CI chạy cùng bộ này).
- [x] **AC4** `GET /` và đường dẫn SPA lạ (ví dụ `/x/y`) trả `index.html` của web vault; `/assets/*` có `Cache-Control: immutable`. `/api/*` không tồn tại trả 404 JSON `{"error":…}`, không bao giờ trả `index.html`.
- [x] **AC5** Chuyển sang US-SH1.2.1 AC9 (cần redirect, cookie và audit của story đó).
- [x] **AC6** Bản build có tag `dev` gửi header `X-Api-Id` trên mọi endpoint; image release không gửi.
- [x] **AC7** Container chạy bằng user không phải root. Nhận SIGTERM thì dừng nhận request, chờ request đang chạy tối đa 10 s rồi thoát với mã 0.
- [x] **AC8** Chuyển sang US-SH1.3.1 AC9 (cần các trang Go và `/extension/connect`).
- [x] **AC9** Chuyển sang US-SH1.3.1 AC10 (cần `GET /api/extension/me`).
- [x] **AC10** Chuyển sang US-SH1.5.1 AC11 (cần push tag `v*` thật).

## Implementation notes

- Router: `/api/*`, `/auth/*`, `/app/sign-in`, `/extension/connect*`, `/setup`, `/admin*` và `/healthz` đi vào Go; mọi đường dẫn khác thuộc về SPA.
- Migration viết SQL theo từng loại DB, hoặc theo tập con chung. Bảng theo `../melaio-web/src/db/schema.ts` và migration 0015–0021 của bản gốc:
  - `vault` (một dòng cho mỗi `(owner_kind, owner_id)`, giữ `key_version`), `vault_entry`, `vault_member_key`, `vault_identity`.
  - `vault_device` (có cột `kind`: `extension` | `web`), `vault_device_key`, `vault_device_code`, `vault_audit` (có `actor_device_id`, `target_device_id`), `vault_recovery`.
  - `vault_keyring` (kèm các cột `previous_*`), `vault_team_event` (id tăng dần).
  - `team` (`key_version`, `auto_confirm`), `team_member`, `team_invite`, `team_audit`; cộng thêm `user`, `session`, `account`.
  - Không tạo bảng organization, department, group, `resource_grant`, `audit_event`; các cột org của `team` bỏ trống.
- README: biến môi trường, ví dụ Caddy, cách sao lưu file SQLite (`sqlite3 .backup`).
- Tài liệu `docs/api/API-SYS-HEALTH.md` viết cùng story này.

## Required tests

- Test tích hợp: dựng image, gọi `/healthz`, gọi một đường SPA và `/api/khong-co`.
- Contract test chạy trên SQLite và Postgres (testcontainers hoặc service trong CI).
- Test header của AC8 trên `/`, `/api/khong-co` và `/extension/connect`.
- Test `new-epoch`: `epoch` trong `/api/extension/me` đổi sau lệnh và giữ nguyên qua các lần khởi động lại.

## Decisions

- 2026-12-09 · AC1: `github.com/melaio/vault-web` vẫn chưa public (git ls-remote đòi đăng nhập) và ../melaio-vault-web chưa có commit nào, nên `docker build` theo đúng AC1 và test dựng image chưa chạy được. Làm sao? → Thêm WEB_VAULT_REPO
- 2026-12-09 · AC9 (epoch trong `GET /api/extension/me`), AC5 (redirect/cookie/OIDC callback/IP audit) và AC8 (CSP của `/extension/connect`) dựa vào endpoint và trang của US-SH1.2.x/US-SH1.3.1, chưa có. Trong story này làm tới đâu? → Làm phần nền + chờ
- 2026-12-09 · Để tick AC1 cần build từ `github.com/melaio/vault-web` public, nhưng repo đó vẫn chưa public và ../melaio-vault-web vẫn chưa có commit nào (vừa kiểm lại). Làm sao tiếp? → test local trước đi, khỏi build docker
- 2026-12-09 · Review gate đòi tick mọi AC, mà AC5, AC8, AC9, AC10 chỉ chứng minh được ở story sau hoặc khi push tag. Làm sao? → Chuyển sang story sau: AC5 → US-SH1.2.1 AC9, AC8 → US-SH1.3.1 AC9, AC9 → US-SH1.3.1 AC10, AC10 → US-SH1.5.1 AC11. Phần nền đã làm ở đây.
- 2026-12-09 · AC3 cần CI chạy, mà repo chưa có remote. Lấy bằng chứng sao? → Chạy Postgres ở máy; CI chạy cùng bộ test.
- 2026-12-09 · Web vault tách repo hay gộp? → Gộp vào `web/` của repo này; Dockerfile build thẳng từ đó, bỏ `WEB_VAULT_REF`/`WEB_VAULT_REPO`.
