package game

type Event struct {
	Type     EventType
	PlayerID string
	Reason   EndReason
}

type EventType uint8

const (
	EventUnknown EventType = iota
	EventTurnAdvanced
	EventGameEnded
	EventTurnTimedOut
	EventPlayerIdle
	EventPlayerLeft
)

type EndReason uint8

const (
	EndReasonUnknown EndReason = iota
	EndReasonWin
	EndReasonRulesError
	EndReasonForfeit
	EndReasonAbandoned
	EndReasonInterrupted
)

func (r EndReason) String() string {
	switch r {
	case EndReasonWin:
		return "win"
	case EndReasonRulesError:
		return "rules_error"
	case EndReasonForfeit:
		return "forfeit"
	case EndReasonAbandoned:
		return "abandoned"
	case EndReasonInterrupted:
		return "interrupted"
	case EndReasonUnknown:
	}
	return "unknown"
}

func (t EventType) String() string {
	switch t {
	case EventTurnAdvanced:
		return "turn_advanced"
	case EventGameEnded:
		return "game_ended"
	case EventTurnTimedOut:
		return "turn_timed_out"
	case EventPlayerIdle:
		return "player_idle"
	case EventPlayerLeft:
		return "player_left"
	case EventUnknown:
	}
	return "unknown"
}
