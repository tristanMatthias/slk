package sim

import (
	"testing"

	"github.com/tristanmatthias/slk/internal/slack"
)

func TestClientAgainstWorld(t *testing.T) {
	w := New()
	c := w.Client()
	me, err := c.AuthTest()
	if err != nil || me.UserID != Me {
		t.Fatalf("auth.test = %+v, %v", me, err)
	}
	convs, err := c.Conversations()
	if err != nil || len(convs) != len(w.Convs) {
		t.Fatalf("conversations = %d, %v", len(convs), err)
	}
	msgs, more, err := c.History(Engineering, "", "", 3)
	if err != nil || len(msgs) != 3 || !more {
		t.Fatalf("history = %d %v %v", len(msgs), more, err)
	}
	if slack.CmpTS(msgs[0].TS, msgs[1].TS) <= 0 {
		t.Error("history should be newest first")
	}
	found, _, err := c.Search("<@"+Me+">", 20, 1)
	if err != nil || len(found) == 0 {
		t.Fatalf("search mentions = %d, %v", len(found), err)
	}
	var thread *slack.Found
	for i := range found {
		if found[i].IsReply() || found[i].ThreadTS != "" {
			thread = &found[i]
		}
	}
	_ = thread
	posted, err := c.Post(Engineering, "", "hello", false)
	if err != nil || posted.TS == "" || posted.User != Me {
		t.Fatalf("post = %+v, %v", posted, err)
	}
	if err := c.React(Engineering, posted.TS, "eyes", true); err != nil {
		t.Fatal(err)
	}
	if err := c.React(Engineering, posted.TS, "eyes", true); err != nil {
		t.Fatal("reacting twice should be fine:", err)
	}
	reacted, err := c.Reacted(100)
	if err != nil || len(reacted) == 0 {
		t.Fatalf("reacted = %d, %v", len(reacted), err)
	}
	if err := c.Edit(Engineering, posted.TS, "hello again"); err != nil {
		t.Fatal(err)
	}
	if m, _ := w.Find(posted.TS); m.Text != "hello again" || !m.Edited {
		t.Errorf("edited = %+v", m)
	}
	if err := c.Edit(Engineering, msgs[0].TS, "not mine"); err == nil && msgs[0].User != Me {
		t.Error("editing someone else's message should fail")
	}
	info, err := c.Info(DMMira)
	if err != nil || !info.HasUnread() {
		t.Errorf("DM info = %+v, %v", info, err)
	}
}
