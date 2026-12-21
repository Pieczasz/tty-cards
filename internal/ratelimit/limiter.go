// Package ratelimit is the per-network sliding-window limiter shared by the ssh server, the stats API and the lobby.
package ratelimit

import (
	"slices"
	"sync"
	"time"
)

const (
	defaultMaxKeys = 10_000
	sweepEvery     = 64
)

type SlidingWindow struct {
	mu          sync.Mutex
	limit       int
	window      time.Duration
	logs        map[string][]time.Time
	ops         uint64
	maxKeys     int
	evictVisits uint64
}

func New(limit int, window time.Duration) *SlidingWindow {
	return &SlidingWindow{
		limit:   limit,
		window:  window,
		logs:    make(map[string][]time.Time),
		maxKeys: defaultMaxKeys,
	}
}

func (s *SlidingWindow) Allow(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	threshold := now.Add(-s.window)

	timestamps := filterExpired(s.logs[key], threshold)
	if len(timestamps) == 0 {
		delete(s.logs, key)
	} else {
		s.logs[key] = timestamps
	}

	if len(timestamps) >= s.limit {
		return false
	}

	if _, exists := s.logs[key]; !exists && len(s.logs) >= s.maxKeys {
		s.evictOneLocked()
	}

	s.logs[key] = append(timestamps, now)

	s.ops++
	if s.ops%sweepEvery == 0 {
		s.evictExpiredLocked(threshold)
	}
	return true
}

func (s *SlidingWindow) Refund(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	timestamps := s.logs[key]
	switch len(timestamps) {
	case 0:
	case 1:
		delete(s.logs, key)
	default:
		s.logs[key] = timestamps[:len(timestamps)-1]
	}
}

func filterExpired(timestamps []time.Time, threshold time.Time) []time.Time {
	return slices.DeleteFunc(timestamps, func(t time.Time) bool { return !t.After(threshold) })
}

func (s *SlidingWindow) evictExpiredLocked(threshold time.Time) {
	for key, timestamps := range s.logs {
		valid := filterExpired(timestamps, threshold)
		if len(valid) == 0 {
			delete(s.logs, key)
		} else {
			s.logs[key] = valid
		}
	}
}

func (s *SlidingWindow) evictOneLocked() {
	for key := range s.logs {
		s.evictVisits++
		delete(s.logs, key)
		return
	}
}
