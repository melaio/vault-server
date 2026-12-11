# Báo cáo US-SH2.2.2 — Key hết hạn và thời gian gia hạn

Trạng thái: `review`. Đã tick AC1–AC4. Ngày 2026-12-11.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | `At` (`internal/license/service.go:52`) giữ `PlanTeam` và `seats` của key trong `[expiresAt, expiresAt + 14 ngày)` và đặt `grace: true`; `GracePeriod = 14 * 24 * time.Hour` (`service.go:18`). `TestAt` PASS (trước hạn, trong gia hạn, ngày gia hạn cuối); `TestServiceExpiry` PASS (`now = expiresAt + 1 ngày` → `team`, `grace=true`, 20 chỗ); contract `TestLicenseExpiry` PASS (PUT `TEST.20.-3` → `{"plan":"team","grace":true,"seats":20}`). |
| AC2 | Quá `expiresAt + 14 ngày`, `At` trả `PlanExpired` và `Seats = FreeSeats` (5); `TestAt` PASS (mốc `expiresAt + GracePeriod`), `TestServiceExpiry` PASS (`Seats()` = 5, `plan=expired`, `grace=false`), contract `TestLicenseExpiry` PASS (key `TEST.20.-20` → `plan:"expired"`, `seats:5`, chỗ thứ 6 nhận 402 `this server has reached its user limit…`). User đang có không bị chặn: đường kiểm chỗ chỉ nằm ở `takeSeat` cho các route tạo user mới; `TestSeatLimitOverLimit` PASS cho thấy đăng nhập, ghi, sync, ghép thiết bị, recovery và invite team vẫn 200 khi đã vượt giới hạn. |
| AC3 | `State` đọc lại key đã lưu và gọi `Current().Check` ở mỗi lần đọc, không cache; `Set` lưu key rồi trả `State` mới (`internal/license/service.go:163`). `TestServiceExpiry` PASS (sau khi key cũ hết hạn, `Set("later")` → `team`, 30 chỗ ngay); contract `TestLicenseExpiry` PASS (dán key mới 20 chỗ rồi mời user thứ 6 → 201, cùng process, không khởi động lại). |
| AC4 | `Service.Now` (`service.go:108`) trả `max(giờ hệ thống, license_clock đã lưu)`, không bao giờ lùi, lưu trong `server_meta` tối đa mỗi phút. `TestServiceClockBack` PASS: sau khi key hết hạn, lùi đồng hồ về `expiresAt - 365 ngày` vẫn ra `plan=expired`, `seats=5`, và `Now` ≥ `expiresAt + GracePeriod`. |

## Lệnh test và kết quả (2026-12-11)

| Lệnh | Kết quả |
|---|---|
| `go test ./internal/license -run 'TestAt|TestServiceExpiry|TestServiceClockBack|TestServiceKey' -count=1 -v` | 4 PASS, 0 FAIL |
| `go test ./internal/license -count=1` | ok |
| `go test ./test/contract -run 'TestLicenseExpiry' -count=1 -v` | 1 PASS (sqlite), 0 FAIL |
| `go test ./test/contract -run 'TestSeatLimitOverLimit' -count=1 -v` | 1 PASS (sqlite), 0 FAIL |
| `go test ./internal/web -run 'TestAdminLicensePage' -count=1 -v` | 1 PASS, 0 FAIL |

## Project checks (2026-12-11)

CI (`.github/workflows/ci.yml`) chạy `gofmt`, `go vet` và `go test -race`; chạy các bước đó trên phần story chạm:

| Lệnh | Kết quả |
|---|---|
| `gofmt -l .` | không in gì (sạch) |
| `go vet ./...` | exit 0 |
| `go test -race -count=1 ./internal/license` | `ok github.com/melaio/vault-server/internal/license 1.755s` |
| `go test -race -count=1 ./test/contract -run 'TestLicenseExpiry\|TestSeatLimitOverLimit'` | `ok github.com/melaio/vault-server/test/contract 3.109s` |

## Outside touches

- `test/contract/license_test.go` — contract test `TestLicenseExpiry` kiểm AC1–AC3 ở mức HTTP (plan/grace/seats trên API-ADMIN-LICENSE-GET, 402 khi hết chỗ và key mới có hiệu lực ngay); `## Required tests` chỉ yêu cầu unit test.
- `internal/license/service_test.go` — sửa căn cột gofmt trong `TestAt` (đã bị báo ở báo cáo US-SH2.1.2); không đổi hành vi hay test case.

## Ghi chú cho người duyệt

- Code và test của AC1–AC4 đã có trong working tree khi lượt này bắt đầu (lượt trước bị dừng trước khi ghi báo cáo); lượt này chạy lại toàn bộ test liên quan, ghi bằng chứng và tick AC.
- Không đổi schema, không đổi public API; `grace` và `expired` đã được mô tả ở `docs/api/API-ADMIN-LICENSE-GET.md` nên không cần sửa tài liệu.
