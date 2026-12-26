package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	// ErrNotFound được trả về khi bản ghi không tồn tại.
	ErrNotFound = errors.New("postgres: not found")
	// ErrConflict được trả về khi vi phạm ràng buộc duy nhất hoặc khóa ngoại.
	ErrConflict = errors.New("postgres: conflict")
)

// Page là tham số phân trang: page bắt đầu từ 1, page_size mặc định 20, tối đa 100.
type Page struct {
	Page     int
	PageSize int
}

func (p Page) normalize() (page, size, offset int) {
	page = p.Page
	if page < 1 {
		page = 1
	}
	size = p.PageSize
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	offset = (page - 1) * size
	return page, size, offset
}

// AdminUser là một dòng của bảng admin_users.
type AdminUser struct {
	ID           string
	Username     string
	DisplayName  string
	Email        string
	PasswordHash string
	Role         string
	IsActive     bool
	Status       string
	CanRead      bool
	CanWrite     bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
	LastLoginAt  *time.Time
}

// Trạng thái tài khoản admin.
const (
	AdminStatusPending  = "pending"
	AdminStatusActive   = "active"
	AdminStatusDisabled = "disabled"

	AdminRoleSuperAdmin = "super_admin"
	AdminRoleOperator   = "operator"
)

// ErrInvalidStatusTransition được trả về khi thao tác không hợp lệ với trạng thái hiện tại.
var ErrInvalidStatusTransition = errors.New("postgres: invalid status transition")

// IsRoot cho biết tài khoản có vai trò super_admin.
func (u *AdminUser) IsRoot() bool {
	return u.Role == AdminRoleSuperAdmin
}

