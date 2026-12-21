# AGENTS.md

## Nguồn chuẩn
- Bám đúng đặc tả trong `docs/` (`DESIGN.md`, `API_CONTRACTS.md`, `DATABASE_AND_CONFIG.md`, `IMPLEMENTATION_PLAN.md`), `proto/user_auth.proto` và `.env.example`.
- Không tự đổi tên trường JSON, endpoint, mã lỗi, tên bảng SQL hay biến môi trường.

## Bảo mật & Git (Bắt buộc)
- **Tuyệt đối không commit hoặc đưa ra ngoài** file `.env`, secret, mật khẩu, private key, file dump DB hay build artifact (`bin/`, `dist/`, `node_modules/`). Đảm bảo `.gitignore` chặn đủ ngay từ đầu.
- **Không hardcode** secret, IP, domain hay logic riêng của một game; mọi cấu hình đi qua biến môi trường (khai báo mẫu trong `.env.example`).
- **Không in ra log hoặc trả về lỗi chi tiết** các dữ liệu nhạy cảm (password, cookie phiên, `MM_REGISTRATION_KEY`, `GAME_SERVER_SECRET`, `join_token`, stack trace nội bộ).
- **Chống lỗ hổng cơ bản:** Luôn dùng parameterized SQL (không nối chuỗi SQL), validate toàn bộ input từ client/HTTP/WebSocket, không tin `user_id`/`mmr` từ client.
- **Không chạy lệnh phá hủy** (`git reset --hard`, `git push --force`, xóa dữ liệu/volume production) khi chưa được hỏi xác nhận.

## Kỷ luật code
- **Tối giản (YAGNI):** Chỉ làm đúng phạm vi Phase 1 (MVP), không tự thêm tính năng ngoài đặc tả, không thêm thư viện bên thứ ba nếu thư viện chuẩn đã đủ, không sửa lan sang code không liên quan.
- **Không tự chế ngược đặc tả:** Không thêm cơ chế gia hạn/heartbeat định kỳ từ Game Logic Server.
- **An toàn runtime (Go):** Mọi lời gọi mạng/DB/Redis phải có `context.Context` kèm timeout; không bỏ qua lỗi im lặng (`_ = ...`).