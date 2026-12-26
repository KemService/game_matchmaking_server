package postgres

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"log/slog"
	"time"
)

func (r *Repo) ReserveServerSecret(ctx context.Context, id, candidate string) (*GameServer, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return scanGameServer(r.db.Pool.QueryRow(ctx, `UPDATE game_servers
 SET server_secret=coalesce(server_secret,$2)
 WHERE server_id=$1 AND (verification_code <> '' OR verified_at IS NOT NULL) RETURNING `+gameServerColumns, id, candidate))
}

func (r *Repo) VerifyServer(ctx context.Context, id string, timeout time.Duration, send func(context.Context, *GameServer) error) (*GameServer, error) {
	ctx, cancel := withTimeout(ctx, timeout+defaultTimeout)
	defer cancel()
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() {
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultTimeout)
		defer cancel()
		if err := tx.Rollback(rollbackCtx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			slog.Warn("rollback server verification failed")
		}
	}()
	s, err := scanGameServer(tx.QueryRow(ctx, `SELECT `+gameServerColumns+` FROM game_servers WHERE server_id=$1 FOR UPDATE`, id))
	if err != nil {
		return nil, err
	}
	if !s.Verified {
		if err := send(ctx, s); err != nil {
			return nil, err
		}
		s, err = scanGameServer(tx.QueryRow(ctx, `UPDATE game_servers
  SET verified_at=now(), verification_code='', is_approved=true, is_online=true, updated_at=now()
  WHERE server_id=$1 RETURNING `+gameServerColumns, id))
	} else if !s.IsApproved {
		s, err = scanGameServer(tx.QueryRow(ctx, `UPDATE game_servers SET is_approved=true, updated_at=now() WHERE server_id=$1 RETURNING `+gameServerColumns, id))
	}
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (r *Repo) SetRegisteredServerStatus(ctx context.Context, secret string, online bool) (*GameServer, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return scanGameServer(r.db.Pool.QueryRow(ctx, `UPDATE game_servers SET is_online=$2, unresponsive=NOT $2,
 unresponsive_since=CASE WHEN $2 THEN NULL ELSE COALESCE(unresponsive_since, now()) END,
 last_registered_at=CASE WHEN $2 THEN clock_timestamp() ELSE last_registered_at END,
 updated_at=now()
 WHERE server_secret=$1 AND verified_at IS NOT NULL RETURNING `+gameServerColumns, secret, online))
}

func (r *Repo) ServerSecret(ctx context.Context, id string) (string, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	var secret string
	err := r.db.Pool.QueryRow(ctx, `SELECT coalesce(server_secret,'') FROM game_servers WHERE server_id=$1`, id).Scan(&secret)
	return secret, mapError(err)
}

func (r *Repo) DeregisterGameServer(ctx context.Context, secret string) (string, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	var id string
	err := r.db.Pool.QueryRow(ctx, `DELETE FROM game_servers WHERE server_secret=$1 AND verified_at IS NOT NULL RETURNING server_id`, secret).Scan(&id)
	return id, mapError(err)
}

// ServerIDBySecret trả về máy chủ đã xác thực đang giữ secret.
func (r *Repo) ServerIDBySecret(ctx context.Context, secret string) (string, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	var id string
	err := r.db.Pool.QueryRow(ctx, `SELECT server_id FROM game_servers WHERE server_secret=$1 AND verified_at IS NOT NULL`, secret).Scan(&id)
	return id, mapError(err)
}
