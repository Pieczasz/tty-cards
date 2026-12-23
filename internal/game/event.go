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
