package policy

import (
	"sync"
	"time"
)

type AntiSpam struct {
	mu sync.Mutex

	// params
	window    time.Duration
	threshold int
	cooldown  time.Duration

	// state
	events  map[string][]time.Time // key -> timestamps recentes (key pode ser chatJID, "chat:<id>", "sender:<id>", etc.)
	blocked map[string]time.Time   // key -> bloqueado até
}

func NewAntiSpam(window time.Duration, threshold int, cooldown time.Duration) *AntiSpam {
	return &AntiSpam{
		window:    window,
		threshold: threshold,
		cooldown:  cooldown,
		events:    make(map[string][]time.Time),
		blocked:   make(map[string]time.Time),
	}
}

// Observe registra um evento na chave informada e aplica rate limit.
// A "key" pode ser chatJID, senderJID ou um prefixo do tipo "chat:<id>" / "sender:<id>".
// Retorna (allowed, blockedUntil). Se allowed=true, blockedUntil é zero.
func (a *AntiSpam) Observe(key string, now time.Time) (bool, time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()

	// 1) Se já está bloqueado
	if until, ok := a.blocked[key]; ok {
		if now.Before(until) {
			return false, until
		}
		delete(a.blocked, key)
	}

	// 2) Mantém apenas timestamps dentro da janela
	cut := now.Add(-a.window)
	ts := a.events[key]

	keep := ts[:0] // reutiliza array do slice, sem alocar
	for _, t := range ts {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}

	// 3) Adiciona evento atual
	keep = append(keep, now)
	a.events[key] = keep

	// 4) Estourou limiar ⇒ bloqueia
	if len(keep) >= a.threshold {
		until := now.Add(a.cooldown)
		a.blocked[key] = until

		// opcional: limpa pra não crescer
		delete(a.events, key)

		return false, until
	}

	return true, time.Time{}
}

// GC limpa estado expirado (bloqueios vencidos e eventos fora da janela).
func (a *AntiSpam) GC(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()

	// remove bloqueios expirados
	for k, until := range a.blocked {
		if !now.Before(until) {
			delete(a.blocked, k)
		}
	}

	// remove/compacta históricos velhos
	cut := now.Add(-a.window)
	for k, ts := range a.events {
		keep := ts[:0]
		for _, t := range ts {
			if t.After(cut) {
				keep = append(keep, t)
			}
		}
		if len(keep) == 0 {
			delete(a.events, k)
		} else {
			a.events[k] = keep
		}
	}
}
