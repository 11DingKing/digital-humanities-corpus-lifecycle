package clock_test

import (
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/clock"
	"sync"
	"testing"
	"time"
)

func TestManualClockAdvanceAndSet(t *testing.T) {
	start := time.Date(2026, 8, 26, 0, 0, 0, 123, time.FixedZone("east", 8*3600))
	c := clock.NewManual(start)
	if c.Now().Location() != time.UTC {
		t.Fatal("manual clock should normalize UTC")
	}
	c.Advance(90 * time.Minute)
	if !c.Now().Equal(start.Add(90 * time.Minute)) {
		t.Fatalf("advance failed %s", c.Now())
	}
	target := start.Add(-time.Hour)
	c.Set(target)
	if !c.Now().Equal(target) {
		t.Fatalf("set failed %s", c.Now())
	}
}
func TestManualClockConcurrentReadersAndWriters(t *testing.T) {
	c := clock.NewManual(time.Unix(0, 0))
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = c.Now()
			}
		}()
	}
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				c.Advance(time.Nanosecond)
			}
		}()
	}
	wg.Wait()
	if c.Now().Before(time.Unix(0, 0)) {
		t.Fatal("clock moved backwards")
	}
}
func TestRealClockIsUTC(t *testing.T) {
	now := clock.Real{}.Now()
	if now.Location() != time.UTC {
		t.Fatalf("real clock location %s", now.Location())
	}
	if time.Since(now) > time.Second {
		t.Fatalf("real clock is stale %s", now)
	}
}
