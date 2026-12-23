ALTER TABLE games ADD COLUMN IF NOT EXISTS team_match_modes_json JSONB NOT NULL DEFAULT '[]'::jsonb;
