package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/query"
)

/* ─────────────────────────────────────────────────────────
 * ANSWER CACHE: the same question asked twice is computed once
 *   A dashboard asks ~40 questions, and every viewer of the same site and range asks the same
 *   ones (ranges are whole days, so they stay the same all day). Answers are kept in memory:
 *     past     every range ends before now: 15 minutes (those days are settled)
 *     current  a range runs into now: 45 seconds (fresh enough, and a burst of visitors after a
 *              launch post costs one computation instead of one each)
 *   Identical questions asked at the same moment wait for the one already running instead of
 *   starting their own. Only 200 answers are kept; errors are always asked again.
 * ───────────────────────────────────────────────────────── */

const (
	answerPastTTL    = 15 * time.Minute
	answerCurrentTTL = 45 * time.Second
	answerMax        = 4000
)

type answerEntry struct {
	status int
	body   any
	until  time.Time
	done   chan struct{} // closed when the answer is ready
}

type answerCache struct {
	mu sync.Mutex
	m  map[string]*answerEntry
}

func (s *Server) answers() *answerCache {
	s.answersOnce.Do(func() { s.answersMem = &answerCache{m: map[string]*answerEntry{}} })
	return s.answersMem
}

// ttlFor: how long an answer to spec may be kept
func ttlFor(spec query.Spec, now time.Time) time.Duration {
	ends := []*query.Range{spec.Range, spec.Compare}
	for _, r := range ends {
		if r == nil {
			continue
		}
		to, err := time.Parse(time.RFC3339Nano, r.To)
		if err != nil {
			// a whole day ("2026-11-15") runs to that day's end, wherever the viewer is
			if d, derr := time.Parse("2006-01-02", r.To); derr == nil {
				to, err = d.Add(38*time.Hour), nil
			}
		}
		if err != nil || to.After(now) {
			return answerCurrentTTL
		}
	}
	return answerPastTTL
}

// Ask answers a question for another part of the app just as /query does (share cards)
func (s *Server) Ask(ctx context.Context, project int64, raw []byte) (int, any) {
	return s.cachedAnswer(ctx, project, raw)
}

// cachedAnswer answers raw for project from memory when it can, else asks s.answer once
func (s *Server) cachedAnswer(ctx context.Context, project int64, raw []byte) (int, any) {
	spec, err := query.Parse(raw)
	if err != nil || spec.Range == nil {
		return s.answer(ctx, project, raw)
	}
	sum := sha256.Sum256(raw)
	key := fmt.Sprintf("%d|%s", project, hex.EncodeToString(sum[:]))
	now := time.Now()

	c := s.answers()
	c.mu.Lock()
	if e, ok := c.m[key]; ok {
		select {
		case <-e.done:
			if now.Before(e.until) {
				c.mu.Unlock()
				return e.status, e.body
			}
		default: // being worked out right now: wait for it
			c.mu.Unlock()
			select {
			case <-e.done:
				if e.status == 200 {
					return e.status, e.body
				}
				return s.answer(ctx, project, raw)
			case <-ctx.Done():
				return 499, problem("cancelled", "The request was cancelled.")
			}
		}
	}
	if len(c.m) > answerMax {
		for k, e := range c.m {
			select {
			case <-e.done:
				if now.After(e.until) {
					delete(c.m, k)
				}
			default:
			}
		}
		if len(c.m) > answerMax {
			c.m = map[string]*answerEntry{}
		}
	}
	e := &answerEntry{done: make(chan struct{})}
	c.m[key] = e
	c.mu.Unlock()

	// worked out apart from this request, so one viewer leaving does not cancel it for the others
	status, body := s.answer(context.WithoutCancel(ctx), project, raw)
	e.status, e.body = status, body
	e.until = time.Now().Add(ttlFor(spec, now))
	if status != 200 {
		e.until = time.Time{}
	}
	close(e.done)
	if status != 200 {
		c.mu.Lock()
		if c.m[key] == e {
			delete(c.m, key)
		}
		c.mu.Unlock()
	}
	return status, body
}
