package store

import (
	"slices"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/tristanmatthias/slk/internal/ui"
)

// A Query is one thing from Slack, loaded one at a time and as often as it
// needs to be. Data is what it is now: the last that was loaded, with the
// edits it doesn't have yet made to it. Treat it as read-only: everyone
// shares it.
type Query[T any] struct {
	Data T
	Has  bool  // it's been loaded, so Data is real
	Err  error // why the last load failed; Data is still the one before

	fetch func() (T, error)
	every time.Duration // 0 for what doesn't change

	base  T // as loaded, without the edits
	edits []*edit[T]
	busy  bool
	stale bool           // it has changed since the last load began
	n     atomic.Int64   // loads begun
	then  func() tea.Cmd // what to do with a load that worked

	changes int // goes up with each change
}

type edit[T any] struct {
	change func(T) T
	sent   bool
	at     int64 // loads begun by when Slack had it: later ones have it too
}

func query[T any](every time.Duration, fetch func() (T, error)) *Query[T] {
	return &Query[T]{fetch: fetch, every: every}
}

// Loading is whether it's on its way, or about to be.
func (q *Query[T]) Loading() bool { return q.busy || !q.Has && q.Err == nil }

// Loads is how many have begun.
func (q *Query[T]) Loads() int64 { return q.n.Load() }

// Use loads it, unless it's here or on its way already.
func (q *Query[T]) Use() tea.Cmd {
	if q.Has && !q.stale {
		return nil
	}
	return q.Refresh()
}

// Refresh loads it again, unless that's happening.
func (q *Query[T]) Refresh() tea.Cmd {
	if q.busy {
		return nil
	}
	q.busy, q.stale = true, false
	n, fetch := q.n.Add(1), q.fetch
	return func() tea.Msg {
		data, err := fetch()
		return doMsg{func() tea.Cmd { return q.loaded(n, data, err) }}
	}
}

// Invalidate loads it again because it has changed: if it's on its way, once
// more after that, as that may be from before. What nobody uses isn't loaded.
func (q *Query[T]) Invalidate() tea.Cmd {
	q.stale = true
	return q.catchUp()
}

// catchUp loads it again if it's out of date, and anyone has used it.
func (q *Query[T]) catchUp() tea.Cmd {
	if !q.stale || q.busy || !q.Has && q.Err == nil {
		return nil
	}
	return q.Refresh()
}

func (q *Query[T]) loaded(n int64, data T, err error) tea.Cmd {
	q.busy = false
	cmds := []tea.Cmd{ui.Emit(ChangedMsg{Loaded: q})}
	if err != nil && q.Has && q.Err == nil { // there's still the old to show: say so, once
		cmds = append(cmds, ui.Fail(err))
	}
	if q.Err = err; err == nil {
		q.base, q.Has = data, true
		q.edits = slices.DeleteFunc(q.edits, func(e *edit[T]) bool { return e.sent && n > e.at })
		q.work()
		if q.then != nil {
			cmds = append(cmds, q.then())
		}
	}
	q.changes++
	switch {
	case q.stale:
		cmds = append(cmds, q.Refresh())
	case q.every > 0:
		cmds = append(cmds, tea.Tick(q.every, func(time.Time) tea.Msg {
			return doMsg{func() tea.Cmd {
				if q.n.Load() != n { // loaded since: that one has its own timer
					return nil
				}
				return q.Refresh()
			}}
		}))
	}
	return tea.Batch(cmds...)
}

// work makes the edits to what was loaded.
func (q *Query[T]) work() {
	q.changes++
	q.Data = q.base
	for _, e := range q.edits {
		q.Data = e.change(q.Data)
	}
}

// Seed is data from before (the disk cache), shown until it's loaded:
// Use loads it, as it may be out of date.
func (q *Query[T]) Seed(data T) {
	q.base, q.Has, q.stale = data, true, true
	q.work()
}
