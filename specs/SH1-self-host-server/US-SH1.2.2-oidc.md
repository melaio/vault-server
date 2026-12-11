---
id: US-SH1.2.2
title: Đăng nhập bằng OIDC
fr: FR-SH1.2
persona: USER
priority: S
status: done
after: [US-SH1.2.1]
touches: [internal/auth/oidc, internal/web, internal/auth, internal/config, test/contract, docs/api, go.mod, go.sum, README.md, .env.example, CHANGELOG.md]
---
# US-SH1.2.2 — Đăng nhập bằng OIDC

> **Bỏ 2026-12-11.** Server tự host không còn đăng nhập OIDC (xem Decision trong `spec.md`); story này giữ lại làm lịch sử, các AC dưới đây không còn áp dụng.

## User story

Là thành viên của một team đã có IdP (Google, Keycloak, Authentik…), tôi muốn đăng nhập bằng SSO, để khỏi phải nhớ thêm một mật khẩu.

## Acceptance criteria

- [x] **AC1** Khi đặt `OIDC_ISSUER`, `OIDC_CLIENT_ID` và `OIDC_CLIENT_SECRET`, trang đăng nhập có nút "Sign in with `OIDC_NAME`". Luồng dùng authorization code với PKCE, `state` và `nonce`; callback là `PUBLIC_URL/auth/oidc/callback` (API-AUTH-OIDC-START, API-AUTH-OIDC-CALLBACK).
- [x] **AC2** ID token được kiểm chữ ký (qua JWKS lấy từ discovery), `iss`, `aud`, `exp` và `nonce`. Chỉ một điều sai là quay về trang đăng nhập kèm câu lỗi, không tạo phiên.
- [x] **AC3** Tài khoản gắn theo `(issuer, sub)`. Lần đầu: nếu `email_verified` và email trùng một tài khoản local thì gắn vào tài khoản đó; nếu không và `OIDC_AUTO_SIGNUP=true` thì tạo tài khoản mới; còn lại thì từ chối kèm câu giải thích.
- [x] **AC4** Phiên tạo từ OIDC dùng được y như phiên local cho `/app/sign-in` và `/extension/connect`.
- [x] **AC5** Không cấu hình OIDC thì không có nút, và `/auth/oidc/*` trả 404.

## Implementation notes

- Dùng `github.com/coreos/go-oidc` và `golang.org/x/oauth2`, không tự viết phần kiểm JWT.

## Required tests

- Test tích hợp với một IdP giả (mock issuer + JWKS): luồng đúng, sai `nonce`, token hết hạn, email chưa xác minh.

## Decisions

- 2026-12-09 · AC4 của US-SH1.2.2 nói phiên OIDC phải dùng được cho `/app/sign-in` và `/extension/connect`. Nhưng `/extension/connect` thuộc US-SH1.3.1 (đang todo), chưa có route nào. Chứng minh AC4 thế nào? → Chứng minh qua s.session
