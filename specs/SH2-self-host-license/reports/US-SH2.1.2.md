# Báo cáo US-SH2.1.2 — Admin dán và xem license

Trạng thái: `review`. Đã tick AC1–AC4, ngày 2026-12-11.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | `GET /admin/license` (SCR-ADMIN-LICENSE; route trong `internal/web/server.go`, handler `adminLicensePage` và template `licenseHTML` trong `internal/web/pages.go`) hiện `plan`, `used / seats`, `customer`, `licenseId`, ngày hết hạn; `newLicensePage` (`internal/web/license.go`) cảnh báo khi còn ≤ 30 ngày, đang trong 14 ngày gia hạn, hoặc đã hết hạn. Test `internal/web/license_test.go`: `TestLicensePageWarning` (far/soon/grace/expired, kiểm cả ngày `Expires`) và `TestAdminLicensePage` (admin + `LICENSE_KEY`: HTML có `team`, `1 / 20`, customer, license id, ngày hết hạn, `id="warning"`, và dòng "The key comes from the LICENSE_KEY setting"). |
| AC2 | `GET /api/admin/license` (API-ADMIN-LICENSE-GET, `internal/web/license.go`) trả `licenseView` = `license.Status` + `used` + `source`; `source` là `env` / `admin` / `none` từ `license.Service.State` (`internal/license/service.go`). Contract `test/contract/license_test.go` `TestLicenseAdmin`: không key → `plan=free, seats=5, used=1, source=none, grace=false`; sau PUT → `plan=team, seats=20, licenseId=lic-test, customer=Example Co, expiresAt` có mặt; member → `403 "only an admin can do that"`; không session → `401`. `TestLicenseFromEnv`: `source=env`. |
| AC3 | `PUT /api/admin/license` (API-ADMIN-LICENSE-PUT) → `license.Service.Set`: `Checker.Check` trước, chỉ `setMeta("license_key")` khi key qua, rồi trả trạng thái mới. Key sai → `*license.KeyError` → 400 với câu của Checker, key cũ còn nguyên. Contract `TestLicenseAdmin`: key sai `400 "that license key isn't valid"`, GET sau đó vẫn `seats=20`; key hợp lệ `200` và mời được user thứ 6. |
| AC4 | `DELETE /api/admin/license` (API-ADMIN-LICENSE-DELETE) → `license.Service.Clear`: xoá `server_meta.license_key`, trả `free` (`seats=5`, `source=none`). Khi có `LICENSE_KEY`: `State` đọc env trước DB; `Set`/`Clear` trả `ErrSetByEnv` → 409. Contract `TestLicenseAdmin` (DELETE → free) và `TestLicenseFromEnv` (`source=env`; PUT/DELETE → `409 "the license is set by LICENSE_KEY"`). |

## Lệnh test và kết quả (2026-12-11)

| Lệnh | Kết quả |
|---|---|
| `gofmt -l .` | 2 file lệch căn cột, không do story này sửa: `internal/license/service_test.go` (trong `TestAt`, của US-SH2.2.2) và `internal/pair/recovery.go` (struct `RecoveryInfo`, của P116). File story sửa/thêm (`internal/web/license.go`, `internal/web/license_test.go`) sạch. |
| `go vet ./...` | sạch, exit 0 |
| `go vet -tags dev ./internal/web` | sạch, exit 0 |
| `go test -race -count=1 ./internal/license -v` | 10/10 PASS — `ok github.com/melaio/vault-server/internal/license 1.744s` |
| `go test -race -count=1 ./internal/web -run 'TestLicensePageWarning\|TestAdminLicensePage' -v` | 2/2 PASS (4 subtest của `TestLicensePageWarning` + `TestAdminLicensePage`) — `ok github.com/melaio/vault-server/internal/web 1.804s` |
| `go test -race -count=1 ./test/contract -run 'TestLicenseAdmin\|TestLicenseFromEnv\|TestLicenseExpiry' -v` | 3/3 PASS trên SQLite (`/sqlite` cho cả ba) — `ok github.com/melaio/vault-server/test/contract 2.652s` |

Required tests của story: contract `TestLicenseAdmin` (GET/PUT/DELETE với key hợp lệ, key sai, member nhận `403`) và `TestLicenseFromEnv` (có `LICENSE_KEY`: `source=env`, PUT/DELETE nhận `409`) — cả hai PASS. Các lần chạy trên đều trên file đã lưu xuống đĩa, không dùng overlay.

Postgres của contract suite chạy trong CI qua `TEST_DATABASE_URL` (`go test -race -p 1 -count=1 ./internal/store ./test/contract`); máy này không đặt biến nên lượt chạy trên chỉ có SQLite.

## Outside touches

- `test/contract/license_test.go` — contract test bắt buộc của story: GET/PUT/DELETE với key hợp lệ, key sai, người không phải admin và khi có `LICENSE_KEY`.
- `docs/api/API-ADMIN-LICENSE-GET.md`, `API-ADMIN-LICENSE-PUT.md`, `API-ADMIN-LICENSE-DELETE.md`, `API-ADMIN-LICENSE-FORM.md` — Implementation notes: mỗi endpoint mới có tài liệu trong `docs/api/`.
- `README.md`, `.env.example` — Implementation notes: thêm `LICENSE_KEY` (đã có sẵn, không phải sửa trong lượt này).

## Ghi chú cho người duyệt

- Bỏ `internal/admin` khỏi `touches`: thư mục này không tồn tại; trang và API admin nằm trong `internal/web`, phần license trong `internal/license`.
- `GET` bỏ các trường trống khi không có key (`licenseId`, `customer`, `expiresAt`), thay vì trả chuỗi rỗng/ngày zero; tài liệu API ghi rõ điều này.
