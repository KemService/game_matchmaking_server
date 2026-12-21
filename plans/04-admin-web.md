# Bước 04 — admin-web

**Trạng thái:** Hoàn thành

**Phụ thuộc:** bước 03, để có contract API mà giao diện gọi.

**Mục tiêu:** xây SPA quản trị bằng React, TypeScript và Vite, phục vụ qua Nginx và proxy API sang `admin-api`.

## Tài liệu tham chiếu

- [docs/DESIGN.md](../docs/DESIGN.md), mục 9
- [docs/API_CONTRACTS.md](../docs/API_CONTRACTS.md), mục 5
- [docs/DATABASE_AND_CONFIG.md](../docs/DATABASE_AND_CONFIG.md), mục 2.1
- [docs/IMPLEMENTATION_PLAN.md](../docs/IMPLEMENTATION_PLAN.md), bước 4

## File cần tạo

| File | Trách nhiệm |
|---|---|
| `web/admin/package.json` | Script `dev`, `build`, `preview`. Dependency React, React DOM, TypeScript, Vite. Router phía client dùng thư viện nhỏ hoặc tự chuyển route nếu đủ gọn. |
| `web/admin/tsconfig.json`, `web/admin/vite.config.ts`, `web/admin/index.html` | Cấu hình build. Dev server proxy `/api` tới admin-api nếu chạy ngoài Docker. |
| `web/admin/src/main.tsx` | Khởi động ứng dụng và khai báo route. |
| `web/admin/src/api/client.ts` | `fetch` với `credentials: "same-origin"` và header `X-Requested-With: XMLHttpRequest`. Đọc envelope lỗi. Gặp `401` thì chuyển về `/login`, trừ chính request login. |
| `web/admin/src/api/types.ts` | Kiểu `AdminUser`, `Game`, `Mode`, `RegistrationKey`, `GameServer`, `HealthResult`, overview, audit log, danh sách phân trang. |
| `web/admin/src/pages/Login.tsx` | Route `/login`. |
| `web/admin/src/pages/Overview.tsx` | Route `/`, tự làm mới mỗi 5 giây. |
| `web/admin/src/pages/Games.tsx` | Route `/games`. |
| `web/admin/src/pages/GameDetail.tsx` | Route `/games/:gameId`, form game, danh sách mode, tab Registration Keys, tab máy chủ của game. |
| `web/admin/src/pages/Servers.tsx` | Route `/servers`. |
| `web/admin/src/pages/AuditLogs.tsx` | Route `/audit-logs`. |
| `web/admin/src/pages/ChangePassword.tsx` | Route `/account/password`. |
| `web/admin/src/components/` | Layout, menu, bảng, hộp thoại, thông báo lỗi. Chỉ tách component được dùng lại. |
| `web/admin/src/styles.css` | Giao diện gọn, đọc được trên desktop. |
| `web/admin/nginx.conf` | Nội dung theo IMPLEMENTATION_PLAN bước 4. |
| `web/admin/Dockerfile` | Multi-stage: build Vite, copy `dist` vào `nginx:1.27-alpine`. |
| `web/admin/.dockerignore` | Bỏ `node_modules` và `dist`. |

## Trang

Giao diện mặc định bằng tiếng Việt. Mọi dữ liệu lấy từ `/api/admin/*`. Khi thao tác thất bại, hiển thị `error.message`.

| Route | Nội dung |
|---|---|
| `/login` | Form `username`, `password`, thông báo lỗi. |
| `/` | Số người đang chờ theo game/mode/region, số máy chủ theo trạng thái, máy chủ đang cooldown, số trận đã tạo. |
| `/games` | Bảng game, trạng thái, số mode, tạo, sửa, xóa, bật/tắt. |
| `/games/:gameId` | Sửa game và mode. Tab key: tạo, liệt kê, thu hồi. Key mới hiện một lần trong hộp thoại có nút copy. Tab máy chủ của game. |
| `/servers` | Lọc `game_id`, `region`, `status`, `source`. Thêm thủ công, sửa, đổi trạng thái, duyệt `pending`, ping, xóa. Hiện health gần nhất và cooldown. |
| `/audit-logs` | Bảng có bộ lọc và phân trang. |
| `/account/password` | Đổi mật khẩu. Có đăng xuất trên layout. |

`super_admin` và `operator` dùng cùng các chức năng quản lý game, key, máy chủ, overview và audit. Phase 1 không có trang quản lý tài khoản admin.

## Kiểm tra form mode phía client

- Các trường số nguyên đúng kiểu.
- Giá trị nằm trong khoảng của JSON Schema.
- `max_mmr_range >= initial_mmr_range`.
- `team_count * players_per_team <= 200`.
- `mode_id` đúng định dạng và không trùng.

Lỗi từ API vẫn được hiển thị, kể cả khi client đã kiểm tra trước.

## Nginx

```nginx
server {
    listen 80;
    server_name _;
    root /usr/share/nginx/html;
    index index.html;

    location = /healthz {
        access_log off;
        return 200 "ok\n";
    }

    location /api/ {
        proxy_pass http://admin-api:8082;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 30s;
    }

    location / {
        try_files $uri $uri/ /index.html;
    }
}
```

`location /api/` chuyển cả `/api/admin/*` và `/api/internal/*`.

## Điều kiện hoàn thành

- [x] Đủ 7 route trong bảng trang.
- [x] Request API gửi cookie và header chống CSRF.
- [x] `401` đưa người dùng về `/login`.
- [x] Key mới chỉ hiện trong hộp thoại lúc tạo.
- [x] Nginx phục vụ SPA và proxy `/api/`.
- [x] `npm run build` trong `web/admin` thành công.

## Kiểm tra

```sh
cd web/admin
npm install
npm run build
```
