---
id: US-SH3.4.1
title: Màn Teams cho thành viên
fr: FR-SH3.4
persona: USER
priority: M
status: done
after: [US-SH3.1.1]
touches: [web/src, web/test]
---
# US-SH3.4.1 — Màn Teams cho thành viên

## User story

Là owner hoặc admin của một team, tôi muốn tạo team, mời người, đặt quyền và Confirm thành viên trên giao diện, thay vì phải gọi API.

## Acceptance criteria

- [x] **AC1** Màn SCR-TEAMS-LIST liệt kê team của tôi với vai trò, số thành viên và chấm báo khi có thành viên chờ Confirm; nút New team tạo team (API-TEAM-CREATE), còn khoá team đầu tiên do extension hoặc Melaio One tạo và bọc (xem Decisions); lời mời gửi tới tôi hiện ở đầu màn với nút Accept (theo id lời mời).
- [x] **AC2** Màn SCR-TEAMS-DETAIL có tab Members (email, vai trò, trạng thái Confirmed/Waiting), Invites và Settings; owner đổi vai trò của thành viên khác (member/admin/owner, API-TEAM-MEMBER-ROLE) ngay trong console — chữ ký endorsement để ký khoá team vẫn do extension Melaio hoặc Melaio One thêm; owner/admin gỡ thành viên, mời theo email và thu hồi lời mời (API-TEAM-INVITE-REVOKE); member chỉ xem, không thấy nút sửa.
- [x] **AC3** Thành viên chờ hiện fingerprint 26 ký tự để đối chiếu và lời dẫn Confirm trong extension hoặc Melaio One (cần signing key, P114); hàng chuyển sang Confirmed khi màn tải lại dữ liệu.
- [x] **AC4** Settings cho owner đổi tên, bật/tắt auto-confirm và xoá team (gõ lại tên team để xác nhận); sau khi gỡ thành viên hoặc khi server đánh dấu cần xoay khoá, màn hiện lời nhắc xoay khoá trong extension hoặc Melaio One.
- [x] **AC5** Mọi lỗi server (403, 402, 409) hiện đúng câu lỗi ở chỗ thao tác, và không màn nào gửi khoá chưa bọc hay plaintext lên server (test bắt request).

## Required tests

- Test component với API giả cho AC1–AC5; e2e hai người dùng: owner tạo team, mời, người kia Accept, owner Confirm, người kia thấy mục team.
