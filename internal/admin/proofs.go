package admin

import (
	"sync"
	"time"
)

// freshSignIn is how recently a session must have used a passkey before its admin may add another.
const freshSignIn = 5 * time.Minute

// proofs holds when a passkey was last used on each session, by session token hash.
// They are kept in memory only, so that no record carries a clock time; after a restart every session must prove a passkey again.
type proofs struct {
	mutex     sync.Mutex
	bySession map[string]time.Time
}

func newProofs() *proofs {
	return &proofs{bySession: map[string]time.Time{}}
}

// prove records that a passkey was used on the session now, and drops every proof too old to count.
func (p *proofs) prove(sessionHash []byte, now time.Time) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	for session, provedAt := range p.bySession {
		if !now.Before(provedAt.Add(freshSignIn)) {
			delete(p.bySession, session)
		}
	}
	p.bySession[string(sessionHash)] = now
}

// fresh reports whether a passkey was used on the session within freshSignIn of now.
func (p *proofs) fresh(sessionHash []byte, now time.Time) bool {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	provedAt, found := p.bySession[string(sessionHash)]
	return found && now.Before(provedAt.Add(freshSignIn))
}

// forget drops the proof of a session that has ended.
func (p *proofs) forget(sessionHash []byte) {
	p.mutex.Lock()
	defer p.mutex.Unlock()
	delete(p.bySession, string(sessionHash))
}
