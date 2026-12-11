---
id: US-SH2.2.2
title: Key hết hạn và thời gian gia hạn
fr: FR-SH2.2
persona: USER
priority: M
status: done
after: [US-SH2.2.1]
touches: [internal/license, test/contract]
---
# US-SH2.2.2 — Key hết hạn và thời gian gia hạn

## User story

Là admin, tôi muốn có thời gian gia hạn khi quên gia hạn key, và khi hết hẳn thì team vẫn dùng được vault, chỉ không thêm người được.

## Acceptance criteria

- [x] **AC1** Từ `expiresAt` đến `expiresAt + 14 ngày`, server vẫn dùng `seats` của key, và trạng thái license có `grace: true`.
- [x] **AC2** Sau 14 ngày gia hạn, server dùng giới hạn miễn phí (5 user) cho việc thêm user mới; trạng thái có `plan: "expired"`. Các user đang có vẫn làm được mọi việc ở AC4 của US-SH2.2.1.
- [x] **AC3** Dán một key mới còn hạn thì giới hạn mới có hiệu lực ngay, không cần khởi động lại server.
- [x] **AC4** Đồng hồ máy lùi về trước `issuedAt` không làm key được tính là còn hạn lâu hơn `expiresAt`: thời điểm kiểm là giá trị lớn nhất giữa giờ hệ thống và lần kiểm gần nhất đã lưu trong DB.

## Required tests

- Unit test với đồng hồ giả: trước hạn, trong 14 ngày gia hạn, sau gia hạn, và đồng hồ bị lùi.