// Game là một dòng của bảng games.
type Game struct {
	TeamMatchModes   json.RawMessage `json:"team_match_modes"`
	CustomMatchModes json.RawMessage `json:"custom_match_modes"`
	GameID           string          `json:"game_id"`
	GameCode         string          `json:"game_code"`
	Name             string          `json:"name"`
	Description      string          `json:"description"`
	Status           string          `json:"status"`
	Modes            json.RawMessage `json:"modes"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

// RegistrationKey là một dòng của bảng registration_keys.
// CreatedBy là username của admin tạo key, khớp trường created_by trong API.
type RegistrationKey struct {
	ID          string
	GameID      string
	Name        string
	Region      *string
	KeyHash     string
	KeyPrefix   string
	KeyLast4    string
	AutoApprove bool
	CreatedByID *string
	CreatedBy   *string
	CreatedAt   time.Time
	LastUsedAt  *time.Time
	RevokedAt   *time.Time
}

// GameServer là một dòng của bảng game_servers.
type GameServer struct {
	VerificationCode  string `json:"-"`
	ServerSecret      string `json:"-"`
	Verified          bool
	GameName          string
	ServerID          string
	GameID            string
	Region            string
	IsApproved        bool
	HealthURL         string
	AcceptURL         string
	ConfigURL         string
	StartURL          string
	StopURL           string
	ResetURL          string
	DrainURL          string
	ResumeURL         string
	AdmissionPaused   bool
	IsOnline          bool
	Unresponsive      bool
	UnresponsiveSince *time.Time
	Metadata          json.RawMessage
	RegistrationKeyID *string
	LastRegisteredAt  *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// AuditLog là một dòng của bảng audit_logs.
type AuditLog struct {
	ID         int64
	ActorType  string
	AdminID    *string
	ActorName  string
	Action     string
	TargetType string
	TargetID   string
	Diff       json.RawMessage
	IPAddress  *string
	CreatedAt  time.Time
}

// Repo truy vấn 5 bảng admin_users, games, registration_keys, game_servers và audit_logs.
type Repo struct {
	db *DB
}

// NewRepo tạo repository trên kết nối đã mở.
func NewRepo(db *DB) *Repo {
	return &Repo{db: db}
}

func mapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505", "23503":
			return fmt.Errorf("%w: %s", ErrConflict, pgErr.ConstraintName)
		}
	}
	return err
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// ---------------------------------------------------------------------------
// admin_users
// ---------------------------------------------------------------------------

const adminUserColumns = `id::text, username, password_hash, role, is_active, status, can_read, can_write, created_at, updated_at, last_login_at, display_name, email`

func scanAdminUser(row pgx.Row) (*AdminUser, error) {
	var u AdminUser
	if err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.IsActive, &u.Status, &u.CanRead, &u.CanWrite,
		&u.CreatedAt, &u.UpdatedAt, &u.LastLoginAt, &u.DisplayName, &u.Email); err != nil {
		return nil, mapError(err)
	}
	return &u, nil
}

// CountAdminUsers đếm số tài khoản admin.
func (r *Repo) CountAdminUsers(ctx context.Context) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	var n int64
	if err := r.db.Pool.QueryRow(ctx, `SELECT count(*) FROM admin_users`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count admin users: %w", mapError(err))
	}
	return n, nil
}

// CreateAdminUser tạo tài khoản admin và trả về bản ghi đã lưu.
func (r *Repo) CreateAdminUser(ctx context.Context, username, passwordHash, role string) (*AdminUser, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return scanAdminUser(r.db.Pool.QueryRow(ctx, `
INSERT INTO admin_users (username, password_hash, role, can_read, can_write, status)
VALUES ($1, $2, $3, TRUE, $3 = 'super_admin', 'active')
RETURNING `+adminUserColumns, username, passwordHash, role))
}

// CreatePendingAdminUser tạo tài khoản đăng ký công khai với role operator và trạng thái pending.
func (r *Repo) CreatePendingAdminUser(ctx context.Context, username, passwordHash, displayName, email string) (*AdminUser, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return scanAdminUser(r.db.Pool.QueryRow(ctx, `
INSERT INTO admin_users (username, password_hash, role, can_read, can_write, status, display_name, email)
VALUES ($1, $2, 'operator', TRUE, FALSE, 'pending', $3, $4)
RETURNING `+adminUserColumns, username, passwordHash, displayName, email))
}

// ListAdminUsers liệt kê tài khoản admin theo trạng thái, mới tạo gần nhất trước.
// pending=false trả về các tài khoản không ở trạng thái pending.
func (r *Repo) ListAdminUsers(ctx context.Context, status string, excludePending bool, page Page) ([]AdminUser, int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	_, size, offset := page.normalize()
	where := `WHERE ($1 = '' OR status = $1) AND (NOT $2::boolean OR status <> 'pending')`

	var total int64
	if err := r.db.Pool.QueryRow(ctx, `SELECT count(*) FROM admin_users `+where, status, excludePending).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count admin users list: %w", mapError(err))
	}
	rows, err := r.db.Pool.Query(ctx, `
SELECT `+adminUserColumns+` FROM admin_users `+where+`
ORDER BY (role = 'super_admin') DESC, created_at DESC, username
LIMIT $3 OFFSET $4`, status, excludePending, size, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list admin users: %w", mapError(err))
	}
	defer rows.Close()
	items := make([]AdminUser, 0)
	for rows.Next() {
		u, err := scanAdminUser(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan admin user: %w", err)
		}
		items = append(items, *u)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("list admin users: %w", err)
	}
	return items, total, nil
}

func (r *Repo) updateAdminUser(ctx context.Context, op, id, query, fromStatus string, extra ...any) (*AdminUser, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	args := append([]any{id, fromStatus}, extra...)
	user, err := scanAdminUser(r.db.Pool.QueryRow(ctx, query, args...))
	if errors.Is(err, ErrNotFound) {
		if _, getErr := r.GetAdminUserByID(ctx, id); errors.Is(getErr, ErrNotFound) {
			return nil, ErrNotFound
		} else if getErr != nil {
			return nil, getErr
		}
		return nil, ErrInvalidStatusTransition
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return user, nil
}

// ApproveAdminUser chuyển tài khoản pending sang active, chỉ có quyền read.
func (r *Repo) ApproveAdminUser(ctx context.Context, id string) (*AdminUser, error) {
	return r.updateAdminUser(ctx, "approve admin user", id, `
UPDATE admin_users
SET status = 'active', can_read = TRUE, can_write = FALSE, updated_at = now()
WHERE id = $1::uuid AND status = $2 AND role = 'operator'
RETURNING `+adminUserColumns, AdminStatusPending)
}

// DeletePendingAdminUser xóa tài khoản đang chờ duyệt khi bị từ chối.
func (r *Repo) DeletePendingAdminUser(ctx context.Context, id string) (*AdminUser, error) {
	return r.updateAdminUser(ctx, "delete pending admin user", id, `
DELETE FROM admin_users
WHERE id = $1::uuid AND status = $2 AND role = 'operator'
RETURNING `+adminUserColumns, AdminStatusPending)
}

// UpdateAdminPermissions đổi quyền read/write của tài khoản operator.
func (r *Repo) UpdateAdminPermissions(ctx context.Context, id string, canRead, canWrite bool) (*AdminUser, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	user, err := scanAdminUser(r.db.Pool.QueryRow(ctx, `
UPDATE admin_users
SET can_read = $2, can_write = $3, updated_at = now()
WHERE id = $1::uuid AND role = 'operator' AND status <> 'pending'
RETURNING `+adminUserColumns, id, canRead, canWrite))
	if errors.Is(err, ErrNotFound) {
		if _, getErr := r.GetAdminUserByID(ctx, id); errors.Is(getErr, ErrNotFound) {
			return nil, ErrNotFound
		} else if getErr != nil {
			return nil, getErr
		}
		return nil, ErrInvalidStatusTransition
	}
	if err != nil {
		return nil, fmt.Errorf("update admin permissions: %w", err)
	}
	return user, nil
}

// SetAdminUserDisabled chuyển tài khoản operator giữa active và disabled.
func (r *Repo) SetAdminUserDisabled(ctx context.Context, id string, disabled bool) (*AdminUser, error) {
	from, to := AdminStatusActive, AdminStatusDisabled
	if !disabled {
		from, to = AdminStatusDisabled, AdminStatusActive
	}
	return r.updateAdminUser(ctx, "update admin user status", id, `
UPDATE admin_users
SET status = $3, updated_at = now()
WHERE id = $1::uuid AND status = $2 AND role = 'operator'
RETURNING `+adminUserColumns, from, to)
}

// GetAdminUserByUsername tìm tài khoản theo username, không phân biệt hoa thường.
func (r *Repo) GetAdminUserByUsername(ctx context.Context, username string) (*AdminUser, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return scanAdminUser(r.db.Pool.QueryRow(ctx,
		`SELECT `+adminUserColumns+` FROM admin_users WHERE lower(username) = lower($1)`, username))
}

// GetAdminUserByID tìm tài khoản theo id.
func (r *Repo) GetAdminUserByID(ctx context.Context, id string) (*AdminUser, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return scanAdminUser(r.db.Pool.QueryRow(ctx,
		`SELECT `+adminUserColumns+` FROM admin_users WHERE id = $1::uuid`, id))
}

// UpdateAdminProfile đổi tên hiển thị và email. Email trùng trả về ErrConflict.
func (r *Repo) UpdateAdminProfile(ctx context.Context, id, displayName, email string) (*AdminUser, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return scanAdminUser(r.db.Pool.QueryRow(ctx, `
UPDATE admin_users SET display_name = $2, email = $3, updated_at = now()
WHERE id = $1::uuid
RETURNING `+adminUserColumns, id, displayName, email))
}

// UpdateAdminPassword đổi hash mật khẩu.
func (r *Repo) UpdateAdminPassword(ctx context.Context, id, passwordHash string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	tag, err := r.db.Pool.Exec(ctx,
		`UPDATE admin_users SET password_hash = $2, updated_at = now() WHERE id = $1::uuid`, id, passwordHash)
	if err != nil {
		return fmt.Errorf("update admin password: %w", mapError(err))
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateAdminLastLogin ghi thời điểm đăng nhập gần nhất.
func (r *Repo) UpdateAdminLastLogin(ctx context.Context, id string, at time.Time) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	tag, err := r.db.Pool.Exec(ctx,
		`UPDATE admin_users SET last_login_at = $2 WHERE id = $1::uuid`, id, at)
	if err != nil {
		return fmt.Errorf("update admin last login: %w", mapError(err))
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// games
// ---------------------------------------------------------------------------

const gameColumns = `game_id, game_code, name, description, status, modes_json, room_modes_json, team_match_modes_json, created_at, updated_at`

func scanGame(row pgx.Row) (*Game, error) {
	var g Game
	var modes []byte
	if err := row.Scan(&g.GameID, &g.GameCode, &g.Name, &g.Description, &g.Status, &modes, &g.CustomMatchModes, &g.TeamMatchModes, &g.CreatedAt, &g.UpdatedAt); err != nil {
		return nil, mapError(err)
	}
	g.Modes = json.RawMessage(modes)
	return &g, nil
}

// CreateGame tạo game mới.
func (r *Repo) CreateGame(ctx context.Context, g Game) (*Game, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	modes := g.Modes
	if len(modes) == 0 {
		modes = json.RawMessage(`[]`)
	}
	created, err := scanGame(r.db.Pool.QueryRow(ctx, `
INSERT INTO games (game_id, game_code, name, description, status, modes_json, room_modes_json, team_match_modes_json)
VALUES ($1, $2, $3, $4, $5, $6::jsonb, COALESCE($7::jsonb, '[]'::jsonb), COALESCE($8::jsonb, '[]'::jsonb))
RETURNING `+gameColumns, g.GameID, g.GameCode, g.Name, g.Description, g.Status, []byte(modes), []byte(g.CustomMatchModes), []byte(g.TeamMatchModes)))
	if err != nil {
		return nil, fmt.Errorf("create game: %w", err)
	}
	return created, nil
}

// GetGame lấy game theo game_id.
func (r *Repo) GetGame(ctx context.Context, gameID string) (*Game, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	g, err := scanGame(r.db.Pool.QueryRow(ctx, `SELECT `+gameColumns+` FROM games WHERE game_id = $1`, gameID))
	if err != nil {
		return nil, err
	}
	return g, nil
}

// UpdateGame thay name, description, status và modes của game.
func (r *Repo) UpdateGame(ctx context.Context, g Game) (*Game, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	modes := g.Modes
	if len(modes) == 0 {
		modes = json.RawMessage(`[]`)
	}
	updated, err := scanGame(r.db.Pool.QueryRow(ctx, `
UPDATE games
SET game_code = $2, name = $3, description = $4, status = $5, modes_json = $6::jsonb, room_modes_json = COALESCE($7::jsonb, '[]'::jsonb), team_match_modes_json = COALESCE($8::jsonb, '[]'::jsonb), updated_at = now()
WHERE game_id = $1
RETURNING `+gameColumns, g.GameID, g.GameCode, g.Name, g.Description, g.Status, []byte(modes), []byte(g.CustomMatchModes), []byte(g.TeamMatchModes)))
	if err != nil {
		return nil, fmt.Errorf("update game: %w", err)
	}
	return updated, nil
}

// DeleteGame xóa game. Registration key và máy chủ của game bị xóa theo.
func (r *Repo) DeleteGame(ctx context.Context, gameID string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	tag, err := r.db.Pool.Exec(ctx, `DELETE FROM games WHERE game_id = $1`, gameID)
	if err != nil {
		return fmt.Errorf("delete game: %w", mapError(err))
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// GameFilter lọc danh sách game.
type GameFilter struct {
	Status string
	Query  string
	Page   Page
}

// ListGames liệt kê game có lọc và phân trang, trả về tổng số bản ghi khớp.
func (r *Repo) ListGames(ctx context.Context, f GameFilter) ([]Game, int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	_, size, offset := f.Page.normalize()

	where := `WHERE ($1 = '' OR status = $1)
  AND ($2 = '' OR game_id ILIKE '%' || $2 || '%' ESCAPE '\' OR name ILIKE '%' || $2 || '%' ESCAPE '\')`
	query := escapeLike(f.Query)

	var total int64
	if err := r.db.Pool.QueryRow(ctx, `SELECT count(*) FROM games `+where, f.Status, query).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count games: %w", mapError(err))
	}
	rows, err := r.db.Pool.Query(ctx, `SELECT `+gameColumns+` FROM games `+where+`
ORDER BY game_id LIMIT $3 OFFSET $4`, f.Status, query, size, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list games: %w", mapError(err))
	}
	defer rows.Close()
	items := make([]Game, 0)
	for rows.Next() {
		g, err := scanGame(rows)
		if err != nil {
			return nil, 0, fmt.Errorf("scan game: %w", err)
		}
		items = append(items, *g)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("list games: %w", err)
	}
	return items, total, nil
}

