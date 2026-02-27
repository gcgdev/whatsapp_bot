package util

import "sync"

type History struct {
	mu   sync.Mutex
	max  int
	msgs []string
}

func NewHistory(max int) *History {
	return &History{
		max:  max,
		msgs: make([]string, 0, max),
	}
}

func (h *History) Add(s string) {
	if s == "" {
		return
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	h.msgs = append(h.msgs, s)

	if len(h.msgs) > h.max {
		// mantém só os últimos N
		h.msgs = h.msgs[len(h.msgs)-h.max:]
	}
}

func (h *History) Snapshot() []string {
	h.mu.Lock()
	defer h.mu.Unlock()

	out := make([]string, len(h.msgs))
	copy(out, h.msgs)
	return out
}

func (h *History) Reset() {
	h.mu.Lock()
	h.msgs = h.msgs[:0]
	h.mu.Unlock()
}
