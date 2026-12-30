package storages_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/audits"
	"audit/internal/model"
	"audit/internal/testkit"
)

// moving is a kit with files on this computer and an empty bucket in use.
func moving(t *testing.T, files int, wait ...time.Duration) (k *kit, at *testkit.S3Server, to string, photos []string) {
	t.Helper()
	k = newKit(t, wait...)
	// The pictures of the sample checklists are there too. They only make the numbers harder to read.
	k.exec(`UPDATE files SET archived_at = created_at`)
	for n := range files {
		photos = append(photos, k.add(n))
	}
	at, to = k.bucket()
	return k, at, to, photos
}

func (k *kit) start(from string) *model.StorageMove {
	k.t.Helper()
	list, err := k.storages.StartMove(k.t.Context(), k.company, from)
	if err != nil {
		k.t.Fatal(err)
	}
	return list.Move
}

// is checks the last move.
func (k *kit) is(step string, status model.MoveStatus, moved, total, failed int) *model.StorageMove {
	k.t.Helper()
	m := k.list().Move
	if m == nil || m.Status != status || m.Moved != moved || m.Total != total || m.Failed != failed || len(m.Failures) != failed {
		k.t.Errorf("%s: %+v, want %s with %d of %d, %d failed", step, m, status, moved, total, failed)
	}
	return m
}

// nothingLeft checks that the bucket has the copies that files point to, and no other.
func (k *kit) nothingLeft(step string, at *testkit.S3Server, id string) {
	k.t.Helper()
	k.work(7 * time.Hour)
	if got, want := len(at.Keys()), k.count(`SELECT count(*) FROM file_copies WHERE storage_id = ?`, id); got != want {
		k.t.Errorf("%s: %d files in the bucket, want %d", step, got, want)
	}
}

// onPut does something once, when the nth new file arrives in the bucket.
func onPut(at *testkit.S3Server, nth int, do func()) {
	var once sync.Once
	var mu sync.Mutex
	puts := 0
	at.Break(func(method, key string) testkit.S3Fault {
		mu.Lock()
		if method == "PUT" && strings.Contains(key, "/files/") {
			puts++
		}
		now := puts == nth
		mu.Unlock()
		if now {
			once.Do(do)
		}
		return testkit.S3Fault{}
	})
}

func TestMove(t *testing.T) {
	t.Parallel()
	k, at, to, photos := moving(t, 60) // more than one batch
	k.start(local)
	k.is("started", model.MoveStatusRunning, 0, 60, 0)
	k.start(local) // sent twice
	if n := k.count(`SELECT count(*) FROM jobs WHERE kind = 'move-files'`); n != 1 {
		t.Errorf("%d jobs", n)
	}
	k.work(0)
	k.is("after the job", model.MoveStatusDone, 60, 60, 0)
	for n, id := range photos {
		k.opens(id, n, to)
		if _, err := os.Stat(filepath.Join(k.dir, "storage", "files", id[len(id)-2:], id)); err != nil {
			t.Errorf("the old copy of %d is gone: %v", n, err)
		}
	}
	if s := k.one(to); s.Files != 60 {
		t.Errorf("%+v", s)
	}

	// Finished twice does nothing: no job, no request, the same numbers.
	at.Lock()
	asked := len(at.Requests)
	at.Unlock()
	k.start(local)
	k.is("done and started again", model.MoveStatusDone, 60, 60, 0)
	k.work(0)
	at.Lock()
	if len(at.Requests) != asked || k.count(`SELECT count(*) FROM jobs WHERE kind = 'move-files'`) != 1 {
		t.Errorf("a finished move asked %d more times", len(at.Requests)-asked)
	}
	at.Unlock()
	k.nothingLeft("at the end", at, to)

	// And back again.
	if _, err := k.storages.Use(t.Context(), k.company, local); err != nil {
		t.Fatal(err)
	}
	k.start(to)
	k.work(0)
	k.is("back", model.MoveStatusDone, 60, 60, 0)
	k.opens(photos[0], 0, local)
	if _, err := k.storages.Remove(t.Context(), k.company, to); err != nil {
		t.Errorf("an empty one stays: %v", err)
	}
	if n := len(at.Keys()); n != 60 {
		t.Errorf("%d files in the bucket, and a move deletes none", n)
	}
}

