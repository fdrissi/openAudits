package jobs_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/testkit"
)

func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

func add(t *testing.T, database *db.DB, key, payload string, now time.Time) {
	t.Helper()
	if err := jobs.Add(t.Context(), database.Write, "test", key, payload, now); err != nil {
		t.Fatal(err)
	}
}

func TestRetry(t *testing.T) {
	database, now, tries := testkit.Database(t), testkit.Start, 0
	queue := jobs.New(database, quiet(), func() time.Time { return now })
	queue.Handle("test", func(context.Context, []byte) error {
		tries++
		if tries == 2 {
			panic("a crash is a failure too")
		}
		if tries < 7 {
			return errors.New("not today")
		}
		return nil
	})
	add(t, database, "one", "", now)
	for i, wait := range []time.Duration{0, 2 * time.Second, 10 * time.Second, time.Minute, 5 * time.Minute, time.Hour, time.Hour} {
		if wait > 0 {
			now = now.Add(wait - time.Second)
			if err := queue.RunDue(t.Context()); err != nil || tries != i {
				t.Fatalf("a second too early: %d tries, want %d (%v)", tries, i, err)
			}
			now = now.Add(time.Second)
		}
		if err := queue.RunDue(t.Context()); err != nil || tries != i+1 {
			t.Fatalf("%d tries, want %d (%v)", tries, i+1, err)
		}
		waiting, failures, _, err := jobs.State(t.Context(), database.Read, "one")
		if done := i == 6; err != nil || waiting == done || (!done && failures != i+1) {
			t.Errorf("after try %d: waiting %v, %d failures, %v", i+1, waiting, failures, err)
		}
	}
	now = now.Add(24 * time.Hour)
	if err := queue.RunDue(t.Context()); err != nil || tries != 7 {
		t.Errorf("a job that is done ran again: %d tries, %v", tries, err)
	}
}

func TestSameKeyIsOneJob(t *testing.T) {
	database := testkit.Database(t)
	var got []string
	queue := jobs.New(database, quiet(), func() time.Time { return testkit.Start })
	queue.Handle("test", func(_ context.Context, payload []byte) error {
		got = append(got, string(payload))
		return nil
	})
	add(t, database, "a", "first", testkit.Start)
	add(t, database, "a", "second", testkit.Start)
	add(t, database, "b", "third", testkit.Start)
	if err := queue.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	add(t, database, "a", "again", testkit.Start)
	if err := queue.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	if want := []string{`"first"`, `"third"`, `"again"`}; !slices.Equal(got, want) {
		t.Errorf("ran %v, want %v", got, want)
	}
}

func TestStoppingIsNotAFailure(t *testing.T) {
	database := testkit.Database(t)
	started := make(chan struct{})
	queue := jobs.New(database, quiet(), time.Now)
	queue.Handle("test", func(ctx context.Context, _ []byte) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	ctx, stop := context.WithCancel(t.Context())
	var work sync.WaitGroup
	work.Go(func() { queue.Run(ctx) })
	add(t, database, "one", "", time.Now())
	queue.Wake()
	<-started
	stop()
	work.Wait()
	waiting, failures, _, err := jobs.State(t.Context(), database.Read, "one")
	if !waiting || failures != 0 || err != nil {
		t.Errorf("waiting %v with %d failures, %v; want it to run again after the next start", waiting, failures, err)
	}
}

// A job that asks to come back has not failed, however often it asks.
func TestAgainIsNotAFailure(t *testing.T) {
	database, now, calls := testkit.Database(t), testkit.Start, 0
	queue := jobs.New(database, quiet(), func() time.Time { return now })
	queue.Handle("test", func(context.Context, []byte) error {
		if calls++; calls < 9 {
			return jobs.Again{At: now.Add(7 * time.Second)}
		}
		return nil
	})
	add(t, database, "one", "", now)
	for i := range 9 {
		if err := queue.RunDue(t.Context()); err != nil || calls != i+1 {
			t.Fatalf("%d calls, want %d (%v)", calls, i+1, err)
		}
		waiting, failures, next, err := jobs.State(t.Context(), database.Read, "one")
		if err != nil || failures != 0 || waiting != (i < 8) || waiting && !next.Equal(now.Add(7*time.Second)) {
			t.Fatalf("after call %d: waiting %v, %d failures, next %v, %v", i+1, waiting, failures, next, err)
		}
		now = now.Add(7 * time.Second)
	}
}

// What made it wanted sooner can have come after the job looked at it.
func TestHurriedWhileItRuns(t *testing.T) {
	database, now, calls := testkit.Database(t), testkit.Start, 0
	queue := jobs.New(database, quiet(), func() time.Time { return now })
	queue.Handle("test", func(ctx context.Context, _ []byte) error {
		if calls++; calls == 1 {
			now = now.Add(time.Second)
			if err := jobs.Hurry(ctx, database.Write, "one", now); err != nil {
				return err
			}
		}
		return jobs.Again{At: now.Add(time.Hour)}
	})
	add(t, database, "one", "", now)
	if err := queue.RunDue(t.Context()); err != nil || calls != 2 {
		t.Errorf("%d calls, want 2 (%v)", calls, err)
	}
	if _, _, next, err := jobs.State(t.Context(), database.Read, "one"); err != nil || !next.Equal(now.Add(time.Hour)) {
		t.Errorf("next at %v, %v", next, err)
	}
}

func TestEachKindHasItsOwnLimit(t *testing.T) {
	database := testkit.Database(t)
	queue := jobs.New(database, quiet(), func() time.Time { return testkit.Start })
	var limit time.Duration
	queue.HandleFor("test", 9*time.Minute, func(ctx context.Context, _ []byte) error {
		end, _ := ctx.Deadline()
		limit = time.Until(end)
		return nil
	})
	add(t, database, "one", "", testkit.Start)
	if err := queue.RunDue(t.Context()); err != nil || limit < 8*time.Minute || limit > 9*time.Minute {
		t.Errorf("the job had %v, %v", limit, err)
	}
}

// Only a job that is done can be asked for again, and it starts from no failures.
func TestRedo(t *testing.T) {
	database, runs, fails := testkit.Database(t), 0, true
	queue := jobs.New(database, quiet(), func() time.Time { return testkit.Start })
	queue.Handle("test", func(_ context.Context, payload []byte) error {
		runs++
		if string(payload) != `"kept"` {
			t.Errorf("it ran with %s", payload)
		}
		if fails {
			return errors.New("not yet")
		}
		return nil
	})
	redo := func(key string) bool {
		t.Helper()
		found, err := jobs.Redo(t.Context(), database.Write, key, testkit.Start)
		if err != nil {
			t.Fatal(err)
		}
		if err := queue.RunDue(t.Context()); err != nil {
			t.Fatal(err)
		}
		return found
	}
	add(t, database, "a", "kept", testkit.Start)
	if redo("a") || runs != 1 {
		t.Errorf("one that waits was found, or ran %d times", runs)
	}
	fails = false
	if err := jobs.Hurry(t.Context(), database.Write, "a", testkit.Start); err != nil {
		t.Fatal(err)
	}
	if redo("a") || runs != 2 {
		t.Errorf("one that waits after a failure was found, or ran %d times", runs)
	}
	fails = true
	if !redo("a") || runs != 3 {
		t.Errorf("one that is done was not found, or ran %d times", runs)
	}
	if waiting, failures, _, err := jobs.State(t.Context(), database.Read, "a"); !waiting || failures != 1 || err != nil {
		t.Errorf("after it failed again: waiting %v, %d failures, %v", waiting, failures, err)
	}
	if redo("b") {
		t.Error("one that there never was is found")
	}
}
