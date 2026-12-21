// Package observability owns the app's metric instruments, whose attribute values must come from small fixed sets.
package observability

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// The otel global delegates: instruments made here start recording once otelsetup.Setup installs the provider.
var meter = otel.Meter("tty-cards")

func must[T any](v T, err error) T {
	if err != nil {
		panic(fmt.Sprintf("observability: %v", err))
	}
	return v
}

func mustCounter(name, desc string) metric.Int64Counter {
	return must(meter.Int64Counter(name, metric.WithDescription(desc)))
}

func mustSecondsHistogram(name, desc string, secondsBounds ...float64) metric.Float64Histogram {
	return must(meter.Float64Histogram(name, metric.WithDescription(desc), metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(secondsBounds...)))
}

func mustGauge(name, desc string) metric.Int64ObservableGauge {
	return must(meter.Int64ObservableGauge(name, metric.WithDescription(desc)))
}

func label(key, value string) metric.MeasurementOption {
	return metric.WithAttributes(attribute.String(key, value))
}

func matchFinalizeLabels(outcome string, ranked bool) metric.MeasurementOption {
	return metric.WithAttributes(attribute.String("outcome", outcome), attribute.Bool("ranked", ranked))
}

var (
	sessionSeconds   = []float64{1, 5, 15, 30, 60, 300, 600, 1800, 3600, 7200, 14400, 28800, 86400}
	gameSeconds      = []float64{10, 30, 60, 120, 300, 600, 900, 1200, 1800, 2700, 3600, 5400, 7200, 10800}
	lobbyWaitSeconds = []float64{1, 2, 5, 10, 20, 30, 60, 120, 300, 600, 1200, 1800, 3600}
)

var (
	sshSessions = mustCounter("ttycards.ssh.sessions",
		"SSH connection outcomes")
	sshSessionDuration = mustSecondsHistogram("ttycards.ssh.session.duration",
		"SSH session duration", sessionSeconds...)
	sshPanics = mustCounter("ttycards.ssh.session.panics",
		"Panics recovered during SSH sessions")
	sshAuthRejects = mustCounter("ttycards.ssh.auth.rejects",
		"SSH connections refused at authentication, once per connection")
	rateLimitRejects = mustCounter("ttycards.ratelimit.rejects",
		"Requests rejected by a rate limiter")
	gamesStarted = mustCounter("ttycards.games.started",
		"Games started")
	gamesFinished = mustCounter("ttycards.games.finished",
		"Games finished")
	gameDuration = mustSecondsHistogram("ttycards.game.duration",
		"Wall-clock duration of a game", gameSeconds...)
	turnTimeouts = mustCounter("ttycards.game.turn.timeouts",
		"Turns played by the clock instead of the player")
	idleRemovals = mustCounter("ttycards.game.players.idle_removed",
		"Seats taken for idling")
	actionsRejected = mustCounter("ttycards.game.action.rejected",
		"Player actions the rules refused")
	matchFinalize = mustCounter("ttycards.match.finalize",
		"Match persistence attempts by outcome")
	matchDamped = mustCounter("ttycards.match.damped",
		"Ranked matches with a pair the anti-farm cap stopped paying")
	broadcastDrops = mustCounter("ttycards.broadcaster.events.dropped",
		"Events dropped by slow subscribers")
	subscribeFailures = mustCounter("ttycards.broadcaster.subscribe.failures",
		"Event feed subscriptions refused")
	lobbyJoins = mustCounter("ttycards.lobby.joins",
		"Lobby join attempts by outcome")
	lobbyTimeToStart = mustSecondsHistogram("ttycards.lobby.time_to_start",
		"Time from lobby creation to game start", lobbyWaitSeconds...)
)

func SSHSession(ctx context.Context, outcome string) {
	sshSessions.Add(ctx, 1, label("outcome", outcome))
}

func SSHSessionEnded(ctx context.Context, d time.Duration, outcome string) {
	sshSessionDuration.Record(ctx, d.Seconds(), label("outcome", outcome))
}

