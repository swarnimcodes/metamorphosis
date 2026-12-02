package program

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestNextDay(t *testing.T) {
	id := func(n byte) uuid.UUID { return uuid.UUID{15: n} }
	days := []Day{{ID: id(1)}, {ID: id(2)}, {ID: id(3)}}
	at := func(h int) time.Time { return time.Date(2026, 12, 1, h, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		name string
		last map[uuid.UUID]time.Time
		want uuid.UUID
	}{
		{"nothing done starts at the first day", map[uuid.UUID]time.Time{}, id(1)},
		{"the day after the last one done", map[uuid.UUID]time.Time{id(1): at(8), id(2): at(9)}, id(3)},
		{"wraps round after the last day", map[uuid.UUID]time.Time{id(2): at(8), id(3): at(9)}, id(1)},
		{"the most recent one counts, not the highest", map[uuid.UUID]time.Time{id(3): at(8), id(1): at(9)}, id(2)},
		{"one day done", map[uuid.UUID]time.Time{id(2): at(8)}, id(3)},
	} {
		got := NextDay(days, c.last)
		if got == nil || *got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if NextDay(nil, nil) != nil {
		t.Error("a split with no days has no next day")
	}
	if got := NextDay(days[:1], map[uuid.UUID]time.Time{id(1): at(8)}); got == nil || *got != id(1) {
		t.Errorf("a single day repeats: %v", got)
	}
}
