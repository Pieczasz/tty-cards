// Package memo keeps rendered pieces that every session draws alike.
package memo

import (
	"sync"
	"sync/atomic"
)

const maxEntries = 4096

type Memo[K comparable, V any] struct {
	entries sync.Map
	stored  atomic.Int64
}

// Get shares one value between every caller, so nobody may change what it returns.
func (m *Memo[K, V]) Get(key K, render func() V) V {
	if cached, ok := m.entries.Load(key); ok {
		value, _ := cached.(V)
		return value
	}
	value := render()
	m.store(key, value)
	return value
}

func (m *Memo[K, V]) store(key K, value V) {
	if m.stored.Add(1) > maxEntries {
		m.Clear()
		m.stored.Add(1)
	}
	m.entries.Store(key, value)
}

func (m *Memo[K, V]) Clear() {
	m.stored.Store(0)
	m.entries.Clear()
}

func (m *Memo[K, V]) Len() int {
	n := 0
	m.entries.Range(func(_, _ any) bool {
		n++
		return true
	})
	return n
}
