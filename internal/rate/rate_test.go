package rate

import (
	"testing"
	"time"
)

func TestWindow(t *testing.T) {
	var w Window
	t0 := time.Unix(1_700_000_000, 0)
	for i := range 6 {
		w.Add(t0.Add(time.Duration(i) * 30 * time.Second)) // one every 30 s for 3 minutes
	}
	now := t0.Add(150 * time.Second)
	if got := w.Count(now, time.Minute); got != 2 {
		t.Errorf("last minute: %d", got)
	}
	if got := w.Count(now, 5*time.Minute); got != 6 {
		t.Errorf("last 5 minutes: %d", got)
	}
	if got := w.Count(now.Add(10*time.Minute), 5*time.Minute); got != 0 {
		t.Errorf("old events expire: %d", got)
	}
}
