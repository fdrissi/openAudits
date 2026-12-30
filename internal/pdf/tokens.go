package pdf

import (
	"crypto/rand"
	"crypto/sha256"
	"sync"
	"time"
)

const tokenLife = 2 * time.Minute

// tokens let our own Chrome read one report without a person's session. Each is for one audit and lasts two
// minutes. The one for the report works once. It is exchanged for one that only gives the photos of that report.
// They are kept in memory only: after a restart the job makes a new one.
type tokens struct {
	now func() time.Time

	mu     sync.Mutex
	grants map[[sha256.Size]byte]grant
}

type grant struct {
	companyID, auditID string
	photos             bool
	until              time.Time
}

func (t *tokens) add(companyID, auditID string, photos bool) string {
	token := rand.Text()
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	for key, g := range t.grants {
		if !now.Before(g.until) {
			delete(t.grants, key)
		}
	}
	t.grants[sha256.Sum256([]byte(token))] = grant{companyID, auditID, photos, now.Add(tokenLife)}
	return token
}

// take checks a token. One for a report is used up by it, also when it was meant for another audit.
func (t *tokens) take(token, auditID string, photos bool) (companyID string, ok bool) {
	key := sha256.Sum256([]byte(token))
	t.mu.Lock()
	defer t.mu.Unlock()
	g, found := t.grants[key]
	if !g.photos {
		delete(t.grants, key)
	}
	if !found || g.photos != photos || g.auditID != auditID || !t.now().Before(g.until) {
		return "", false
	}
	return g.companyID, true
}
