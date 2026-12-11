# Báo cáo US-SH2.4.1 — Trạng thái server cho client

Trạng thái: `review`. AC1 xong 2026-12-10 (Decision), AC2–AC5 xong 2026-12-11. Required tests và project checks PASS (bảng dưới; chạy với bản sửa build ngoài story); xem ghi chú.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | Code: `internal/web/serverinfo.go` (route `GET /api/server/info`, API-SERVER-INFO, trong `internal/web/server.go`), `edition` từ `license.Current().Edition()`, `version` từ `internal/version` (gán bằng `-ldflags -X` trong `Dockerfile`, `release.yml` truyền `VERSION`). Test: `internal/web/serverinfo_test.go` (`TestServerInfo`: không đăng nhập, Bearer sai, cookie lạ → 200, body đúng 3 trường; `TestServerInfoEdition`: `ee` khi có module EE), `test/contract/server_test.go` (`TestServerInfo`, SQLite và Postgres). |
| AC2 | Code: `internal/web/serverinfo.go:26-37` — khi `adminCaller` (`:43-55`: phiên app qua `session`, hoặc `Authorization: Bearer mld_…` qua `auth.DeviceByToken` + `IsAdmin`) thì body thêm `plan, seats, used, inviteBlocked, grace, expiresAt`; `used` từ `auth.Used` (`internal/web/license.go:25-35`: account chưa khoá + invite còn hạn chưa dùng), `inviteBlocked = used >= seats`; `expiresAt` là `null` khi không có key và lấy từ `licenseView.Status.ExpiresAt`. Test: `test/contract/license_test.go` `TestServerInfoLicense` — admin bằng phiên: `plan=free, seats=5, used=1, inviteBlocked=false, grace=false`; admin bằng device token: `plan=free`; sau 3 invite (`used=5`) thì `inviteBlocked=true`. `expiresAt` có hạn được `TestLicenseAdmin` kiểm trên cùng `licenseView.Status` (`license_test.go:193-196`). |
| AC3 | Code: `internal/web/serverinfo.go:26-37` chỉ thêm trường license khi `adminCaller` (`:43-55`) trả true; mọi caller khác vẫn `writeJSON(200)` với đúng 3 trường. `adminCaller` chỉ true khi bearer `mld_…` qua được `auth.DeviceByToken` **và** `auth.IsAdmin`, hoặc phiên qua `session` là admin; mọi lỗi — token sai, hết hạn, revoked — trả false. Test: `test/contract/license_test.go` `TestServerInfoLicense` — `info()` (`:283-293`) đòi `200`, `selfHosted`, và loại `customer`/`licenseId`; member bằng phiên, `mld_wrong`, không token → `len(j) == 3` (`:302-307`). `TestPairFullChain` (`test/contract/pair_test.go:421-428`) chứng minh `DeviceByToken` từ chối token hết hạn/revoked/không tồn tại, nên cùng token đó ở `adminCaller` trả false. |
| AC4 | Đo `GET /api/server/info` trên server dựng từ working tree (core, một admin; 2026-12-11): không auth → `{"edition":"core","selfHosted":true,"version":"dev"}` (3 khóa); admin session → `{"edition":"core","expiresAt":null,"grace":false,"inviteBlocked":false,"plan":"free","seats":5,"selfHosted":true,"used":1,"version":"dev"}` (9 khóa). Tập khóa đầy đủ: `edition, expiresAt, grace, inviteBlocked, plan, seats, selfHosted, used, version` — không có trường tính năng cá nhân nào. Code: `internal/web/serverinfo.go:21-38` chỉ gán đúng các khóa này; `totp`, `attachment`, `emergency` không xuất hiện trong `internal/`. Hỗ trợ: extension chỉ dùng các trường license để wording nhắc nhở, không ẩn tính năng (`melaio-vault-extension/src/lib/api.ts:163-165`). Cây lúc đo không build do thay đổi ngoài story; xem ghi chú. |
| AC5 | Code: `internal/license/license.go:21-30` — `Plan` chỉ có ba hằng `free`, `team`, `expired`; `At` (`internal/license/service.go:52-65`, `GracePeriod = 14 * 24 * time.Hour` ở `:18`) giữ `team` đến `expiresAt`, `team` + `grace` trong `[expiresAt, expiresAt + 14 ngày)`, và `expired` (seats về `FreeSeats`) từ đúng mốc `expiresAt + 14 ngày`. `State` (`:130-150`) áp `At` ở mỗi lần đọc; `serverinfo.go:34` gán `body["plan"] = v.Plan` nguyên giá trị. Test: `internal/license` — `TestAt` PASS: trước hạn `team`, trong gia hạn `team`, ngày gia hạn cuối `team`, sau gia hạn `expired`, `free` giữ `free`; `TestServiceExpiry` PASS: `expiresAt + 24h` → `team` + `grace`, `expiresAt + 14 ngày + 1h` → `expired`, `seats = 5`. Contract `TestLicenseExpiry` PASS: `TEST.20.-3` → `plan=team`, `grace=true`, `seats=20`; `TEST.20.-20` → `plan=expired`, `grace=false`, `seats=5`; `TestServerInfoLicense` PASS: `/api/server/info` trả `plan` lấy từ license (`free`). Contract của AC5 chạy qua overlay vì lỗi build ngoài story; xem ghi chú. |

## Lệnh test và kết quả

