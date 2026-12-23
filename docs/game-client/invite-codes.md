# Nhập mã mời

[← Phát triển Game Client](../game-client.md)

Mã gồm 8 đến 18 ký tự ASCII, chỉ dùng chữ cái và chữ số. Ví dụ `C00AK7M2` có tiền tố `C`, bộ đếm `00A` và hậu tố ngẫu nhiên `K7M2`. Phần bộ đếm dài thêm khi cần. Client kiểm tra ký tự hợp lệ và chuyển mã sang chữ hoa trước khi đọc tiền tố:

| Tiền tố | Lệnh WebSocket |
| --- | --- |
| `C` | `join_custom_match` |
| `T` | `join_team_match` |

Gửi cả `game_id` và `invite_code` với lệnh đã chọn. Mã mời theo định dạng cũ hết hiệu lực. Phòng Custom Match công khai vẫn có thể tham gia qua `custom_match_id`.
