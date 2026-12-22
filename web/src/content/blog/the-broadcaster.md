---
title: "Broadcaster"
description: "How tty.cards fans game events out to every connected player: one generic in-memory broadcaster, buffered channels, and latest-wins dropping."
date: 2026-08-07
draft: false
---

When the game needed a way to tell every player at a table that something had
happened, a library felt like the wrong shape. What the problem wanted was a fan-out
with a buffer per subscriber and an explicit drop policy. That is small enough to own
outright.

## What it is

`internal/broadcaster/broadcaster.go` is under 140 lines and generic over the
message type:

```go
// internal/broadcaster/broadcaster.go
type Broadcaster[T any] struct {
	// Every send holds mu, or Unsubscribe's close races a send and two broadcasts drain one full channel.
	mu             sync.Mutex
	subscribers    map[<-chan T]*subscriber[T]
	nextID         int
	closed         bool
	maxSubscribers int
	dropped        atomic.Int64
}
```

`Subscribe()` hands back a `<-chan T` with a 256-slot buffer. `Broadcast(msg)` walks
the map and sends to each subscriber. `Unsubscribe(ch)` finds the channel, deletes it
and closes it. The lobby uses it for `lobby.Event` and the game engine for
`game.Event`: one type, two instantiations. No topics, no routing keys, no acks.

## What happens when a reader falls behind

The interesting decision is what to do when a subscriber is not draining fast enough.
The obvious options are block or drop, and blocking is out: the engine broadcasts
while it holds its table mutex, so one slow reader would stall the whole table.

So it drops. The first version dropped the *new* message when a buffer was full. It
now drops the oldest one instead:

```go
// internal/broadcaster/broadcaster.go
func (b *Broadcaster[T]) Broadcast(msg T) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}

	for _, sub := range b.subscribers {
		if sub.trySend(msg) {
			continue
		}
		b.dropped.Add(1)
		sub.replaceOldest(msg)
	}
}

func (s *subscriber[T]) replaceOldest(msg T) {
	if !s.warnedFull {
		s.warnedFull = true
		slog.Warn("broadcaster channel is full, dropping oldest messages", "subscriber_id", s.id)
	}
	select {
	case <-s.ch:
	default:
	}
	s.ch <- msg
}
```

`trySend` is a `select` with a `default`: it reports whether the message fit.

The direction matters because of what a `game.Event` is. It carries no table state,
only a type, a player ID and an end reason. When a game view receives one, it reads
the current state from the engine and redraws. So an old event is worth almost nothing
once a newer one is queued behind it. The event the lobby waits for to record a match,
`EventGameEnded`, is the last one a table sends, so keeping the newest also keeps that.

It is not free. `EventPlayerIdle` is what sends a player who missed three turns back to
the home screen, and a view that fell 256 events behind could lose it. That is the
price of a table that never waits for its slowest terminal.

## The send that cannot block

The last line of `replaceOldest` is a bare `s.ch <- msg`, no `select`, on a channel
that was full a moment ago. That looks like it could block.

It cannot, because of the comment on `mu`. Every send happens with the broadcaster's
mutex held, so between taking one item out and putting one in, nothing else can
refill the slot. The receiver can only make more room. The same lock is why
`Unsubscribe` can close a channel safely: no send can be running at that moment, so
there is no "send on closed channel" panic.

This used to be a `sync.RWMutex`, with `Broadcast` taking the read lock. That was
fine while a full buffer simply dropped the message. Once a full buffer meant "take
one out, put one in", two broadcasts running at once could each drain the same
channel and steal each other's messages, so `Broadcast` now takes the lock
exclusively. Drops are counted in an atomic, and the lobby's watcher reports the
total as a metric when the game ends.

## Subscribe returns an error

`Subscribe` used to return an already-closed channel when the broadcaster was full
or shut down. That reads fine until you look at it from the caller's side:

```go
ch := b.Subscribe()
for ev := range ch { ... }   // exits immediately. why?
```

Inside a `range`, a closed channel looks exactly like a game that ended. A view
given one would sit there having received nothing, with no way to tell whether the
game was over or it never got attached. So now:

```go
// internal/broadcaster/broadcaster.go
var (
	ErrClosed     = errors.New("broadcaster is closed")
	ErrAtCapacity = errors.New("broadcaster is at subscriber capacity")
)
```

The caller has to look. The lobby and game views log the error and put a line on
screen (`internal/tui/views/lobbyview/lobby.go`), so a capacity that is too low shows
up as a message rather than a roster that silently stops updating. The lobby also
refuses to start a game if its own watcher cannot subscribe to it.

## Capacity is two feeds per seat plus eight

Engines size their broadcaster with a function whose constant names explain the
numbers (`internal/game/engine.go`):

```go
// internal/game/engine.go
const (
	feedsPerSeatWithReconnect  = 2
	spareFeedsWithLobbyWatcher = 8
)

func FeedCapacity(seats int) int {
	return feedsPerSeatWithReconnect*seats + spareFeedsWithLobbyWatcher
}
```

One feed is the live seat. The second covers a reconnect that overlaps the old
session's teardown. The spare eight hold the lobby's watcher, the goroutine that waits
for the game to end so it can record the result, plus some headroom. A lobby calls the
same function with the most players its game allows.

Get that number wrong and a real player is the one who gets refused, which is the
worst thing to run out of.

## What it does not do

One process, one node. Subscribers are map entries in memory. If tty.cards ever runs
on two servers, this gets replaced by a real pub/sub (`docs/deferred.md` names
Watermill over Redis), and nothing of this file survives. The package comment says
"in-process" up front.

For a game where a session lasts a few minutes and everyone at a table is attached to
the same process anyway, that is a fine place to stop.