func TestMoveStopsAndCarriesOn(t *testing.T) {
	t.Parallel()
	k, at, to, photos := moving(t, 6)
	onPut(at, 3, func() {
		if _, err := k.storages.StopMove(t.Context(), k.company); err != nil {
			t.Error(err)
		}
	})
	k.start(local)
	k.work(0)
	if m := k.is("stopped", model.MoveStatusStopped, 2, 6, 0); m.Reason != "" {
		t.Errorf("reason %q", m.Reason)
	}
	for n, id := range photos {
		if got, err := k.read(id); got != text(n) || err != nil {
			t.Errorf("while it is stopped file %d is %q, %v", n, got, err)
		}
	}
	k.nothingLeft("stopped", at, to)
	k.is("later", model.MoveStatusStopped, 2, 6, 0)

	if _, err := k.storages.StopMove(t.Context(), k.company); err != nil {
		t.Errorf("stopped twice: %v", err)
	}
	k.start(local)
	k.is("carries on", model.MoveStatusRunning, 2, 6, 0)
	k.work(0)
	k.is("done", model.MoveStatusDone, 6, 6, 0)
	for n, id := range photos {
		k.opens(id, n, to)
	}
	k.nothingLeft("done", at, to)
}

// The program ends in the middle of a file. The next start carries on, and the copies nobody uses go.
func TestMoveAfterACrash(t *testing.T) {
	t.Parallel()
	k, at, to, photos := moving(t, 3)
	ctx, crash := context.WithCancel(t.Context())
	defer crash()
	onPut(at, 2, crash)
	k.start(local)
	if err := k.queue.RunDue(ctx); err == nil {
		t.Fatal("it did not end")
	}
	if n := k.count(`SELECT count(*) FROM file_copies WHERE storage_id = ?`, to); n != 1 {
		t.Errorf("%d are moved", n)
	}
	k.work(0)
	k.is("after the next start", model.MoveStatusDone, 3, 3, 0)
	for n, id := range photos {
		k.opens(id, n, to)
	}
	k.nothingLeft("after the next start", at, to)
}

func TestMoveNoticesAChangedFile(t *testing.T) {
	t.Parallel()
	k, at, to, photos := moving(t, 4)
	path := func(n int) string {
		var key string
		k.scan(&key, `SELECT key FROM file_copies WHERE file_id = ?`, photos[n])
		return filepath.Join(k.dir, "storage", key)
	}
	first := path(1)
	if err := errors.Join(os.WriteFile(first, []byte("the text of file 9"), 0o600), os.Remove(path(2))); err != nil {
		t.Fatal(err)
	}
	k.start(local)
	k.work(0)
	m := k.is("with two broken files", model.MoveStatusDone, 2, 4, 2)
	for i, want := range map[int]string{0: "What came back from This computer is not what was stored there.", 1: "The file is not in This computer any more."} {
		if f := m.Failures[i]; f.FileID != photos[i+1] || f.AuditID != k.audit || f.Name == "" || f.Reason != want {
			t.Errorf("failure %+v, want %q", f, want)
		}
	}
	if at := k.at(photos[1]); at != local {
		t.Errorf("a broken file is in %s", at)
	}
	k.opens(photos[3], 3, to)
	k.nothingLeft("with two broken files", at, to)

	// Put right by hand, then started once more.
	if err := os.WriteFile(first, []byte(text(1)), 0o600); err != nil {
		t.Fatal(err)
	}
	k.start(local)
	k.work(0)
	k.is("one put right", model.MoveStatusDone, 1, 2, 1)
	k.opens(photos[1], 1, to)
}

// What the bucket has is read back before anything points to it.
func TestMoveReadsBack(t *testing.T) {
	t.Parallel()
	for name, fault := range map[string]testkit.S3Fault{"another file": {Other: []byte(text(9))}, "nothing": {Status: 404, Code: "NoSuchKey"}, "half": {Cut: true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			k, at, to, photos := moving(t, 2)
			at.Break(func(method, key string) testkit.S3Fault {
				if method == "GET" && strings.Contains(key, photos[0]) {
					return fault
				}
				return testkit.S3Fault{}
			})
			k.start(local)
			k.work(0)
			k.is("one did not arrive", model.MoveStatusDone, 1, 2, 1)
			k.opens(photos[0], 0, local)
			k.opens(photos[1], 1, to)
			k.nothingLeft("one did not arrive", at, to)
		})
	}
}

func TestMoveWhilePhotosComeAndGo(t *testing.T) {
	t.Parallel()
	k, at, to, photos := moving(t, 4)
	var added string
	onPut(at, 2, func() {
		// The one that is on its way is taken away, the next one gets another place, and a new one arrives.
		if err := k.audits.RemoveFile(t.Context(), k.me(), photos[1]); err != nil {
			t.Error(err)
		}
		at.Break(nil)
		added = k.add(7)
	})
	k.start(local)
	k.work(0)
	k.is("done", model.MoveStatusDone, 3, 3, 0)
	if _, err := k.read(photos[1]); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("the removed one: %v", err)
	}
	k.opens(added, 7, to)
	k.opens(photos[2], 2, to)
	k.nothingLeft("done", at, to)
}

