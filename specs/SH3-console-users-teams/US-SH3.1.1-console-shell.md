---
id: US-SH3.1.1
title: Khung console và bộ style chung
fr: FR-SH3.1
persona: USER
priority: M
status: done
touches: [web/src, web/index.html, internal/web/pages.go, internal/web/server.go, internal/web/spa.go, web/test]
---
# US-SH3.1.1 — Khung console và bộ style chung

## User story

Là người dùng và admin của server, tôi muốn một giao diện gọn, nhất quán, có điều hướng rõ ràng, để dùng vault và quản trị server mà không phải nhớ đường dẫn.

## Acceptance criteria

- [x] **AC1** Sau khi vault mở, web hiện khung console (SCR-CONSOLE-SHELL): sidebar có Vault, Teams và, chỉ với admin, nhóm Admin gồm Users, Teams, License; header có tên server, email người dùng, nút Lock và Sign out.
- [x] **AC2** User không phải admin mở thẳng `/admin/users` thì thấy trang "Admins only" và không có request nào tới `/api/admin/*` trả dữ liệu (403).
- [x] **AC3** Mỗi mục sidebar có URL riêng (`/vault`, `/teams`, `/admin/users`, `/admin/teams`, `/admin/license`); tải lại trang hay mở link trực tiếp đều về đúng màn sau khi mở vault.
- [x] **AC4** Trang Go SCR-AUTH-SETUP, SCR-AUTH-SIGNIN, SCR-AUTH-SIGNUP, SCR-AUTH-PASSWORD và SCR-PAIR-CONNECT dùng cùng stylesheet và design token (màu, chữ, khoảng cách, nút, ô nhập, thông báo lỗi) với console; stylesheet phục vụ từ cùng origin, không CDN.
- [x] **AC5** Màn Admin › License (SCR-ADMIN-LICENSE) nằm trong console, gọi API-ADMIN-LICENSE-GET/PUT/DELETE, hiện gói, số seat dùng/tối đa, hạn dùng và nguồn key; key đặt bằng `LICENSE_KEY` thì không sửa được và có ghi chú vì sao.
- [x] **AC6** Giao diện theo sáng/tối của hệ thống, không có thanh cuộn ngang ở bề rộng 360 px, và kiểm axe-core trên mọi màn console không có lỗi mức serious hay critical.
- [x] **AC7** Chuỗi hiển thị trên console có bản tiếng Anh và tiếng Việt; ngôn ngữ theo trình duyệt, đổi được ở header và nhớ qua lần tải lại.

## Implementation notes

- Router phía client nhẹ (không cần thư viện lớn); `isGoPath` thôi coi `GET /admin/*` là của Go, còn `/api/admin/*` vẫn của Go.
- Design token là CSS custom properties trong một file dùng chung cho `web/` và template Go (copy lúc build vào `web/dist`, Go link tới).

## Required tests

- Test component cho sidebar theo vai trò, router và i18n; e2e Playwright: điều hướng, AC2, AC6 (axe) ở cả hai theme.
