package memo

import (
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGet_RendersAKeyOnce(t *testing.T) {
	t.Parallel()
	var m Memo[int, string]
	renders := 0
	for range 3 {
		assert.Equal(t, "seven", m.Get(7, func() string { renders++; return "seven" }))
	}
	assert.Equal(t, 1, renders)
	assert.Equal(t, "eight", m.Get(8, func() string { return "eight" }), "every key has its own value")
}

func TestGet_StartsOverWhenFullInsteadOfNoLongerStoring(t *testing.T) {
	t.Parallel()
	var m Memo[int, int]
	for key := range 3 * maxEntries {
		assert.Equal(t, key, m.Get(key, func() int { return key }))
		assert.Equal(t, key, m.Get(key, func() int { return -1 }), "key %d was rendered twice in a row", key)
	}
	assert.LessOrEqual(t, m.Len(), maxEntries)
}

func TestGet_ManySessionsStayUnderTheCap(t *testing.T) {
	t.Parallel()
	const sessions = 8
	var m Memo[int, string]
	var wg sync.WaitGroup
	for session := range sessions {
		wg.Go(func() {
			for i := range maxEntries {
				key := session*maxEntries/2 + i
				assert.Equal(t, strconv.Itoa(key), m.Get(key, func() string { return strconv.Itoa(key) }))
			}
		})
	}
	wg.Wait()
	assert.LessOrEqual(t, m.Len(), maxEntries+sessions, "only a store racing a clear may go uncounted")
}