// A copy that is not the one that was read any more is left alone.
func TestMoveNeverPointsAtAnOldCopy(t *testing.T) {
	t.Parallel()
	k, at, to, photos := moving(t, 1)
	onPut(at, 1, func() {
		var key string
		k.scan(&key, `SELECT key FROM file_copies WHERE file_id = ?`, photos[0])
		folder := filepath.Join(k.dir, "storage")
		if err := os.WriteFile(filepath.Join(folder, filepath.Dir(key), "new.txt"), []byte(text(5)), 0o600); err != nil {
			t.Error(err)
		}
		k.exec(`UPDATE file_copies SET key = ?, sha256 = ? WHERE file_id = ?`, filepath.Dir(key)+"/new.txt", hash(text(5)), photos[0])
	})
	k.start(local)
	k.work(0)
	k.is("done", model.MoveStatusDone, 1, 1, 0)
	k.opens(photos[0], 5, to) // the new content, from the second time round
	k.nothingLeft("done", at, to)
}

func TestMoveWaitsForAStorageThatIsAway(t *testing.T) {
	t.Parallel()
	k, at, to, photos := moving(t, 3, silence)
	at.Break(func(string, string) testkit.S3Fault { return testkit.S3Fault{Silent: true} })
	k.start(local)
	k.work(0)
	if m := k.is("no answer", model.MoveStatusRunning, 0, 3, 0); !strings.HasPrefix(m.Reason, "Our photos: The storage does not answer.") {
		t.Errorf("reason %q", m.Reason)
	}
	k.opens(photos[0], 0, local)
	at.Break(nil)
	k.work(time.Minute)
	if m := k.is("it answers again", model.MoveStatusDone, 3, 3, 0); m.Reason != "" {
		t.Errorf("reason %q", m.Reason)
	}
	k.nothingLeft("it answers again", at, to)
}

func TestMoveStopsWhenNothingWorks(t *testing.T) {
	t.Parallel()
	k, at, to, photos := moving(t, 8)
	at.Break(func(string, string) testkit.S3Fault { return testkit.S3Fault{Status: 403, Code: "InvalidAccessKeyId"} })
	k.start(local)
	k.work(0)
	if m := k.is("the key ended", model.MoveStatusStopped, 0, 8, 0); !strings.Contains(m.Reason, "does not accept this key") {
		t.Errorf("reason %q", m.Reason)
	}
	// Each file fails on its own: after five of them it is not the files.
	at.Break(func(string, string) testkit.S3Fault { return testkit.S3Fault{Status: 500, Code: "InternalError"} })
	k.start(local)
	k.work(0)
	if m := k.is("five in a row", model.MoveStatusStopped, 0, 8, 5); m.Reason == "" || strings.Contains(m.Reason, "InternalError") {
		t.Errorf("reason %q", m.Reason)
	}
	at.Break(nil)
	k.start(local)
	k.work(0)
	k.is("the others", model.MoveStatusDone, 3, 8, 5)
	k.start(local)
	k.work(0)
	k.is("another try for the five", model.MoveStatusDone, 5, 5, 0)
	for n, id := range photos {
		k.opens(id, n, to)
	}
	k.nothingLeft("the end", at, to)
	if strings.Contains(k.log.String(), testkit.S3Secret) {
		t.Error("the log has the secret key")
	}
}

func TestAnotherActiveStorageStopsTheMove(t *testing.T) {
	t.Parallel()
	k, at, to, photos := moving(t, 4)
	onPut(at, 2, func() {
		at.Break(nil)
		if _, err := k.storages.Use(t.Context(), k.company, local); err != nil {
			t.Error(err)
		}
	})
	k.start(local)
	k.work(0)
	if m := k.is("switched", model.MoveStatusStopped, 1, 4, 0); m.Reason != "It stopped because new photos go to another storage now." {
		t.Errorf("reason %q", m.Reason)
	}
	k.opens(photos[0], 0, to)
	k.opens(photos[1], 1, local)
	k.nothingLeft("switched", at, to)

	_, err := k.storages.StartMove(t.Context(), k.company, local)
	refused(t, "to where the photos are", err, "fromId")
	other, otherID := k.bucket()
	k.start(local)
	_, err = k.storages.StartMove(t.Context(), k.company, to)
	refused(t, "two at the same time", err, "fromId")
	if _, err := k.storages.Remove(t.Context(), k.company, to); err == nil {
		t.Error("a storage with files was removed")
	}
	k.work(0)
	k.is("to the other bucket", model.MoveStatusDone, 3, 3, 0)
	k.opens(photos[1], 1, otherID)
	k.nothingLeft("to the other bucket", other, otherID)
}
