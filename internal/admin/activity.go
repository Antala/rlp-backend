package admin

import (
	"sync"
	"time"
)

// sessionIdleLimit is how long a session lasts without use.
const sessionIdleLimit = 8 * time.Hour

// activity holds when each session was last used, by session token hash.
// It is kept in memory only, so that no record carries a clock time; after a restart every admin signs in again.
type activity struct {
	mutex     sync.Mutex
	bySession map[string]time.Time
}

func newActivity() *activity {
	return &activity{bySession: map[string]time.Time{}}
}

// start records that the session was used now, and drops every session idle too long.
func (a *activity) start(sessionHash []byte, now time.Time) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	for session, usedAt := range a.bySession {
		if !now.Before(usedAt.Add(sessionIdleLimit)) {
			delete(a.bySession, session)
		}
	}
	a.bySession[string(sessionHash)] = now
}

// use reports whether the session was used within sessionIdleLimit of now and, if so, records it used now.
func (a *activity) use(sessionHash []byte, now time.Time) bool {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	usedAt, found := a.bySession[string(sessionHash)]
	if !found || !now.Before(usedAt.Add(sessionIdleLimit)) {
		delete(a.bySession, string(sessionHash))
		return false
	}
	a.bySession[string(sessionHash)] = now
	return true
}

// forget drops a session that has ended.
func (a *activity) forget(sessionHash []byte) {
	a.mutex.Lock()
	defer a.mutex.Unlock()
	delete(a.bySession, string(sessionHash))
}
