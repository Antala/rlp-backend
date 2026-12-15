package admin

import (
	"errors"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/Antala/rlp-backend/internal/store"
)

const (
	ceremonyLifetime = 5 * time.Minute
	// ceremonyLimit bounds the memory unauthenticated callers can make the server hold.
	ceremonyLimit = 1000
)

var errBusy = errors.New("admin: too many passkey ceremonies in progress")

// ceremony is a passkey registration or sign-in between its begin and finish requests.
type ceremony struct {
	session webauthn.SessionData
	expires time.Time
	// inviteHash and userHandle are set for accepting an invitation only.
	inviteHash []byte
	userHandle []byte
	// admin is set for a ceremony a signed-in admin began, and passkeyName for one that adds a passkey.
	admin       store.AdminID
	passkeyName string
}

// ceremonies holds each ceremony in progress by its challenge, so each challenge is answered at most once.
type ceremonies struct {
	mutex       sync.Mutex
	byChallenge map[string]ceremony
}

func newCeremonies() *ceremonies {
	return &ceremonies{byChallenge: map[string]ceremony{}}
}

// add fails with errBusy when the limit of ceremonies in progress is reached.
func (c *ceremonies) add(started ceremony, now time.Time) error {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	for challenge, held := range c.byChallenge {
		if !now.Before(held.expires) {
			delete(c.byChallenge, challenge)
		}
	}
	if len(c.byChallenge) >= ceremonyLimit {
		return errBusy
	}
	c.byChallenge[started.session.Challenge] = started
	return nil
}

// take removes the ceremony with this challenge, reporting false when there is none or it has expired.
func (c *ceremonies) take(challenge string, now time.Time) (ceremony, bool) {
	c.mutex.Lock()
	defer c.mutex.Unlock()
	held, found := c.byChallenge[challenge]
	delete(c.byChallenge, challenge)
	return held, found && now.Before(held.expires)
}
