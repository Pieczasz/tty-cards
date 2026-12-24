// Package broadcaster is an in-process fan-out in which a full subscriber loses its oldest message.
package broadcaster

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
)

const subscriberBuffer = 256

var (
	ErrClosed     = errors.New("broadcaster is closed")
	ErrAtCapacity = errors.New("broadcaster is at subscriber capacity")
)

type Broadcaster[T any] struct {
	// Every send holds mu, or Unsubscribe's close races a send and two broadcasts drain one full channel.
	mu             sync.Mutex
	subscribers    map[<-chan T]*subscriber[T]
	nextID         int
	closed         bool
	maxSubscribers int
	dropped        atomic.Int64
	logger         func() *slog.Logger
}

type subscriber[T any] struct {
	id         int
	ch         chan T
	warnedFull bool
}

func New[T any](maxSubscribers int, logger func() *slog.Logger) *Broadcaster[T] {
	return &Broadcaster[T]{
		subscribers:    make(map[<-chan T]*subscriber[T], maxSubscribers),
		maxSubscribers: maxSubscribers,
		logger:         logger,
	}
}

func (b *Broadcaster[T]) Subscribe() (<-chan T, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return nil, ErrClosed
	}
	if len(b.subscribers) >= b.maxSubscribers {
		return nil, fmt.Errorf("%w of %d", ErrAtCapacity, b.maxSubscribers)
	}

	ch := make(chan T, subscriberBuffer)
	b.subscribers[ch] = &subscriber[T]{ch: ch, id: b.nextID}
	b.nextID++
	return ch, nil
}

func (b *Broadcaster[T]) Unsubscribe(ch <-chan T) {
	b.mu.Lock()
	defer b.mu.Unlock()

	sub, ok := b.subscribers[ch]
	if !ok {
		return
	}
	delete(b.subscribers, ch)
	close(sub.ch)
}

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
		b.warnOnceFull(sub)
		sub.replaceOldest(msg)
	}
}

func (s *subscriber[T]) trySend(msg T) bool {
	select {
	case s.ch <- msg:
		return true
	default:
		return false
	}
}

func (b *Broadcaster[T]) warnOnceFull(s *subscriber[T]) {
	if s.warnedFull {
		return
	}
	s.warnedFull = true
	b.logger().Warn("broadcaster channel is full, dropping oldest messages", "subscriber_id", s.id)
}

func (s *subscriber[T]) replaceOldest(msg T) {
	select {
	case <-s.ch:
	default:
	}
	s.ch <- msg
}

func (b *Broadcaster[T]) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}
	b.closed = true

	for _, sub := range b.subscribers {
		close(sub.ch)
	}
	clear(b.subscribers)
}

func (b *Broadcaster[T]) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subscribers)
}

func (b *Broadcaster[T]) Dropped() int64 {
	return b.dropped.Load()
}
