package nlu

import (
	"sync"
	"time"
)

type ChatState struct {
	mu        sync.Mutex
	draft     Draft
	updatedAt time.Time // expira se o cliente sumir
}

func (s *ChatState) Apply(text string) Draft {
	s.mu.Lock()
	defer s.mu.Unlock()

	u := ParseUpdate(text)

	// garante draft inicializado
	if s.draft.SizeGrid == nil {
		s.draft = NewDraft()
	}

	s.draft.Merge(u)
	s.updatedAt = time.Now()
	return s.draft
}

func (s *ChatState) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.draft = NewDraft()
	s.updatedAt = time.Now()
}

func (s *ChatState) IsStale(maxAge time.Duration) bool {
	s.mu.Lock()
	updatedAt := s.updatedAt
	s.mu.Unlock()

	return !updatedAt.IsZero() && time.Since(updatedAt) > maxAge
}

func (s *ChatState) Snapshot() Draft {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.draft.SizeGrid == nil {
		s.draft = NewDraft()
	}
	return cloneDraft(s.draft)
}

func cloneDraft(in Draft) Draft {
	out := in
	out.SizeGrid = make(map[string]int, len(in.SizeGrid))
	for k, v := range in.SizeGrid {
		out.SizeGrid[k] = v
	}
	return out
}
