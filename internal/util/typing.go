package util

import (
	"context"
	"math/rand"
	"time"
)

// Delay humano com variação realista (anti-detecção)
func HumanDelay(text string) time.Duration {
	l := len([]rune(text))

	// base por tamanho (não linear)
	var base time.Duration
	switch {
	case l < 20:
		base = 2200 * time.Millisecond
	case l < 60:
		base = 3500 * time.Millisecond
	case l < 120:
		base = 4800 * time.Millisecond
	default:
		base = 6200 * time.Millisecond
	}

	// jitter aleatório (ESSENCIAL)
	jitter := time.Duration(rand.Intn(1800)-600) * time.Millisecond

	// micro pausa (simula hesitação humana)
	extra := time.Duration(rand.Intn(1200)+400) * time.Millisecond

	delay := base + jitter + extra

	// limites de segurança
	if delay < 2*time.Second {
		delay = 2 * time.Second
	}
	if delay > 12*time.Second {
		delay = 12 * time.Second
	}

	return delay
}

// Sleep respeitando cancelamento (já está ótimo)
func SleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
