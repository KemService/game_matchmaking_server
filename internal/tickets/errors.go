package tickets

const (
	CodeQueueTimeout      = "QUEUE_TIMEOUT"
	CodeNoServerAvailable = "NO_SERVER_AVAILABLE"
	CodeGameDisabled      = "GAME_DISABLED"
	CodeInvalidMode       = "INVALID_MODE"
)

// MatchErrorMessage maps terminal queue errors to safe player-facing text.
func MatchErrorMessage(code string) string {
	switch code {
	case CodeQueueTimeout:
		return "no match found within max_wait_sec"
	case CodeNoServerAvailable:
		return "no game server available to host the match"
	case CodeGameDisabled:
		return "game is disabled"
	case CodeInvalidMode:
		return "mode is not available"
	default:
		return ""
	}
}
