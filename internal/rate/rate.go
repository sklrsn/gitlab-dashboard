// Package rate counts events over the last few minutes in fixed-size
// buckets, so memory stays the same however busy it gets.
package rate

import (
	"sync"
	"time"
)

const (
	bucket  = 10 * time.Second
	buckets = 30 // 5 minutes
)

// Window counts events in the last 5 minutes. The zero value is ready to use.
type Window struct {
	mu     sync.Mutex
	counts [buckets]uint32
	slots  [buckets]int64 // which 10-second slot each bucket holds
}

func (w *Window) Add(now time.Time) {
	slot := now.UnixNano() / int64(bucket)
	i := slot % buckets
	w.mu.Lock()
	if w.slots[i] != slot {
		w.slots[i], w.counts[i] = slot, 0
	}
	w.counts[i]++
	w.mu.Unlock()
}

// Count returns the events in the last span (at most 5 minutes, rounded to 10 s).
func (w *Window) Count(now time.Time, span time.Duration) int {
	cur := now.UnixNano() / int64(bucket)
	n := int64(span / bucket)
	n = max(1, min(n, buckets))
	w.mu.Lock()
	defer w.mu.Unlock()
	total := 0
	for i := range buckets {
		if s := w.slots[i]; s > cur-n && s <= cur {
			total += int(w.counts[i])
		}
	}
	return total
}
