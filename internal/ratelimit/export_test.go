package ratelimit

func (s *SlidingWindow) WithMaxKeys(n int) *SlidingWindow {
	if n > 0 {
		s.maxKeys = n
	}
	return s
}

func (s *SlidingWindow) Size() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.logs)
}

func (s *SlidingWindow) EvictVisits() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.evictVisits
}
