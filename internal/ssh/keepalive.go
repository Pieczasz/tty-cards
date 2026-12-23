package ssh

import (
	"context"
	"log/slog"
	"time"

	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"
)

// Together under the 65s in which a dead link can cost its third turn: the drop has to start the seat's grace first.
const (
	keepAliveEvery = 15 * time.Second
	keepAliveReply = 40 * time.Second
)

// A link that dies without a word otherwise looks alive until TCP gives up on it.
func hangUpWhenDead(ctx ssh.Context, conn gossh.Conn) {
	tick := time.NewTicker(keepAliveEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if err := askForAReply(ctx, conn); err != nil {
			return
		}
	}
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
