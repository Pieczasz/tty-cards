package lobby

import (
	"errors"
	"fmt"
)

var ErrRefused = errors.New("request refused")

type refusal struct{ msg string }

func (r *refusal) Error() string { return r.msg }

func (r *refusal) Is(target error) bool { return target == ErrRefused }

func refuse(msg string) error { return &refusal{msg: msg} }

func refusalf(format string, args ...any) error {
	return &refusal{msg: fmt.Sprintf(format, args...)}
}

var (
	errInvalidCode      = refuse("invalid lobby code")
	errLobbyNotFound    = refuse("lobby not found")
	errLobbyFull        = refuse("this lobby is full")
	errLobbyClosed      = refuse("lobby is closed")
	errAlreadyInLobby   = refuse("player is already in a lobby")
	errNotInLobby       = refuse("player not in lobby")
	errJoinRateLimited  = refuse("too many join attempts, please try again later")
	errGameInProgress   = refuse("game is already in progress")
	errNotLeader        = refuse("only the leader can")
	errNoCardGame       = refuse("card game is required")
	errUnknownGame      = refuse("no such game on this server")
	errNotAccepting     = refuse("lobby is not accepting players")
	errSettingsLocked   = refuse("cannot change settings while a game is in progress")
	errHostNotInLobby   = refuse("host is not in a lobby")
	errKickSelf         = refuse("cannot kick yourself")
	errKicked           = refuse("the host removed you from this lobby")
	errKickInGame       = refuse("cannot kick during a game")
	errServerRestarting = refuse("the server is restarting; no new games can start")
)
