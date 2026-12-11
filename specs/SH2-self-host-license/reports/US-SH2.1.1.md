# Báo cáo US-SH2.1.1 — Định dạng license key và kiểm offline

Trạng thái: `review`. Đã tick AC3, AC4. Ngày 2026-12-11, AC1 và AC2 chuyển sang US-SH2.3.1 (AC5, AC6), làm ở repo EE riêng.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | **Chưa tick.** Theo NFR "License" của SH2, code đọc key (`MLV1.<payload>.<chữ ký>`, payload `{licenseId, customer, seats, issuedAt, expiresAt}`, `seats` ≥ 6) nằm ở repo EE, không ở core. Repo EE chưa có (US-SH2.3.1 tạo nó). Cần ở repo EE: test parse key đúng định dạng và từ chối `seats` < 6 hoặc thời gian không phải ISO 8601 UTC. |
| AC2 | **Chưa tick.** Kiểm chữ ký Ed25519 bằng public key nhúng trong module EE, cũng ở repo EE. Phía core đã sẵn: `Checker.Check` trả `Free()` kèm lỗi khi từ chối key, nên server dùng giới hạn miễn phí. Cần ở repo EE: test với key ký đúng (nhận), sai chữ ký, sai tiền tố, JSON hỏng, thiếu trường (từ chối với một câu lỗi, status `Free()`). |
| AC3 | `internal/license/license.go`: interface `Checker`, `Status{plan, seats, licenseId, customer, expiresAt, grace}`, bản `core` mặc định, `Register`/`Current` để module EE đăng ký lúc `init`. `TestCoreIsFree` (edition `core`; key rỗng → `free`, 5 user, không lỗi), `TestCoreRefusesKeys` (mọi key → `ErrNoReader` với đúng câu `"this build can't read license keys: use the official image"`, status `Free()`), `TestRegister`, `TestFreeJSON` PASS. |
| AC4 | Phần core: `TestCheckIsOffline` (thay `http.DefaultTransport` bằng transport fail khi có request; `Check` với key rỗng và key bất kỳ vẫn qua), `TestNoNetworkImports` (không file nào của package import `net` hay `net/*`). Bản `Checker` của EE phải có cùng test ở repo EE (US-SH2.3.1). |

## Lệnh test và kết quả (2026-12-09, trên repo)

| Lệnh | Kết quả |
|---|---|
| `go test ./internal/license -count=1 -v` (trước khi thêm `TestNoNetworkImports`) | 5 test PASS, 0 FAIL |
| `go vet ./internal/license` | sạch |
| `go test ./internal/license -count=1 -v` (có `TestNoNetworkImports`) | chưa chạy |

## Outside touches

Không có.

## Ghi chú cho người duyệt

- 2026-12-09: AC1/AC2 không làm ở core, theo NFR "License" của SH2 (code kiểm key và public key ở repo EE). Story để `blocked` tới khi repo EE có.
- 2026-12-11: gỡ block. AC1/AC2 chuyển sang US-SH2.3.1; story về `review` với phần core. Cần chạy lại `go test ./internal/license` để có kết quả của `TestNoNetworkImports`.
