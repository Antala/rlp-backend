package admin

import (
	"testing"
	"time"

	"github.com/Antala/rlp-backend/internal/credential"
)

func TestProofsAreFreshFor5MinutesThenDropped(t *testing.T) {
	held := newProofs()
	held.prove([]byte("first"), start)

	if !held.fresh([]byte("first"), start.Add(5*time.Minute-time.Second)) {
		t.Error("stale within 5 minutes")
	}
	if held.fresh([]byte("first"), start.Add(5*time.Minute)) {
		t.Error("fresh after 5 minutes")
	}
	if held.fresh([]byte("unknown"), start) {
		t.Error("an unknown session is fresh")
	}
	held.prove([]byte("second"), start.Add(5*time.Minute))
	if len(held.bySession) != 1 {
		t.Errorf("%d proofs held, want the expired one dropped", len(held.bySession))
	}
}

func TestProofsForgetASessionThatSignsOut(t *testing.T) {
	f := newFixture(t)
	_, session := f.register(t, f.invite(t, RoleGuardian))

	expectRedirect(t, f.post(t, "/admin/sign-out", session, nil), "/admin/sign-in")

	if f.server.proofs.fresh(credential.Hash(session), f.clock.Now()) || len(f.server.proofs.bySession) != 0 {
		t.Errorf("%d proofs held after signing out, want none", len(f.server.proofs.bySession))
	}
}
