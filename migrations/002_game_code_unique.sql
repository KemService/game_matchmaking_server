-- migrations/002_game_code_unique.sql
-- Game Client gọi game bằng game_code, nên mã phải là chữ thường và duy nhất.
-- Chỉ thêm ràng buộc, không sửa dữ liệu: database có mã chữ hoa hoặc trùng phải được sửa trước.

BEGIN;

ALTER TABLE games ADD CONSTRAINT games_game_code_lowercase CHECK (game_code = lower(game_code));
CREATE UNIQUE INDEX games_game_code_uq ON games (game_code);

INSERT INTO schema_migrations (version) VALUES ('002_game_code_unique') ON CONFLICT (version) DO NOTHING;

COMMIT;