// ListAllGames đọc toàn bộ game, dùng để dựng lại cache Redis.
func (r *Repo) ListAllGames(ctx context.Context) ([]Game, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	rows, err := r.db.Pool.Query(ctx, `SELECT `+gameColumns+` FROM games ORDER BY game_id`)
	if err != nil {
		return nil, fmt.Errorf("list all games: %w", mapError(err))
	}
	defer rows.Close()
	items := make([]Game, 0)
	for rows.Next() {
		g, err := scanGame(rows)
		if err != nil {
			return nil, fmt.Errorf("scan game: %w", err)
		}
		items = append(items, *g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list all games: %w", err)
	}
	return items, nil
}

// CountGamesByStatus đếm game theo trạng thái.
func (r *Repo) CountGamesByStatus(ctx context.Context) (map[string]int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	rows, err := r.db.Pool.Query(ctx, `SELECT status, count(*) FROM games GROUP BY status`)
	if err != nil {
		return nil, fmt.Errorf("count games by status: %w", mapError(err))
	}
	defer rows.Close()
	out := map[string]int64{"enabled": 0, "disabled": 0}
	for rows.Next() {
		var status string
		var n int64
		if err := rows.Scan(&status, &n); err != nil {
			return nil, fmt.Errorf("scan game count: %w", err)
		}
		out[status] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("count games by status: %w", err)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// registration_keys
// ---------------------------------------------------------------------------

const registrationKeyColumns = `k.id::text, k.game_id, k.name, k.region, k.key_hash, k.key_prefix, k.key_last4,
       k.auto_approve, k.created_by::text, u.username, k.created_at, k.last_used_at, k.revoked_at`

const registrationKeyFrom = ` FROM registration_keys k LEFT JOIN admin_users u ON u.id = k.created_by`

func scanRegistrationKey(row pgx.Row) (*RegistrationKey, error) {
	var k RegistrationKey
	if err := row.Scan(&k.ID, &k.GameID, &k.Name, &k.Region, &k.KeyHash, &k.KeyPrefix, &k.KeyLast4,
		&k.AutoApprove, &k.CreatedByID, &k.CreatedBy, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt); err != nil {
		return nil, mapError(err)
	}
	return &k, nil
}

// CreateRegistrationKey lưu hash của Registration Key. Key gốc không được lưu.
func (r *Repo) CreateRegistrationKey(ctx context.Context, k RegistrationKey) (*RegistrationKey, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	var id string
	if err := r.db.Pool.QueryRow(ctx, `
INSERT INTO registration_keys (game_id, name, region, key_hash, key_prefix, key_last4, auto_approve, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8::uuid)
RETURNING id::text`,
		k.GameID, k.Name, k.Region, k.KeyHash, k.KeyPrefix, k.KeyLast4, k.AutoApprove, k.CreatedByID,
	).Scan(&id); err != nil {
		return nil, fmt.Errorf("create registration key: %w", mapError(err))
	}
	return r.GetRegistrationKey(ctx, id)
}

// GetRegistrationKey lấy key theo id.
func (r *Repo) GetRegistrationKey(ctx context.Context, id string) (*RegistrationKey, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return scanRegistrationKey(r.db.Pool.QueryRow(ctx,
		`SELECT `+registrationKeyColumns+registrationKeyFrom+` WHERE k.id = $1::uuid`, id))
}

// GetRegistrationKeyByHash tìm key theo hex(SHA-256(key)).
func (r *Repo) GetRegistrationKeyByHash(ctx context.Context, keyHash string) (*RegistrationKey, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return scanRegistrationKey(r.db.Pool.QueryRow(ctx,
		`SELECT `+registrationKeyColumns+registrationKeyFrom+` WHERE k.key_hash = $1`, keyHash))
}

// ListRegistrationKeys liệt kê key của một game, kể cả key đã thu hồi, mới nhất trước.
func (r *Repo) ListRegistrationKeys(ctx context.Context, gameID string) ([]RegistrationKey, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	rows, err := r.db.Pool.Query(ctx, `SELECT `+registrationKeyColumns+registrationKeyFrom+`
WHERE k.game_id = $1
ORDER BY k.created_at DESC, k.id DESC`, gameID)
	if err != nil {
		return nil, fmt.Errorf("list registration keys: %w", mapError(err))
	}
	defer rows.Close()
	items := make([]RegistrationKey, 0)
	for rows.Next() {
		k, err := scanRegistrationKey(rows)
		if err != nil {
			return nil, fmt.Errorf("scan registration key: %w", err)
		}
		items = append(items, *k)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list registration keys: %w", err)
	}
	return items, nil
}

// RevokeRegistrationKey đặt revoked_at. Key đã thu hồi giữ nguyên thời điểm cũ.
func (r *Repo) RevokeRegistrationKey(ctx context.Context, id string) (*RegistrationKey, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	tag, err := r.db.Pool.Exec(ctx,
		`UPDATE registration_keys SET revoked_at = COALESCE(revoked_at, now()) WHERE id = $1::uuid`, id)
	if err != nil {
		return nil, fmt.Errorf("revoke registration key: %w", mapError(err))
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	return r.GetRegistrationKey(ctx, id)
}

// TouchRegistrationKey cập nhật last_used_at.
func (r *Repo) TouchRegistrationKey(ctx context.Context, id string, at time.Time) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	tag, err := r.db.Pool.Exec(ctx, `UPDATE registration_keys SET last_used_at = $2 WHERE id = $1::uuid`, id, at)
	if err != nil {
		return fmt.Errorf("update registration key last_used_at: %w", mapError(err))
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------------------
// game_servers
// ---------------------------------------------------------------------------

const gameServerColumns = `(SELECT name FROM games WHERE games.game_id=game_servers.game_id),server_id, game_id, region, is_approved, health_url, accept_url, config_url, drain_url, resume_url, start_url, stop_url, reset_url, admission_paused,
       is_online, unresponsive, unresponsive_since, metadata_json, registration_key_id::text, last_registered_at, created_at, updated_at, verification_code, coalesce(server_secret, ''), verified_at IS NOT NULL`

func scanGameServer(row pgx.Row) (*GameServer, error) {
	var s GameServer
	var metadata []byte
	if err := row.Scan(&s.GameName, &s.ServerID, &s.GameID, &s.Region, &s.IsApproved, &s.HealthURL, &s.AcceptURL, &s.ConfigURL, &s.DrainURL, &s.ResumeURL, &s.StartURL, &s.StopURL, &s.ResetURL, &s.AdmissionPaused,
		&s.IsOnline, &s.Unresponsive, &s.UnresponsiveSince, &metadata, &s.RegistrationKeyID, &s.LastRegisteredAt, &s.CreatedAt, &s.UpdatedAt, &s.VerificationCode, &s.ServerSecret, &s.Verified); err != nil {
		return nil, mapError(err)
	}
	s.Metadata = json.RawMessage(metadata)
	return &s, nil
}

// CreateGameServer thêm máy chủ mới.
func (r *Repo) CreateGameServer(ctx context.Context, s GameServer) (*GameServer, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	metadata := s.Metadata
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	created, err := scanGameServer(r.db.Pool.QueryRow(ctx, `
INSERT INTO game_servers (server_id, game_id, region, is_approved, health_url, accept_url,
                          is_online, metadata_json, registration_key_id, last_registered_at, config_url, drain_url, resume_url, start_url, stop_url, reset_url, admission_paused, verification_code)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9::uuid, $10, $11, $12, $13, $14, $15, $16, $17, $18)
RETURNING `+gameServerColumns,
		s.ServerID, s.GameID, s.Region, s.IsApproved, s.HealthURL, s.AcceptURL,
		s.IsOnline, []byte(metadata), s.RegistrationKeyID, s.LastRegisteredAt, s.ConfigURL, s.DrainURL, s.ResumeURL, s.StartURL, s.StopURL, s.ResetURL, s.AdmissionPaused, s.VerificationCode))
	if err != nil {
		return nil, fmt.Errorf("create game server: %w", err)
	}
	return created, nil
}

// FindGameServerByAPIURL tìm máy chủ khác (server_id khác excludeServerID)
// đang dùng health_url hoặc accept_url trùng sau khi chuẩn hóa.
// column chỉ nhận "health_url" hoặc "accept_url". Không tìm thấy thì trả ErrNotFound.
func (r *Repo) FindGameServerByAPIURL(ctx context.Context, column, apiURL, excludeServerID string) (*GameServer, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if column != "health_url" && column != "accept_url" {
		return nil, fmt.Errorf("unsupported URL column %q", column)
	}
	return scanGameServer(r.db.Pool.QueryRow(ctx,
		`SELECT `+gameServerColumns+` FROM game_servers
WHERE lower(rtrim(btrim(`+column+`), '/')) = lower(rtrim(btrim($1::text), '/')) AND server_id <> $2
LIMIT 1`, apiURL, excludeServerID))
}

// APIURLConflictField trả về tên trường URL bị trùng nếu lỗi là vi phạm unique index của health_url hoặc accept_url.
func APIURLConflictField(err error) (string, bool) {
	if !errors.Is(err, ErrConflict) {
		return "", false
	}
	if strings.Contains(err.Error(), "game_servers_health_url_normalized_uq") {
		return "health_url", true
	}
	if strings.Contains(err.Error(), "game_servers_accept_url_normalized_uq") {
		return "accept_url", true
	}
	return "", false
}

// IsPrimaryKeyConflict cho biết lỗi có phải vi phạm khóa chính của bảng đã cho hay không.
func IsPrimaryKeyConflict(err error, table string) bool {
	return errors.Is(err, ErrConflict) && strings.Contains(err.Error(), table+"_pkey")
}

// GetGameServer lấy máy chủ theo server_id.
func (r *Repo) GetGameServer(ctx context.Context, serverID string) (*GameServer, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return scanGameServer(r.db.Pool.QueryRow(ctx,
		`SELECT `+gameServerColumns+` FROM game_servers WHERE server_id = $1`, serverID))
}

// UpdateGameServer cập nhật thông tin và trạng thái của máy chủ.
// game_id và source không thay đổi.
func (r *Repo) UpdateGameServer(ctx context.Context, s GameServer) (*GameServer, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	metadata := s.Metadata
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	updated, err := scanGameServer(r.db.Pool.QueryRow(ctx, `
UPDATE game_servers
SET region = $2, health_url = $3, accept_url = $4,
    is_online = $5, config_url = $9, drain_url = $10, resume_url = $11, start_url = $12, stop_url = $13, reset_url = $14,
    metadata_json = $6::jsonb, registration_key_id = $7::uuid,
    last_registered_at = $8, updated_at = now()
WHERE server_id = $1
RETURNING `+gameServerColumns,
		s.ServerID, s.Region, s.HealthURL, s.AcceptURL,
		s.IsOnline, []byte(metadata), s.RegistrationKeyID, s.LastRegisteredAt, s.ConfigURL, s.DrainURL, s.ResumeURL, s.StartURL, s.StopURL, s.ResetURL))
	if err != nil {
		return nil, fmt.Errorf("update game server: %w", err)
	}
	return updated, nil
}

// UpdateGameServerStatus đổi trạng thái máy chủ.
func (r *Repo) UpdateGameServerStatus(ctx context.Context, serverID string, online bool) (*GameServer, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	updated, err := scanGameServer(r.db.Pool.QueryRow(ctx, `
UPDATE game_servers SET is_online = $2, updated_at = now()
WHERE server_id = $1
RETURNING `+gameServerColumns, serverID, online))
	if err != nil {
		return nil, fmt.Errorf("update game server status: %w", err)
	}
	return updated, nil
}

// DeleteGameServer xóa máy chủ.
func (r *Repo) DeleteGameServer(ctx context.Context, serverID string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	tag, err := r.db.Pool.Exec(ctx, `DELETE FROM game_servers WHERE server_id = $1`, serverID)
	if err != nil {
		return fmt.Errorf("delete game server: %w", mapError(err))
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ServerFilter lọc danh sách máy chủ.
type ServerFilter struct {
	GameID       string
	Region       string
	Status       string
	Unresponsive string

	Page Page
}

// ListGameServers liệt kê máy chủ có lọc và phân trang.
func (r *Repo) ListGameServers(ctx context.Context, f ServerFilter) ([]GameServer, int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	_, size, offset := f.Page.normalize()
	where := `WHERE ($1 = '' OR game_id = $1)
  AND ($2 = '' OR region = $2)
  AND ($3 = '' OR ($3 = 'online' AND is_online) OR ($3 = 'offline' AND NOT is_online) OR ($3 = 'verification_pending' AND server_secret IS NOT NULL AND verified_at IS NULL))
  AND ($4 = '' OR ($4 = 'true' AND unresponsive) OR ($4 = 'false' AND NOT unresponsive))`
	args := []any{f.GameID, f.Region, f.Status, f.Unresponsive}

	var total int64
	if err := r.db.Pool.QueryRow(ctx, `SELECT count(*) FROM game_servers `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count game servers: %w", mapError(err))
	}
	rows, err := r.db.Pool.Query(ctx, `SELECT `+gameServerColumns+` FROM game_servers `+where+`
ORDER BY server_id LIMIT $5 OFFSET $6`, append(args, size, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list game servers: %w", mapError(err))
	}
	defer rows.Close()
	items, err := collectServers(rows)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func collectServers(rows pgx.Rows) ([]GameServer, error) {
	items := make([]GameServer, 0)
	for rows.Next() {
		s, err := scanGameServer(rows)
		if err != nil {
			return nil, fmt.Errorf("scan game server: %w", err)
		}
		items = append(items, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list game servers: %w", err)
	}
	return items, nil
}

// ListAllGameServers đọc toàn bộ máy chủ, dùng để dựng lại cache Redis.
func (r *Repo) ListAllGameServers(ctx context.Context) ([]GameServer, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	rows, err := r.db.Pool.Query(ctx, `SELECT `+gameServerColumns+` FROM game_servers ORDER BY server_id`)
	if err != nil {
		return nil, fmt.Errorf("list all game servers: %w", mapError(err))
	}
	defer rows.Close()
	return collectServers(rows)
}

// CountOnlineServers đếm máy chủ đang online của một game.
func (r *Repo) CountOnlineServers(ctx context.Context, gameID string) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	var n int64
	if err := r.db.Pool.QueryRow(ctx,
		`SELECT count(*) FROM game_servers WHERE game_id = $1 AND is_online`, gameID,
	).Scan(&n); err != nil {
		return 0, fmt.Errorf("count online servers: %w", mapError(err))
	}
	return n, nil
}

// CountServersByStatus đếm máy chủ theo trạng thái.
func (r *Repo) CountServersByStatus(ctx context.Context) (map[string]int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	rows, err := r.db.Pool.Query(ctx, `SELECT CASE WHEN is_online THEN 'online' ELSE 'offline' END, count(*) FROM game_servers GROUP BY is_online`)
	if err != nil {
		return nil, fmt.Errorf("count servers by status: %w", mapError(err))
	}
	defer rows.Close()
	out := map[string]int64{"online": 0, "offline": 0}
	for rows.Next() {
		var status string
		var n int64
		if err := rows.Scan(&status, &n); err != nil {
			return nil, fmt.Errorf("scan server count: %w", err)
		}
		out[status] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("count servers by status: %w", err)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// audit_logs
// ---------------------------------------------------------------------------

// sensitiveAuditFields là các trường không được lưu trong diff của audit log.
var sensitiveAuditFields = map[string]struct{}{
	"password":         {},
	"password_hash":    {},
	"current_password": {},
	"new_password":     {},
	"key":              {},
	"key_hash":         {},
	"registration_key": {},
	"join_token":       {},
	"session_token":    {},
	"secret":           {},
}

// SanitizeAuditDiff loại bỏ mật khẩu, hash mật khẩu, key và hash key khỏi diff.
func SanitizeAuditDiff(diff json.RawMessage) (json.RawMessage, error) {
	if len(strings.TrimSpace(string(diff))) == 0 {
		return json.RawMessage(`{}`), nil
	}
	var v any
	dec := json.NewDecoder(strings.NewReader(string(diff)))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("decode audit diff: %w", err)
	}
	cleaned := scrubAuditValue(v)
	out, err := json.Marshal(cleaned)
	if err != nil {
		return nil, fmt.Errorf("encode audit diff: %w", err)
	}
	return out, nil
}

func scrubAuditValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for key, val := range t {
			if _, sensitive := sensitiveAuditFields[strings.ToLower(key)]; sensitive {
				delete(t, key)
				continue
			}
			t[key] = scrubAuditValue(val)
		}
		return t
	case []any:
		for i := range t {
			t[i] = scrubAuditValue(t[i])
		}
		return t
	default:
		return v
	}
}

// InsertAuditLog ghi một dòng audit. Diff được lọc dữ liệu nhạy cảm trước khi lưu.
func (r *Repo) InsertAuditLog(ctx context.Context, entry AuditLog) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	diff, err := SanitizeAuditDiff(entry.Diff)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := r.db.Pool.QueryRow(ctx, `
INSERT INTO audit_logs (actor_type, admin_id, actor_name, action, target_type, target_id, diff_json, ip_address)
VALUES ($1, $2::uuid, $3, $4, $5, $6, $7::jsonb, $8)
RETURNING id`,
		entry.ActorType, entry.AdminID, entry.ActorName, entry.Action, entry.TargetType, entry.TargetID,
		[]byte(diff), entry.IPAddress,
	).Scan(&id); err != nil {
		return 0, fmt.Errorf("insert audit log: %w", mapError(err))
	}
	return id, nil
}

// AuditFilter lọc danh sách audit log.
type AuditFilter struct {
	ActorType  string
	Action     string
	TargetType string
	TargetID   string
	From       *time.Time
	To         *time.Time
	Page       Page
}

// ListAuditLogs liệt kê audit log mới nhất trước, có lọc và phân trang.
func (r *Repo) ListAuditLogs(ctx context.Context, f AuditFilter) ([]AuditLog, int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	_, size, offset := f.Page.normalize()
	where := `WHERE ($1 = '' OR actor_type = $1)
  AND ($2 = '' OR action = $2)
  AND ($3 = '' OR target_type = $3)
  AND ($4 = '' OR target_id = $4)
  AND ($5::timestamptz IS NULL OR created_at >= $5)
  AND ($6::timestamptz IS NULL OR created_at <= $6)`
	args := []any{f.ActorType, f.Action, f.TargetType, f.TargetID, f.From, f.To}

	var total int64
	if err := r.db.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs `+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count audit logs: %w", mapError(err))
	}
	rows, err := r.db.Pool.Query(ctx, `
SELECT id, actor_type, admin_id::text, actor_name, action, target_type, target_id, diff_json, ip_address, created_at
FROM audit_logs `+where+`
ORDER BY created_at DESC, id DESC
LIMIT $7 OFFSET $8`, append(args, size, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list audit logs: %w", mapError(err))
	}
	defer rows.Close()
	items := make([]AuditLog, 0)
	for rows.Next() {
		var a AuditLog
		var diff []byte
		if err := rows.Scan(&a.ID, &a.ActorType, &a.AdminID, &a.ActorName, &a.Action, &a.TargetType,
			&a.TargetID, &diff, &a.IPAddress, &a.CreatedAt); err != nil {
			return nil, 0, fmt.Errorf("scan audit log: %w", err)
		}
		a.Diff = json.RawMessage(diff)
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("list audit logs: %w", err)
	}
	return items, total, nil
}

// ReadOnlyGames đọc toàn bộ game trong transaction chỉ đọc.
func (r *Repo) ReadOnlyGames(ctx context.Context) ([]Game, error) {
	return readOnly(ctx, r, func(ctx context.Context, tx pgx.Tx) ([]Game, error) {
		rows, err := tx.Query(ctx, `SELECT `+gameColumns+` FROM games ORDER BY game_id`)
		if err != nil {
			return nil, fmt.Errorf("read games: %w", err)
		}
		defer rows.Close()
		items := make([]Game, 0)
		for rows.Next() {
			g, err := scanGame(rows)
			if err != nil {
				return nil, fmt.Errorf("scan game: %w", err)
			}
			items = append(items, *g)
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("read games: %w", err)
		}
		return items, nil
	})
}

// ReadOnlyGameServers đọc toàn bộ máy chủ trong transaction chỉ đọc.
func (r *Repo) ReadOnlyGameServers(ctx context.Context) ([]GameServer, error) {
	return readOnly(ctx, r, func(ctx context.Context, tx pgx.Tx) ([]GameServer, error) {
		rows, err := tx.Query(ctx, `SELECT `+gameServerColumns+` FROM game_servers ORDER BY server_id`)
		if err != nil {
			return nil, fmt.Errorf("read game servers: %w", err)
		}
		defer rows.Close()
		return collectServers(rows)
	})
}

func readOnly[T any](ctx context.Context, r *Repo, fn func(context.Context, pgx.Tx) (T, error)) (T, error) {
	var zero T
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	tx, err := r.db.Pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return zero, fmt.Errorf("begin read-only transaction: %w", err)
	}
	defer func() {
		rollbackCtx, rollbackCancel := context.WithTimeout(context.WithoutCancel(ctx), defaultTimeout)
		defer rollbackCancel()
		if err := tx.Rollback(rollbackCtx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			slog.Warn("rollback read-only transaction failed", "error", err.Error())
		}
	}()
	return fn(ctx, tx)
}

// PauseAdmission serializes changes with in-flight allocations on this row.
func (r *Repo) PauseAdmission(ctx context.Context, id string) (*GameServer, error) {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	return scanGameServer(r.db.Pool.QueryRow(ctx, `UPDATE game_servers
 SET admission_paused=true, updated_at=now()
 WHERE server_id=$1 AND is_online
 RETURNING `+gameServerColumns, id))
}

// WithAdmission keeps a shared row lock through the bounded accept request.
// A cache snapshot alone cannot exclude a concurrent drain on another node.
func (r *Repo) WithAdmission(ctx context.Context, id, game, region, endpoint string, send func(context.Context)) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	sent := false
	err := pgx.BeginFunc(ctx, r.db.Pool, func(tx pgx.Tx) error {
		var allowed bool
		err := tx.QueryRow(ctx, `SELECT true FROM game_servers WHERE server_id=$1 AND game_id=$2 AND region=$3
 AND accept_url=$4 AND is_online AND NOT unresponsive AND is_approved AND NOT admission_paused FOR SHARE`, id, game, region, endpoint).Scan(&allowed)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		sent = true
		send(ctx)
		return nil
	})
	return sent, err
}

// CompleteAdmission serializes remote commands with changes to the same server.
// Drain has already committed locally. Resume must wait for the remote acknowledgement.
func (r *Repo) CompleteAdmission(ctx context.Context, id string, paused bool, notify func(context.Context, string) error) (*GameServer, error) {
	ctx, cancel := context.WithTimeout(ctx, defaultTimeout)
	defer cancel()
	var saved *GameServer
	err := pgx.BeginFunc(ctx, r.db.Pool, func(tx pgx.Tx) error {
		current, err := scanGameServer(tx.QueryRow(ctx, `SELECT `+gameServerColumns+` FROM game_servers
 WHERE server_id=$1 AND is_online FOR UPDATE`, id))
		if err != nil {
			return err
		}
		saved = current
		if !current.AdmissionPaused {
			if paused {
				return ErrConflict
			}
			return nil
		}
		endpoint := current.ResumeURL
		if paused {
			endpoint = current.DrainURL
		}
		if err := notify(ctx, endpoint); err != nil {
			return err
		}
		if !paused {
			saved, err = scanGameServer(tx.QueryRow(ctx, `UPDATE game_servers SET admission_paused=false, updated_at=now() WHERE server_id=$1 RETURNING `+gameServerColumns, id))
		}
		return err
	})
	return saved, err
}

func (r *Repo) SetServerApproval(ctx context.Context, id string, approved bool) (*GameServer, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return scanGameServer(r.db.Pool.QueryRow(ctx, `UPDATE game_servers SET is_approved=$2,updated_at=now() WHERE server_id=$1 RETURNING `+gameServerColumns, id, approved))
}

// FinishStop never overwrites a registration completed while the command was in flight.
func (r *Repo) FinishStop(ctx context.Context, s *GameServer) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	_, err := r.db.Pool.Exec(ctx, `UPDATE game_servers SET is_online=false,unresponsive=true,unresponsive_since=COALESCE(unresponsive_since, now()),updated_at=now() WHERE server_id=$1 AND last_registered_at IS NOT DISTINCT FROM $2 AND created_at=$3`, s.ServerID, s.LastRegisteredAt, s.CreatedAt)
	return err
}

func (r *Repo) SetServerUnresponsive(ctx context.Context, s *GameServer, value bool) (bool, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	tag, err := r.db.Pool.Exec(ctx, `UPDATE game_servers SET unresponsive=$4,
 unresponsive_since=CASE WHEN $4 THEN COALESCE(unresponsive_since, now()) ELSE NULL END,
 updated_at=now()
 WHERE server_id=$1 AND last_registered_at IS NOT DISTINCT FROM $2 AND created_at=$3
 AND unresponsive IS DISTINCT FROM $4 AND ($4 OR updated_at=$5)`, s.ServerID, s.LastRegisteredAt, s.CreatedAt, value, s.UpdatedAt)
	return tag.RowsAffected() != 0, err
}

// SyncGameServerSnapshot serializes publication so an earlier snapshot cannot
// replace newer lifecycle state in Redis.
func (r *Repo) SyncGameServerSnapshot(ctx context.Context, publish func(context.Context, []GameServer) (int64, error)) (int64, error) {
	const serverSnapshotLock int64 = 0x6d6d5f737276
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	var version int64
	err := pgx.BeginFunc(ctx, r.db.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, serverSnapshotLock); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+gameServerColumns+` FROM game_servers ORDER BY server_id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		list, err := collectServers(rows)
		if err != nil {
			return err
		}
		version, err = publish(ctx, list)
		return err
	})
	return version, err
}