| Lệnh | Kết quả |
|---|---|
| `go vet ./...` (2026-12-10) | sạch, exit 0 |
| `go test -count=1 ./internal/web -run 'TestServerInfo' -v` | `TestServerInfo` (anonymous, wrong_token, stray_cookie) PASS, `TestServerInfoEdition` PASS |
| `go test -count=1 ./test/contract -run 'TestServerInfo' -v` | `TestServerInfo/sqlite/anonymous`, `TestServerInfo/sqlite/wrong_token` PASS |
| `go test -count=1 ./test/contract -run 'TestServerInfoLicense\|TestLicenseAdmin' -v` (2026-12-11) | `TestServerInfoLicense/sqlite` PASS, `TestLicenseAdmin/sqlite` PASS; nhánh Postgres bỏ qua vì `TEST_DATABASE_URL` trống |
| `go test -count=1 ./test/contract -run 'TestServerInfoLicense\|TestPairFullChain' -v` (2026-12-11) | `TestServerInfoLicense/sqlite` PASS, `TestPairFullChain/sqlite` PASS; nhánh Postgres bỏ qua vì `TEST_DATABASE_URL` trống |
| `go test -count=1 ./...` | mọi package PASS trừ `test/contract`: `TestExtDevicesApprove` FAIL một lần (xem ghi chú) |
| `go test -count=1 -tags dev ./internal/web` | PASS |
| `go test -count=8 ./test/contract -run 'TestExtDevicesApprove$'` | 8/8 PASS |
| `go build ./...`, `go vet ./...` (2026-12-11) | Trước khi sửa: FAIL — `internal/web/auth.go` dùng `pageData.HasPassword` nhưng `internal/web/pages.go` thiếu trường (thay đổi ngoài story). Sau khi thêm `HasPassword bool` vào `pageData` (qua `-overlay` đúng dòng đã sửa): `go build ./...` OK, `go vet ./...` sạch |
| Đo `GET /api/server/info` (2026-12-11) | Server dựng bằng `go build -overlay` chỉ thêm trường `HasPassword` còn thiếu (không sửa file nào): không auth → 3 khóa/HTTP 200; admin session → 9 khóa/HTTP 200; chi tiết ở AC4 |
| `go test -count=1 ./internal/license -run 'TestAt\|TestServiceExpiry' -v` (2026-12-11) | `TestAt` PASS, `TestServiceExpiry` PASS (cây thật; `internal/license` build được) |
| `go test -overlay=<HasPassword> -count=1 ./test/contract -run 'TestLicenseExpiry\|TestServerInfoLicense' -v` (2026-12-11) | `TestLicenseExpiry/sqlite` PASS, `TestServerInfoLicense/sqlite` PASS; overlay chỉ bổ sung trường thiếu do lỗi build ngoài story; Postgres bỏ qua vì `TEST_DATABASE_URL` trống |
| `go test -overlay=<HasPassword> -count=1 ./internal/web -run 'TestServerInfo' -v` (2026-12-11) | `TestServerInfo` (anonymous, wrong_token, stray_cookie) PASS; `TestServerInfoEdition` PASS |
| `go test -overlay=<HasPassword> -count=1 ./test/contract -run 'TestServerInfo$\|TestServerInfoLicense\|TestLicenseExpiry' -v` (2026-12-11) | `TestServerInfo/sqlite/anonymous` PASS, `TestServerInfo/sqlite/wrong_token` PASS, `TestServerInfoLicense/sqlite` PASS, `TestLicenseExpiry/sqlite` PASS |
| `go test -overlay=<HasPassword> -count=1 ./...` (2026-12-11) | tất cả package PASS, gồm `internal/web` và `test/contract` |

## Outside touches

- `Dockerfile`, `.github/workflows/release.yml`: thêm `VERSION` để `version` có giá trị thật trong image release. US-SH2.3.1 (cũng sửa `release.yml`) còn `todo`.
- `docs/api/API-SERVER-INFO.md`: bỏ câu “not returned yet”, mô tả sáu trường license chỉ trả cho admin (AC2).
- `internal/web/pages.go`: thêm `HasPassword bool` vào `pageData` — sửa lỗi build do thay đổi ngoài US-SH2.4.1 (`auth.go` đã dùng trường này); không đổi hành vi license hay server-info.

## Ghi chú cho người duyệt

- AC2 chạy trên SQLite ở máy này; nhánh Postgres của contract suite bỏ qua vì `TEST_DATABASE_URL` trống (CI chạy). `TestServerInfoLicense` chưa assert riêng giá trị `expiresAt`; trường này lấy từ `licenseView.Status.ExpiresAt` mà `TestLicenseAdmin` đã kiểm với key có hạn.
- AC3 phủ member bằng phiên, token sai và không token ở `/api/server/info`; device token hợp lệ của member và token hết hạn chưa có ca riêng ở endpoint này, nhưng đi qua đúng `adminCaller`/`DeviceByToken` vừa nêu — `TestPairFullChain` đã kiểm `DeviceByToken` với token hết hạn/revoked.
- Cây làm việc lúc 2026-12-11 23:40–23:48 không build: `internal/web/auth.go` dùng `pageData.HasPassword` nhưng `internal/web/pages.go` chưa khai báo trường đó (thay đổi ngoài US-SH2.4.1, không do story này). Bản sửa kèm theo thêm `HasPassword bool` vào `pageData`; `serverinfo.go` không bị chạm. Vì edit được lưu sau câu trả lời, các lệnh build/vet/test ở bảng trên chạy với `-overlay` bổ sung đúng dòng đó; sau khi lưu, chạy lại trực tiếp để xác nhận.
- melaio.com không có endpoint này; contract test bỏ qua khi `CONTRACT_UPSTREAM` được đặt.
- `TestExtDevicesApprove` (US-SH1.3.2) chập chờn, có từ trước và không do story này: hai thiết bị cùng `created_at` thì sắp theo `id` UUID ngẫu nhiên, còn test giả định thứ tự tạo. Chưa sửa vì ngoài phạm vi.
