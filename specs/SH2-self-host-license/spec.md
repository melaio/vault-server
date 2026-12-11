---
id: SH2
title: License key cho self-host (open core)
status: approved
---
# SH2 — License key cho self-host (open core)

Server self-host (SH1) miễn phí cho cá nhân và cho server có tối đa 5 user. Muốn quá 5 user, admin mua license key trên melaio.com với giá $2/user/tháng, rồi dán key vào trang admin hoặc đặt biến `LICENSE_KEY`. Key ký bằng Ed25519 và được kiểm hoàn toàn offline: server không bao giờ gọi về melaio.com. Phần kiểm key và mở khoá số user nằm ở module `github.com/melaio/vault-server-ee` (source-available, license thương mại riêng). Image chính thức kèm sẵn module này; bản build từ core AGPL không có module thì chạy như gói miễn phí. Giới hạn chỉ chặn việc thêm user mới. Không bao giờ chặn đọc, ghi, sync, tự điền hay xuất dữ liệu, kể cả khi key hết hạn. Client (extension, web vault, desktop) luôn miễn phí và chỉ đọc trạng thái license từ server.

**Done when:** server không có key mời được đến user thứ 5 và nhận 402 khi mời user thứ 6; sau khi dán một key 20 user hợp lệ thì mời được user thứ 6; khi key hết hạn quá 14 ngày, các user cũ vẫn mở vault và sync bình thường nhưng không mời thêm được; `GET /api/server/info` trả đúng gói và số user cho admin.

## Functional requirements

### FR-SH2.1 License key

- [US-SH2.1.1](US-SH2.1.1-key-format.md) (M)
- [US-SH2.1.2](US-SH2.1.2-admin-license.md) (M)

### FR-SH2.2 Đếm user và giới hạn

- [US-SH2.2.1](US-SH2.2.1-seat-limit.md) (M)
- [US-SH2.2.2](US-SH2.2.2-expiry.md) (M)

### FR-SH2.3 Module EE và công cụ cấp key

- [US-SH2.3.1](US-SH2.3.1-ee-module.md) (M)
- [US-SH2.3.2](US-SH2.3.2-keygen.md) (S)

### FR-SH2.4 Trạng thái cho client

- [US-SH2.4.1](US-SH2.4.1-server-info.md) (M)

## Non-functional requirements

- **Offline:** kiểm key chỉ dùng public key Ed25519 nhúng trong module EE; không gọi mạng, không gửi telemetry.
- **Không khoá dữ liệu:** không route đọc, ghi, sync, xuất, khôi phục hay xoay khoá nào trả 402 vì license.
- **Không log bí mật:** không ghi chuỗi key đầy đủ vào log; chỉ ghi `licenseId`.
- **License:** code trong repo này giữ `AGPL-3.0-only`. Code kiểm key, public key và công cụ ký key nằm ở repo EE, không ở đây.

## Out of scope

- Trang thanh toán và việc cấp key tự động trên melaio.com (spec riêng ở melaio-web).
- Trang giá Vault-only trên melaio-web (spec riêng ở melaio-web).
- Extension, web vault và desktop hiện trạng thái license (mỗi client một spec riêng).
- Tính năng Enterprise: SCIM, HA, xuất audit, SLA.
- Thu hồi key trước hạn (không có danh sách thu hồi vì server không gọi mạng).

## Decisions

- 2026-12-07 · Mô hình giá? → Open core: miễn phí đến 5 user, $2/user/tháng cho cả server khi quá 5; client luôn miễn phí (xem SH1, Decisions 2026-12-07).
- 2026-12-07 · Module trả phí nằm ở đâu? → Repo riêng `melaio/vault-server-ee`, source-available, license thương mại riêng; image chính thức kèm sẵn module.
- 2026-12-07 · Đếm user thế nào? → Mọi tài khoản chưa bị admin khoá, cộng các link mời tài khoản còn hạn và chưa dùng.
- 2026-12-07 · Cấp key thế nào? → Mua trên melaio.com, nhận key ký Ed25519 (số user, hạn dùng), dán vào trang admin hoặc đặt `LICENSE_KEY`; server kiểm offline.
- 2026-12-07 · Vượt giới hạn trả gì? → 402 `"this server has reached its user limit: ask your admin to add seats"`, chỉ ở các route tạo user mới. Quyết định này thay dòng "server không bao giờ trả 402" của SH1 cho đúng các route đó.
- 2026-12-07 · Key hết hạn thì sao? → Có 14 ngày gia hạn; sau đó server dùng giới hạn miễn phí (5 user) cho việc thêm user mới, user đang có không bị ảnh hưởng.
- 2026-12-07 · Giới hạn 5 user nằm ở core AGPL, fork gỡ được? → Chấp nhận. Người trả tiền trả cho bản chính thức, cập nhật bảo mật và hỗ trợ; không dùng cách che giấu hay làm rối code.
- 2026-12-07 · Approved by MACALLAN-BE-Duke
- 2026-12-09 · Extension (P112) gọi API-SERVER-INFO bằng device token, không có phiên app; admin có thấy trường license không? → Có: device token của tài khoản admin được coi như phiên admin ở API-SERVER-INFO (US-SH2.4.1 AC2).
- 2026-12-09 · Giá trị của `plan`? → Chỉ `free`, `team` hoặc `expired` (US-SH2.4.1 AC5); trang license ở `/admin/license` (US-SH2.1.2 AC1), là link mà P112 dẫn tới. Spec về `draft` để duyệt lại.
- 2026-12-09 · Approved by MACALLAN-BE-Duke · spec_hash acbd6ba94fec
- 2026-12-09 · Giá license từ user thứ 6 còn là $2/user/tháng? → Tạm đổi thành $3/user/tháng (bằng Team cloud), chờ kết quả A/B trên form đặt trước của melaio-web VP1; miễn phí đến 5 user và lõi AGPL giữ nguyên. (qua MCP)
- 2026-12-11 · US-SH2.1.1 bị block vì chờ repo EE; gỡ thế nào mà vẫn tách repo? → AC1/AC2 (định dạng key, kiểm Ed25519) chuyển sang US-SH2.3.1 AC5/AC6, làm ở repo riêng `melaio-vault-server-ee`; US-SH2.1.1 chỉ giữ phần core. Module EE không import `internal/` của core; core có adapter chỉ build khi `EDITION=ee`.