func SSHPanicRecovered(ctx context.Context) {
	sshPanics.Add(ctx, 1)
}

func SSHAuthReject(ctx context.Context, reason string) {
	sshAuthRejects.Add(ctx, 1, label("reason", reason))
}

func RateLimitReject(ctx context.Context, limiter string) {
	rateLimitRejects.Add(ctx, 1, label("limiter", limiter))
}

func GameStarted(ctx context.Context, gameType string, ranked bool) {
	gamesStarted.Add(ctx, 1, metric.WithAttributes(
		attribute.String("game_type", gameType), attribute.Bool("ranked", ranked)))
}

func GameFinished(ctx context.Context, gameType string, ranked bool, reason string, d time.Duration) {
	attrs := metric.WithAttributes(
		attribute.String("game_type", gameType),
		attribute.Bool("ranked", ranked),
		attribute.String("reason", reason))
	gamesFinished.Add(ctx, 1, attrs)
	gameDuration.Record(ctx, d.Seconds(), attrs)
}

func TurnTimedOut(ctx context.Context, gameType string) {
	turnTimeouts.Add(ctx, 1, label("game_type", gameType))
}

func PlayerIdleRemoved(ctx context.Context, gameType string) {
	idleRemovals.Add(ctx, 1, label("game_type", gameType))
}

func ActionRejected(ctx context.Context, gameType string) {
	actionsRejected.Add(ctx, 1, label("game_type", gameType))
}

func MatchFinalize(ctx context.Context, outcome string, ranked bool) {
	matchFinalize.Add(ctx, 1, matchFinalizeLabels(outcome, ranked))
}

func MatchDamped(ctx context.Context, gameType string) {
	matchDamped.Add(ctx, 1, label("game_type", gameType))
}

func BroadcastDropped(ctx context.Context, stream string, n int64) {
	broadcastDrops.Add(ctx, n, label("stream", stream))
}

func SubscribeFailure(ctx context.Context, stream string) {
	subscribeFailures.Add(ctx, 1, label("stream", stream))
}

func LobbyJoin(ctx context.Context, outcome string) {
	lobbyJoins.Add(ctx, 1, label("outcome", outcome))
}

func LobbyStarted(ctx context.Context, gameType string, waited time.Duration) {
	lobbyTimeToStart.Record(ctx, waited.Seconds(), label("game_type", gameType))
}

func RegisterSessionGauge(count func() int) {
	active := mustGauge("ttycards.ssh.sessions.active", "Currently connected SSH sessions")
	must(meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		o.ObserveInt64(active, int64(count()))
		return nil
	}, active))
}

func RegisterDBStats(db *sql.DB) {
	inUse := mustGauge("ttycards.db.pool.connections.used", "Connections currently in use")
	idle := mustGauge("ttycards.db.pool.connections.idle", "Idle connections in the pool")
	maxOpen := mustGauge("ttycards.db.pool.connections.max", "The pool's cap on open connections")
	waits := must(meter.Int64ObservableCounter("ttycards.db.pool.waits",
		metric.WithDescription("Times a query waited for a free connection")))
	must(meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		s := db.Stats()
		o.ObserveInt64(inUse, int64(s.InUse))
		o.ObserveInt64(idle, int64(s.Idle))
		o.ObserveInt64(maxOpen, int64(s.MaxOpenConnections))
		o.ObserveInt64(waits, s.WaitCount)
		return nil
	}, inUse, idle, maxOpen, waits))
}

// A counter has no series before its first Add, and an increase() alert needs a sample from before the event.
func SeedAlertedSeries(ctx context.Context) {
	for _, outcome := range []string{"dropped", "error"} {
		for _, ranked := range []bool{false, true} {
			matchFinalize.Add(ctx, 0, matchFinalizeLabels(outcome, ranked))
		}
	}
	for _, stream := range []string{"game", "lobby"} {
		broadcastDrops.Add(ctx, 0, label("stream", stream))
	}
	sshPanics.Add(ctx, 0)
}
