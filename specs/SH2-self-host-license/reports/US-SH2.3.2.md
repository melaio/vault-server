# Báo cáo US-SH2.3.2 — Công cụ ký license key

Trạng thái: `review`. Đã tick AC1–AC3. Ngày 2026-12-11.

## Bằng chứng theo AC

| AC | Bằng chứng |
|---|---|
| AC1 | Repo EE `cmd/licensegen/main.go`: `licensegen --customer <tên> --seats <n> --months <m>`, đọc private key từ `LICENSE_SIGNING_KEY` (dự phòng `LICENSE_SIGNING_KEY_FILE`), ký bằng `checker.Sign` ra key `MLV1.<payload base64url>.<chữ ký base64url>` (định dạng US-SH2.3.1 AC5). `TestRefusedRuns` PASS: thiếu biến → exit 1, stderr `licensegen: set LICENSE_SIGNING_KEY …`; `--seats 5` → exit 1, stderr `licensegen: --seats must be at least 6`; mỗi ca đúng một dòng, không in key. |
| AC2 | `TestRoundTrip` PASS: key do `run()` của licensegen ký được `checker.CheckWith` nhận (`plan=team`, `seats=20`, `customer=Acme`, `licenseId` bắt đầu `lic_`, `expiresAt` đúng 12 tháng sau `issuedAt`); chạy lần hai cho `licenseId` khác. `CheckWith` dùng đúng hàm `verify` mà image ee dùng qua `checker.Check`, chỉ khác nguồn public key; private key thật không nằm trong repo nên test dùng cặp khoá sinh tại chỗ. |
| AC3 | `TestKeypair` PASS: `licensegen keypair` exit 0, stdout là seed Ed25519 base64 (32 byte), stderr là public key khớp, thư mục làm việc tạm rỗng sau khi chạy (không ghi file). |

## Lệnh test và kết quả (2026-12-11)

| Lệnh (repo `melaio-vault-server-ee`) | Kết quả |
|---|---|
| `go test -count=1 ./cmd/licensegen ./checker` | `ok github.com/melaio/vault-server-ee/cmd/licensegen 1.047s`, `ok github.com/melaio/vault-server-ee/checker 1.349s` |
| `go test -count=1 -v ./cmd/licensegen` | 4/4 test PASS (TestRoundTrip, TestKeyFromFile, TestRefusedRuns với 5 subtest, TestKeypair), 0 FAIL |
| `go test -count=1 -v ./checker` | 14/14 test PASS (36 subtest), 0 FAIL |
| `gofmt -l .` và `go vet ./...` | không in gì |
| Chạy tay `--seats 5` và thiếu `LICENSE_SIGNING_KEY` | exit 1, một dòng lỗi mỗi ca |

## Ghi chú cho người duyệt

- `cmd/licensegen` nằm ở repo `melaio-vault-server-ee`, đúng câu "nằm trong repo EE" của AC1; story này tick AC và ghi bằng chứng. Không có thay đổi ngoài `touches`.
- `keypair` in thêm public key ra stderr để ghi vào `checker/signing.pub` (theo README); AC3 chỉ đòi private key ở stdout và không ghi file.
- Repo EE chưa có commit nào; toàn bộ working tree đang untracked.
