package ssh

import (
	"context"
	"log/slog"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"

	gossh "golang.org/x/crypto/ssh"
)

// Together under the 65s in which a dead link can cost its third turn: the drop has to start the seat's grace first.
const (
	keepAliveEvery = 15 * time.Second
	keepAliveReply = 40 * time.Second
)

// A link that dies without a word otherwise looks alive until TCP gives up on it.
// Only mid-game: a waiting seat has no grace, so there a suspended client would lose its table for nothing.
func (st *sessionState) hangUpWhenDead(conn gossh.Conn, tables *lobby.Manager) {
	tick := time.NewTicker(keepAliveEvery)
	defer tick.Stop()
	for {
		select {
		case <-st.run.Done():
			return
		case <-tick.C:
		}
		if !midGame(tables, st.player) {
			continue
		}
		if err := askForAReply(st.traceCtx, conn); err != nil {
			return
		}
	}
}

func midGame(tables *lobby.Manager, p *game.Player) bool {
	table := tables.FindLobbyByPlayer(p)
	return table != nil && table.ActiveGame() != nil
}

func askForAReply(ctx context.Context, conn gossh.Conn) error {
	unanswered := time.AfterFunc(keepAliveReply, func() {
		slog.InfoContext(ctx, "closing ssh connection: the client stopped answering",
			"client_net", clientNet(conn.RemoteAddr()), "waited", keepAliveReply)
		_ = conn.Close()
	})
	defer unanswered.Stop()
	_, _, err := conn.SendRequest("keepalive@openssh.com", true, nil)
	return err //nolint:wrapcheck // only ends the loop
}
