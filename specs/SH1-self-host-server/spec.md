---
id: SH1
title: Melaio Vault self-host server
status: approved
---
# SH1 — Melaio Vault self-host server

Một server mã nguồn mở viết bằng Go, ship thành một Docker image (một container), để một cá nhân hoặc một team tự chạy Melaio Vault trên hạ tầng của mình thay cho melaio.com. Image gồm API vault và bản build tĩnh của web vault (../melaio-vault-web), phục vụ ở cùng origin. Các client hiện có (extension ../melaio-vault-extension, web vault, desktop melaio-one `internal/vault`) chỉ cần đổi API base là dùng được, giao thức không đổi: đường dẫn, header, body JSON, mã lỗi và câu lỗi giống bản gốc ở ../melaio-web. Dữ liệu zero-knowledge: server chỉ lưu ciphertext, key wrap, keyring đã bọc bằng passphrase và blob recovery; mọi mã hoá làm ở client. Mỗi tài khoản có một keyring (khoá X25519 của tài khoản, private key bọc bằng passphrase, P106): key personal và team được wrap cho tài khoản, nên thiết bị mới chỉ cần đăng nhập và passphrase. Ghép-duyệt theo từng thiết bị và recovery key (P105) vẫn giữ cho tài khoản chưa có keyring. Tài khoản chưa thiết lập ở đâu (chưa có keyring, chưa có khoá personal) thì trình duyệt đầu tiên tự tạo keyring và khoá personal, không chờ duyệt (P110). Recovery key cũng trả lại khoá personal cho trình duyệt đã ghép của tài khoản có keyring.

**Done when:** sau khi chạy `docker run` image `ghcr.io/melaio/vault-server` (chỉ thêm volume `/data`) và tạo admin: extension (đã đổi `apiBase`) và melaio-one (đã đổi API base) tạo được keyring, và một trình duyệt thứ hai mở được vault personal lẫn team chỉ bằng đăng nhập và passphrase; admin Confirm được một thành viên mới của team; tài khoản chưa có keyring vẫn ghép, duyệt chéo hoặc khôi phục được thiết bị (kể cả web vault cùng origin); bộ contract test qua trên cả SQLite lẫn Postgres.

## Functional requirements

### FR-SH1.1 Image, cấu hình và lưu trữ

- [US-SH1.1.1](US-SH1.1.1-docker-image.md) (M)

### FR-SH1.2 Tài khoản và đăng nhập

- [US-SH1.2.1](US-SH1.2.1-local-accounts.md) (M)
- ~~[US-SH1.2.2](US-SH1.2.2-oidc.md) (S)~~ — bỏ 2026-12-11: server chỉ đăng nhập bằng email + mật khẩu.

### FR-SH1.3 Thiết bị: ghép, duyệt, khôi phục

- [US-SH1.3.1](US-SH1.3.1-pairing.md) (M)
- [US-SH1.3.2](US-SH1.3.2-device-approval-recovery.md) (M)

### FR-SH1.4 Dữ liệu vault và khoá tài khoản

- [US-SH1.4.1](US-SH1.4.1-entries-sync.md) (M)
- [US-SH1.4.2](US-SH1.4.2-keys-identity-rotate.md) (M)

### FR-SH1.5 Team và Confirm thành viên

- [US-SH1.5.1](US-SH1.5.1-teams.md) (M)

## Non-functional requirements

- **Tương thích:** có một bộ contract test (Go, gọi HTTP) cho mọi `API-…`, kiểm cả mã trạng thái lẫn body. Bộ này chạy được với `BASE_URL` trỏ vào melaio-web bản dev, để thấy hai bên còn khớp nhau (trừ các chỗ ghi rõ là khác, như `scope=org`).
- **Zero-knowledge:** server không bao giờ giải mã, không đọc ciphertext và không ghi ciphertext, `wrappedKey`, `blob`, token hay mật khẩu vào log.
- **Thời gian:** trả về theo ISO 8601 UTC, độ chính xác mili-giây. `updated_at` lưu với độ chính xác mili-giây trên cả hai loại DB, để cursor `<ms>|<id>` so sánh đúng.
- **Một instance:** rate limit và job dọn rác chạy trong tiến trình; không hỗ trợ chạy nhiều bản song song.
- **CORS:** mặc định không bật. Web vault chạy cùng origin; extension dùng host permission. Có thể bật bằng `CORS_ORIGINS` (cho phép các header `Authorization`, `Content-Type`, `If-Match`, `If-None-Match`).
- **Email:** SMTP là tuỳ chọn. Không có SMTP thì lời mời là đường link hiện cho người mời, còn cảnh báo khôi phục chỉ hiện trong `recovered` của `/api/extension/me`.
- **Mã định danh:** mỗi màn hình và endpoint có ID `SCR-…`/`API-…` theo AGENTS.md. Bản dev trả header `X-Api-Id`; bản release thì không.
- **Mã nguồn mở:** repo công khai theo `AGPL-3.0-only`, mỗi file Go có header SPDX. Có sẵn LICENSE, README, CONTRIBUTING, SECURITY, mẫu issue/PR, CI và `.env.example`. Giao thức được ghi lại trong `docs/api/` (mỗi `API-…` một file), để người đóng góp không cần đọc repo riêng (melaio-web là repo private). Mỗi story viết tài liệu cho các `API-…` của mình. Dependency mới phải có license tương thích AGPL.

