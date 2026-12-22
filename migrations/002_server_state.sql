BEGIN;
LOCK TABLE game_servers IN ACCESS EXCLUSIVE MODE;
-- Apply only after the operator clears legacy server registrations.
DO $$
BEGIN
 IF EXISTS (SELECT 1 FROM game_servers) THEN
  RAISE EXCEPTION 'Clear legacy server registrations before applying 002_server_state';
 END IF;
END $$;
ALTER TABLE game_servers
 DROP COLUMN IF EXISTS source,
 DROP CONSTRAINT game_servers_status_check,
 ALTER COLUMN status SET DEFAULT 'offline',
 ADD CONSTRAINT game_servers_status_check CHECK (status IN ('online','offline')),
 ADD COLUMN IF NOT EXISTS is_approved boolean NOT NULL DEFAULT false;
INSERT INTO schema_migrations (version) VALUES ('002_server_state') ON CONFLICT (version) DO NOTHING;
COMMIT;
