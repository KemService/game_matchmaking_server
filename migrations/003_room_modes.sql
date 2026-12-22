ALTER TABLE games
    ADD COLUMN auto_match_disabled BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN rooms_enabled BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN room_modes_json JSONB NOT NULL DEFAULT '[]'::jsonb;
