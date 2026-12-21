// Package redisstore truy cập Redis theo các khóa có tiền tố mm: được mô tả trong docs/configuration.md.
package redisstore

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// Prefix là tiền tố chung của mọi key và channel.
const Prefix = "mm:"

const (
	// KeyEnabledGames là set game_id có status=enabled.
	KeyEnabledGames = "mm:cfg:games:enabled"
	// KeyServers là hash cấu hình máy chủ, field = server_id.
	KeyServers = "mm:cfg:servers"
	// KeyConfigVersion tăng mỗi lần cấu hình đổi.
	KeyConfigVersion = "mm:cfg:version"

	// KeyWaitingTickets là sorted set ticket đang chờ, score = queued_at.
	KeyWaitingTickets = "mm:tickets:waiting"
	// KeyActiveQueues là set "{game_id}|{mode}|{region}".
	KeyActiveQueues = "mm:queues:active"

	// KeyMatchesCreatedTotal đếm số trận đã cấp phòng thành công.
	KeyMatchesCreatedTotal = "mm:stats:matches_created_total"

	// KeyDirectorCycleLock là khóa chu kỳ ghép trận của director.
	KeyDirectorCycleLock = "mm:director:cycle_lock"
	// KeyDirectorSweepLock là khóa quét timeout của director.
	KeyDirectorSweepLock = "mm:director:sweep_lock"

	// ChannelConfigChanged là channel Pub/Sub báo cấu hình thay đổi.
	ChannelConfigChanged = "mm:events:config.changed"

	// PatternGameConfig dùng để SCAN các key cấu hình game.
	PatternGameConfig = "mm:cfg:game:*"

	// RateLimitTTLSeconds là TTL của bộ đếm rate limit.
	RateLimitTTLSeconds = 120
)

// KeyGameConfig trả về mm:cfg:game:{game_id}.
func KeyGameConfig(gameID string) string {
	return "mm:cfg:game:" + gameID
}

// KeyTicket trả về mm:ticket:{ticket_id}, với ticket_id là public id.
func KeyTicket(ticketID string) string {
	return "mm:ticket:" + ticketID
}

// KeyTicketOM trả về mm:ticket:om:{om_ticket_id}.
func KeyTicketOM(omTicketID string) string {
	return "mm:ticket:om:" + omTicketID
}

// KeyUserTicket trả về mm:user_ticket:{game_id}:{user_id}.
func KeyUserTicket(gameID, userID string) string {
	return "mm:user_ticket:" + gameID + ":" + userID
}

// KeyServerCooldown trả về mm:server:cooldown:{server_id}.
func KeyServerCooldown(serverID string) string {
	return "mm:server:cooldown:" + serverID
}

// KeyServerFailures trả về mm:server:failures:{server_id}.
func KeyServerFailures(serverID string) string {
	return "mm:server:failures:" + serverID
}

// KeyServerHealth trả về mm:server:health:{server_id}.
func KeyServerHealth(serverID string) string {
	return "mm:server:health:" + serverID
}

// SessionHash trả về hex(SHA-256(session_token)).
func SessionHash(sessionToken string) string {
	sum := sha256.Sum256([]byte(sessionToken))
	return hex.EncodeToString(sum[:])
}

// KeyAdminSession trả về mm:admin:session:{sha256_hex(session_token)}.
func KeyAdminSession(sessionToken string) string {
	return KeyAdminSessionByHash(SessionHash(sessionToken))
}

// KeyAdminSessionByHash trả về mm:admin:session:{hash}.
func KeyAdminSessionByHash(hash string) string {
	return "mm:admin:session:" + hash
}

// KeyAdminSessionsByUser trả về mm:admin:sessions_by_user:{admin_id}.
func KeyAdminSessionsByUser(adminID string) string {
	return "mm:admin:sessions_by_user:" + adminID
}

// KeyAdminLoginFail trả về mm:admin:login_fail:{username_lower}:{ip}.
func KeyAdminLoginFail(usernameLower, ip string) string {
	return "mm:admin:login_fail:" + usernameLower + ":" + ip
}

// MinuteBucket trả về floor(unix_seconds / 60).
func MinuteBucket(unixSeconds int64) int64 {
	return unixSeconds / 60
}

// KeyRateLimitWSIP trả về mm:ratelimit:ws_ip:{ip}:{minute}.
func KeyRateLimitWSIP(ip string, unixSeconds int64) string {
	return fmt.Sprintf("mm:ratelimit:ws_ip:%s:%d", ip, MinuteBucket(unixSeconds))
}

// KeyRateLimitWSUser trả về mm:ratelimit:ws_user:{user_id}:{minute}.
func KeyRateLimitWSUser(userID string, unixSeconds int64) string {
	return fmt.Sprintf("mm:ratelimit:ws_user:%s:%d", userID, MinuteBucket(unixSeconds))
}

// KeyRateLimitRegisterIP trả về mm:ratelimit:register_ip:{ip}:{minute}.
func KeyRateLimitRegisterIP(ip string, unixSeconds int64) string {
	return fmt.Sprintf("mm:ratelimit:register_ip:%s:%d", ip, MinuteBucket(unixSeconds))
}

// ChannelMatchResult trả về mm:match:result:{ticket_id}.
func ChannelMatchResult(ticketID string) string {
	return "mm:match:result:" + ticketID
}

// QueueMember trả về member "{game_id}|{mode}|{region}" của mm:queues:active.
func QueueMember(gameID, mode, region string) string {
	return gameID + "|" + mode + "|" + region
}