## Out of scope

- Billing, gói và entitlement: server không bao giờ trả 402. Gói self-host và license key làm ở spec SH2 (xem Decisions 2026-12-07).
- Đồng bộ hai chiều với melaio.com.
- Chuyển dữ liệu từ melaio.com sang (export/import): để bản sau.
- TLS hoặc ACME tích hợp: reverse proxy lo việc này.
- Passkey hoặc 2FA (TOTP) khi đăng nhập vào server. Passkey lưu trong vault (P103/P104) chỉ là một mục `kind: passkey`, còn factor mở khoá (passkey PRF) nằm hoàn toàn ở client.
- Organizations/departments/group (`/api/orgs`), vault scope `org`, resource grant (`/api/resources/*/grants`, `/api/grants/*`), bảng `audit_event` và policy theo tổ chức. Quyền chỉ theo role team.
- Chạy nhiều instance, rate limit dùng chung.
- Thay đổi phía client (ô "Server URL" trong options của extension, base URL của web vault, cấu hình melaio-one, web vault mở vault bằng keyring): mỗi cái là spec riêng ở repo tương ứng.

## Decisions

- 2026-12-01 · Repo riêng hay chung? → Repo riêng `melaio-vault-server`.
- 2026-12-01 · Stack? → Go; một image gồm server và web vault build tĩnh, phục vụ cùng origin.
- 2026-12-01 · Spec hay code trước? → Viết spec (SDD) trước khi code.
- 2026-12-01 · Đăng nhập trên server tự host? → Tài khoản local (email + mật khẩu) và OIDC ngay bản đầu.
- 2026-12-01 · Có scope team ngay bản đầu không? → Có: vault team, thành viên, lời mời, xoay khoá.
- 2026-12-01 · DB? → SQLite mặc định (một file trong `/data`); Postgres qua `DATABASE_URL`; dùng chung bộ migration.
- 2026-12-01 · TLS/domain? → Reverse proxy lo; server chỉ nghe HTTP, README có ví dụ Caddy.
- 2026-12-01 · Giao thức gốc lấy từ đâu? → Từ working tree của ../melaio-web ngày 2026-12-01, kể cả phần chưa commit (recovery, authz, `vault-row`, migration 0015–0017). Khi bản gốc đổi thì contract test phải được cập nhật theo.
- 2026-12-01 · License? → AGPL-3.0-only.
- 2026-12-01 · Repo công khai ở đâu? → `github.com/melaio/vault-server` (module Go cùng tên), image `ghcr.io/melaio/vault-server`.
- 2026-12-01 · Ngôn ngữ file công khai? → Tiếng Anh cho README, CONTRIBUTING, SECURITY, docs và code; spec giữ tiếng Việt.
- 2026-12-01 · Web vault có public không? → Có: `github.com/melaio/vault-web`. Dockerfile clone theo `WEB_VAULT_REF` (tag hoặc commit) rồi build, để ai cũng build lại được image.
- 2026-12-01 · `docs/api/` viết khi nào? → Cùng từng story: story nào thêm `API-…` thì viết tài liệu cho nó.
- 2026-12-01 · Code of Conduct? → Contributor Covenant 2.1, báo cáo gửi conduct@melaio.com.
- 2026-12-02 · Approved
- 2026-12-02 · Cập nhật theo kiến trúc mới? → Giao thức gốc chốt lại theo working tree ../melaio-web ngày 2026-12-02: migration 0018–0021, keyring tài khoản, Confirm thành viên, `/api/vault/events`, `keyed` trong pending, cùng P102–P107 phía client. Spec về `draft` để duyệt lại.
- 2026-12-02 · Keyring và Confirm thành viên? → Làm ngay ở SH1 (P106 hẹn self-host ở spec sau; đây là phần server của spec đó).
- 2026-12-02 · Org scope và resource grant (0018)? → Không làm; `scope=org` nhận 400 `"organizations aren't supported on this server"`. Quyền: member đọc; admin/owner ghi, xoá, khôi phục, wrap key.
- 2026-12-02 · Số story? → Giữ 8: keyring vào US-SH1.4.2; pending, Confirm, `autoConfirm` và sự kiện team vào US-SH1.5.1.
- 2026-12-02 · Ghép-duyệt theo thiết bị và recovery key còn cần không? → Còn, cho tài khoản chưa có keyring; tài khoản có keyring thì không có thiết bị chờ duyệt, như bản gốc.
- 2026-12-02 · Approved
- 2026-12-07 · Mô hình giá self-host? → Open core. Core AGPL miễn phí: cá nhân không giới hạn, team tối đa 5 user đang hoạt động, đủ tính năng cá nhân (kể cả các tính năng Premium) và OIDC. Self-host Team $2/user/tháng cho user thứ 6 trở đi, mở khoá bằng license key qua một module riêng có license riêng (không phải AGPL); Enterprise (SCIM, HA, xuất audit, SLA) thì liên hệ. Làm ở spec SH2; phạm vi SH1 không đổi.
- 2026-12-07 · Người dùng client có phải trả tiền không? → Không. License key nằm ở server và tính theo số user đang hoạt động trên server đó; extension, web vault và desktop miễn phí, không gọi về melaio.com để kiểm license. Hết hạn hoặc vượt số user thì chỉ chặn mời thêm user, không bao giờ chặn đọc, tự điền hay xuất dữ liệu.
- 2026-12-07 · CLA? → Có: mọi đóng góp từ bên ngoài phải ký CLA trước khi merge, để Melaio cấp được license riêng cho module trả phí. Văn bản CLA do chủ dự án cung cấp (có luật sư xem).
- 2026-12-09 · Cập nhật theo bản gốc mới? → Giao thức gốc chốt lại theo ../melaio-web ngày 2026-12-09 (commit `bb41b9a`, `5e34326`, `540ce11` và working tree), cùng P108, P110, P111 phía client: `device.newAccount` và `account.signIn` trong `/api/extension/me` (US-SH1.3.1); trình duyệt đang chờ của tài khoản chưa thiết lập được tạo keyring và khoá personal đầu tiên, và keyring khác danh tính cũ thì bỏ khoá team đã bọc cho danh tính đó (US-SH1.4.2); recovery key dùng được cho trình duyệt đã ghép của tài khoản có keyring (US-SH1.3.2); thùng rác trả `version` và `keyVersion` (US-SH1.4.1). Số story giữ nguyên. Spec về `draft` để duyệt lại.
- 2026-12-09 · Approved by MACALLAN-BE-Duke · spec_hash 9685c8997e7e
- 2026-12-09 · Pentest 2026-12-09 thêm gì cho phía server? → Setup token cho `/setup` và mật khẩu ≥ 12 ký tự cho mọi tài khoản local (US-SH1.2.1 AC1, AC8); `code` 128 bit và giới hạn số lần sai ở API-EXT-TOKEN (US-SH1.3.1 AC8); security header, `epoch` sau khi khôi phục backup và workflow release (US-SH1.1.1 AC8–AC10). Vẫn giữ 8 story.
- 2026-12-09 · Bảo vệ `/setup` khi server vừa mở ra Internet? → Setup token ngẫu nhiên in ra log một lần; `/setup` đòi token đó.
- 2026-12-09 · Khôi phục DB từ backup thì client đang nhớ version mới hơn xử lý sao? → Server có `epoch`; `vault-server new-epoch` đổi nó sau khi khôi phục, client thấy epoch mới thì bỏ version đã nhớ (P115 phía client). Đây là chỗ khác bản gốc.
- 2026-12-09 · M2, fingerprint 40 bit? → 26 ký tự base32 (128 bit), đổi đồng loạt theo P114 ở mọi repo. Tới khi P114 chốt, AC2 của US-SH1.3.1 vẫn theo bản gốc (8 ký tự) để contract test còn khớp melaio-web.
- 2026-12-09 · C1, server chèn vault key qua wrap không có chữ ký? → Làm ở P114 (nhiều repo); khi P114 chốt, US-SH1.4.1 (manifest) và US-SH1.4.2 (wrap có MAC/chữ ký) được cập nhật theo. Spec về `draft` để duyệt lại.
- 2026-12-10 · Cập nhật theo P114 (wrap có xác thực, fingerprint 128 bit)? → Có: fingerprint 26 ký tự ở trang connect (US-SH1.3.1 AC11) và pending (US-SH1.5.1 AC7); `mac`, `signature` khi ghi key và xoay khoá, `signingKey` của keyring (US-SH1.4.2 AC9–AC10); `signingKey`, `endorsement` trong thành viên team và Confirm có chữ ký (US-SH1.5.1 AC3, AC8). Server chỉ kiểm định dạng. Manifest đã chuyển từ P114 sang P116, nên US-SH1.4.1 chưa đổi; nó và các phần theo P116 (recovery v2, bỏ identity của browser, vault chỉ ghép bằng mật khẩu) đợi P116 được duyệt. Số story giữ nguyên. Spec về `draft` để duyệt lại.
- 2026-12-11 · Vault server chỉ đăng nhập bằng email + mật khẩu? → Có: bỏ hẳn OIDC (route API-AUTH-OIDC-START/API-AUTH-OIDC-CALLBACK, cấu hình `OIDC_*`, package `internal/auth/oidc`, thư viện go-oidc/oauth2). US-SH1.2.2 dừng; phiên Google/SSO không còn, vault ghép thiết bị bằng mật khẩu Melaio (US-P116.1.3). Spec về `draft` để duyệt lại.
- 2026-12-13 · Đã đăng nhập rồi thì trang connect còn hỏi mật khẩu không? → Không, nếu phiên được đăng nhập chưa tới 10 phút: mật khẩu vừa gõ, trang mở thẳng ở Allow với `pass` riêng (vẫn gắn user + challenge, 5 phút). Phiên cũ hơn vẫn qua bước mật khẩu.
