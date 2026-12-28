# AGENTS.md

## Bảo mật & Git (Bắt buộc)
- **Tuyệt đối không commit hoặc đưa ra ngoài** file `.env`, secret, mật khẩu, private key, file dump DB hay build artifact (`bin/`, `dist/`, `node_modules/`). Đảm bảo `.gitignore` chặn đủ ngay từ đầu.
- **Không hardcode** secret, IP, domain hay logic riêng của một game; mọi cấu hình đi qua biến môi trường (khai báo mẫu trong `.env.example`).
- **Không in ra log hoặc trả về lỗi chi tiết** các dữ liệu nhạy cảm (password, cookie phiên, `MM_REGISTRATION_KEY`, `GAME_SERVER_SECRET`, `join_token`, stack trace nội bộ).
- **Chống lỗ hổng cơ bản:** Luôn dùng parameterized SQL (không nối chuỗi SQL), validate toàn bộ input từ client/HTTP/WebSocket, không dùng `user_id` từ client. Chỉ dùng `mmr` từ `user_data` do client gửi khi `AUTH_MODE=disabled`, sau khi kiểm tra định dạng.
- **Không chạy lệnh phá hủy** (`git reset --hard`, `git push --force`, xóa dữ liệu/volume production) khi chưa được hỏi xác nhận.

## Kỷ luật code
- **Tối giản (YAGNI):** Chỉ làm đúng phạm vi Phase 1 (MVP), không tự thêm tính năng ngoài đặc tả, không thêm thư viện bên thứ ba nếu thư viện chuẩn đã đủ, không sửa lan sang code không liên quan.
- **Không tự chế ngược đặc tả:** Không thêm cơ chế gia hạn/heartbeat định kỳ từ Game Logic Server.
- **An toàn runtime (Go):** Mọi lời gọi mạng/DB/Redis phải có `context.Context` kèm timeout; không bỏ qua lỗi im lặng (`_ = ...`).

## Phiên bản & schema
- Chưa có bản chính thức (bản beta không tính; bản chính thức đầu tiên là `1.1.0`): đổi schema bằng cách sửa thẳng `migrations/001_init.sql`, không thêm file, và ghi thay đổi vào `CHANGELOG.md`. Từ `1.1.0` trở đi không sửa migration cũ, thêm file đánh số tiếp theo.

## graphify

This project has a knowledge graph at graphify-out/ with god nodes, community structure, and cross-file relationships.

When the user types `/graphify`, use the installed graphify skill or instructions before doing anything else.

Rules:
- When graphify-out/graph.json exists, run `graphify query "<question>"` before your first grep, search or source-file read for a codebase question, and put this rule in every subagent prompt that explores code. Read raw files only for lines the graph or an earlier read already located. Use `graphify path "<A>" "<B>"` for relationships and `graphify explain "<concept>"` for focused concepts. These return a scoped subgraph, usually much smaller than GRAPH_REPORT.md or raw grep output.
- Dirty graphify-out/ files are expected after hooks or incremental updates; dirty graph files are not a reason to skip graphify. Only skip graphify if the task is about stale or incorrect graph output, or the user explicitly says not to use it.
- If graphify-out/wiki/index.md exists, use it for broad navigation instead of raw source browsing.
- Read graphify-out/GRAPH_REPORT.md only for broad architecture review or when query/path/explain do not surface enough context.
- After modifying code, run `graphify update .` to keep the graph current (AST-only, no API cost).
- A committed graphify-out/graph.json is rewritten whole on every build, so a large diff to it in a pull request is expected. Do not flag it as churn or suggest skipping the graph rebuild or its hooks.
