package ssh

import (
	"log/slog"
	"net"
	"time"

	"github.com/Pieczasz/tty-cards/internal/config"
	"github.com/Pieczasz/tty-cards/internal/observability"
	"github.com/Pieczasz/tty-cards/internal/ratelimit"

	"charm.land/ssh"
)

const (
	refusalWarnEvery = time.Minute
	authWideFactor   = 16
	unknownAddr      = "unknown"
)

func newAuthLimit(cfg *config.Config) ssh.PublicKeyHandler {
	return rateLimitAuth(
		ratelimit.New(cfg.RateLimitCount, cfg.RateLimitWindow),
		ratelimit.New(authWideFactor*cfg.RateLimitCount, cfg.RateLimitWindow),
		ratelimit.New(1, refusalWarnEvery),
		func(ssh.Context, ssh.PublicKey) bool { return true })
}

func rateLimitAuth(perNetwork, wide, warned *ratelimit.SlidingWindow, next ssh.PublicKeyHandler) ssh.PublicKeyHandler {
	return func(ctx ssh.Context, key ssh.PublicKey) bool {
		host, keyable := clientHost(ctx.RemoteAddr())
		if !keyable {
			refuseUnkeyableAuth(ctx)
			return false
		}
		if !allowAuth(perNetwork, wide, host) {
			refuseRateLimitedAuth(ctx, warned, host)
			return false
		}
		return next(ctx, key)
	}
}

func refuseUnkeyableAuth(ctx ssh.Context) {
	if first := markAuthRefused(ctx); !first {
		return
	}
	observability.SSHAuthReject(ctx, "unkeyable")
	slog.WarnContext(ctx, "refusing ssh connection with an unkeyable remote address",
		"remote_addr", addrString(ctx.RemoteAddr()))
}

func refuseRateLimitedAuth(ctx ssh.Context, warned *ratelimit.SlidingWindow, host string) {
	observability.RateLimitReject(ctx, "ssh")
	if first := markAuthRefused(ctx); first {
		observability.SSHAuthReject(ctx, "ratelimit")
	}
	slog.Log(ctx, refusalLogLevel(warned, host), "rate limited ssh connection",
		"remote_addr", addrString(ctx.RemoteAddr()), "session_id", ctx.SessionID())
}

func allowAuth(perNetwork, wide *ratelimit.SlidingWindow, host string) bool {
	_, allowed := spendAll([]budgetSpend{
		{limiter: perNetwork, key: ratelimit.NetKey(host)},
		{limiter: wide, key: ratelimit.WideKey(host)},
	})
	return allowed
}

type budgetSpend struct {
	limiter *ratelimit.SlidingWindow
	key     string
	name    string
}

func spendAll(spends []budgetSpend) (refusedBy string, allowed bool) {
	for i, spend := range spends {
		if !spend.limiter.Allow(spend.key) {
			refundAll(spends[:i])
			return spend.name, false
		}
	}
	return "", true
}

func refundAll(spends []budgetSpend) {
	for _, spend := range spends {
		spend.limiter.Refund(spend.key)
	}
}

func markAuthRefused(ctx ssh.Context) (first bool) {
	if ctx.Value(ctxKeyAuthRefused) != nil {
		return false
	}
	ctx.SetValue(ctxKeyAuthRefused, true)
	return true
}

func refusalLogLevel(warned *ratelimit.SlidingWindow, host string) slog.Level {
	if warned.Allow(ratelimit.WideKey(host)) {
		return slog.LevelWarn
	}
	return slog.LevelDebug
}

type sessionStarts struct {
	perNetwork, warned *ratelimit.SlidingWindow
}

func newSessionStarts(cfg *config.Config) sessionStarts {
	return sessionStarts{
		perNetwork: ratelimit.New(cfg.RateLimitCount, cfg.RateLimitWindow),
		warned:     ratelimit.New(1, refusalWarnEvery),
	}
}

func (l sessionStarts) allow(s ssh.Session) bool {
	host, keyable := clientHost(s.RemoteAddr())
	if keyable && l.perNetwork.Allow(ratelimit.NetKey(host)) {
		return true
	}
	ctx := s.Context()
	observability.RateLimitReject(ctx, "ssh_session")
	observability.SSHSession(ctx, "rejected_rate_limit")
	slog.Log(ctx, refusalLogLevel(l.warned, host), "rate limited ssh session",
		"remote_addr", addrString(s.RemoteAddr()))
	return false
}

func clientHost(addr net.Addr) (string, bool) {
	if addr == nil {
		return "", false
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return "", false
	}
	return host, true
}

func clientNet(addr net.Addr) string {
	if host, keyable := clientHost(addr); keyable {
		return ratelimit.NetKey(host)
	}
	return unknownAddr
}

func addrString(addr net.Addr) string {
	if addr == nil {
		return unknownAddr
	}
	return addr.String()
}
