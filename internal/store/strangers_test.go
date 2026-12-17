package store

import (
	"testing"

	"github.com/tristanmatthias/slk/internal/slack"
)

func TestSomeoneFromAnotherOrgIsLookedUp(t *testing.T) {
	s, w := world(t)
	s.Users.Has = true
	w.Outsiders = []slack.User{{ID: "U0OUTSIDE", Name: "alex", Display: "Alex at Acme Labs"}}
	if n := s.UserName("U0OUTSIDE"); n != "" {
		t.Fatalf("not known yet, got %q", n)
	}
	look := s.lookStrangers()
	if look == nil {
		t.Fatal("being shown should have them looked up")
	}
	s.gotStrangers(look().(strangersMsg))
	if n := s.UserName("U0OUTSIDE"); n != "Alex at Acme Labs" {
		t.Fatalf("their name should show now, got %q", n)
	}
	if s.lookStrangers() != nil {
		t.Fatal("once is enough")
	}
	s.UserName("U0NOBODY")
	look = s.lookStrangers()
	s.gotStrangers(look().(strangersMsg))
	s.UserName("U0NOBODY")
	if s.lookStrangers() != nil {
		t.Fatal("someone Slack doesn't know isn't asked about again")
	}

	snap := s.snapshot() // kept for next time
	s2, _ := world(t)
	s2.strange = strangers{}
	for _, u := range snap.Strangers {
		s2.strange.known = map[string]slack.User{u.ID: u}
	}
	if n := s2.UserName("U0OUTSIDE"); n != "Alex at Acme Labs" {
		t.Fatalf("a snapshot should keep them, got %q", n)
	}
}
