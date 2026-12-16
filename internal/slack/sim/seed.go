package sim

import (
	"time"

	"github.com/tristanmatthias/slk/internal/slack"
)

// The people at Acme.
const (
	Mira  = "U01MIRA"
	Kenji = "U02KENJI"
	Ola   = "U03OLA"
	Priya = "U04PRIYA"
	Sam   = "U05SAM"
	Bot   = "U06BOT"
)

// The conversations.
const (
	General     = "C01GENERAL"
	Engineering = "C02ENG"
	Design      = "C03DESIGN"
	Incidents   = "G04INCIDENT"
	Random      = "C05RANDOM"
	Releases    = "C06RELEASE"
	DMMira      = "D01MIRA"
	DMKenji     = "D02KENJI"
	GroupDM     = "M03GROUP"
)

func (w *World) seed() {
	w.Users = []slack.User{
		{ID: Me, Name: "you", Display: "you", RealName: "You Yourself", Title: "Engineer"},
		{ID: Mira, Name: "mira", Display: "mira", RealName: "Mira Okafor", Title: "Staff engineer", Status: "🏗️ heads down"},
		{ID: Kenji, Name: "kenji", Display: "kenji", RealName: "Kenji Watanabe", Title: "Designer"},
		{ID: Ola, Name: "ola", Display: "ola", RealName: "Ola Nordmann", Title: "SRE", Status: "🌴 back Monday"},
		{ID: Priya, Name: "priya", Display: "priya", RealName: "Priya Raman", Title: "Engineering manager"},
		{ID: Sam, Name: "sam", Display: "sam", RealName: "Sam Lee", Title: "Product"},
		{ID: Bot, Name: "deploybot", RealName: "Deploy Bot", Bot: true},
	}
	w.Convs = []slack.Conversation{
		{ID: General, Name: "general", Topic: "Company-wide announcements", Purpose: "Everyone's here"},
		{ID: Engineering, Name: "engineering", Topic: "Build things, break nothing"},
		{ID: Design, Name: "design", Topic: "Pixels and their feelings"},
		{ID: Incidents, Name: "incidents", Kind: slack.KindPrivate, Topic: "🚨 Page here, then talk here"},
		{ID: Random, Name: "random", Topic: "Anything goes"},
		{ID: Releases, Name: "releases", Topic: "What shipped"},
		{ID: DMMira, Kind: slack.KindDM, User: Mira},
		{ID: DMKenji, Kind: slack.KindDM, User: Kenji},
		{ID: GroupDM, Name: "mpdm-mira--priya--you-1", Kind: slack.KindGroup, Members: []string{Mira, Priya, Me}},
	}

	// Times count back from now, so the demo always looks recent.
	now := time.Now()
	at := func(ago time.Duration) string { return slack.TS(now.Add(-ago)) }
	say := func(ch string, ago time.Duration, user, text string) *slack.Message {
		w.Msgs[ch] = append(w.Msgs[ch], slack.Message{Channel: ch, TS: at(ago), User: user, Text: text})
		return &w.Msgs[ch][len(w.Msgs[ch])-1]
	}
	reply := func(ch, root string, ago time.Duration, user, text string) {
		m := slack.Message{Channel: ch, TS: at(ago), ThreadTS: root, User: user, Text: text}
		w.Msgs[ch] = append(w.Msgs[ch], m)
		for i := range w.Msgs[ch] {
			p := &w.Msgs[ch][i]
			if p.TS == root {
				p.ThreadTS, p.ReplyCount, p.LatestReply = root, p.ReplyCount+1, m.TS
				found := false
				for _, u := range p.ReplyUsers {
					found = found || u == user
				}
				if !found {
					p.ReplyUsers = append(p.ReplyUsers, user)
				}
			}
		}
	}
	react := func(m *slack.Message, name string, users ...string) {
		for _, u := range users {
			*m = m.WithReaction(name, u, true)
		}
	}
	h, d, mn := time.Hour, 24*time.Hour, time.Minute

	// #general
	m := say(General, 3*d, Priya, "Welcome to the new folks joining this week! :wave: Say hi in the thread.")
	react(m, "wave", Mira, Kenji, Sam, Me)
	root := m.TS
	reply(General, root, 3*d-10*mn, Kenji, "Hi all! Kenji here, I'll be working on the design system.")
	reply(General, root, 3*d-25*mn, Sam, "Welcome Kenji :tada:")
	say(General, 2*d, Sam, "Reminder: *all-hands* is Thursday at 10am. Agenda is in the doc: <https://docs.acme.test/all-hands|All-hands agenda>")
	m = say(General, 5*h, Priya, "<!here> office is closed Friday for the holiday. Enjoy the long weekend :sunny:")
	react(m, "+1", Mira, Kenji, Ola, Sam)

	// #engineering
	say(Engineering, 2*d+3*h, Mira, "I'm splitting the session store out of the API monolith. Draft RFC: <https://docs.acme.test/rfc-42|RFC 42: session store>")
	m = say(Engineering, 2*d+2*h, Ola, "Heads up: the staging database is getting a new disk at 4pm, expect ~5 minutes of read-only.")
	react(m, "eyes", Mira, Me)
	m = say(Engineering, 26*h, Mira, "<@"+Me+"> could you take a look at the retry logic in `payments/client.go`? I think we retry on 4xx, which we shouldn't.")
	rootRetry := m.TS
	reply(Engineering, rootRetry, 25*h, Me, "Looking now. You're right, `shouldRetry` doesn't check the status class.")
	reply(Engineering, rootRetry, 3*h, Mira, "Great. Do you want to fix it or should I? I can pair after lunch.")
	reply(Engineering, rootRetry, 2*h, Priya, "Let's get it in before Thursday's release if we can :pray:")
	m = say(Engineering, 7*h, Kenji, "Question for the backend folks: what's the max length of a display name? The new profile card truncates at 32.")
	rootLen := m.TS
	reply(Engineering, rootLen, 6*h, Mira, "It's 80 in the DB, but anything over 40 is rare.")
	say(Engineering, 4*h, Sam, "Is anyone looking at the flaky `TestCheckoutTimeout`? It failed 3 times today.")
	m = say(Engineering, 90*mn, Mira, "Here's the plan for the cache:\n```\nGET  → read-through, 60s TTL\nPUT  → write-through\nDEL  → invalidate + tombstone\n```\nObjections by EOD please.")
	react(m, "+1", Ola, Priya)
	say(Engineering, 40*mn, Ola, "<@"+Me+"> are you around to review the terraform change? It's small, just the new bucket policy.")
	say(Engineering, 12*mn, Priya, "Standup notes are up. Mostly green, two blockers on the payments side.")

	// #design
	m = say(Design, 30*h, Kenji, "New icon set is in Figma. Feedback welcome, especially on the empty states.")
	m.Files = []slack.File{imageFile("F0ICONS", "icons-v2.png", 48213)}
	m = say(Design, 20*h, Sam, "Love the new illustrations. Can we try a warmer palette for onboarding?")
	react(m, "heart", Kenji)
	m = say(Design, 2*h, Kenji, "<@"+Me+"> what do you think of the new nav? Screenshots in the thread.")
	rootNav := m.TS
	reply(Design, rootNav, 110*mn, Kenji, "Option A puts search first, option B keeps it in the corner.")
	reply(Design, rootNav, 100*mn, Sam, "A for me, search is what people use most.")

	// #incidents (private)
	m = say(Incidents, 50*h, Ola, ":rotating_light: Elevated 5xx on checkout. Investigating.")
	rootInc := m.TS
	reply(Incidents, rootInc, 49*h, Ola, "Root cause: connection pool exhausted after the deploy. Rolled back.")
	reply(Incidents, rootInc, 48*h, Priya, "Thanks Ola. Postmortem Wednesday?")
	m = say(Incidents, 9*h, Bot, "Deploy `api@4f2a91c` to production succeeded :white_check_mark:")
	m.Username = "deploybot"

	// #random
	say(Random, 4*d, Sam, "Who left the sourdough starter in the fridge? It's alive and it has opinions.")
	m = say(Random, 3*h, Kenji, "Lunch spot recommendations near the office? Somewhere new :ramen:")
	react(m, "ramen", Sam, Mira)

	// #releases
	say(Releases, 30*h, Bot, "*v2.14.0* released: faster search, new export button, 12 fixes.").Username = "deploybot"
	say(Releases, 8*h, Bot, "*v2.14.1* released: fixes the CSV export encoding.").Username = "deploybot"

	// DMs
	say(DMMira, 28*h, Mira, "Hey, do you have a minute for the payments thing tomorrow?")
	say(DMMira, 27*h, Me, "Sure, 11am works")
	say(DMMira, 75*mn, Mira, "Pushed the branch: `fix/retry-4xx`. Mind giving it a look when you're free?")
	say(DMMira, 70*mn, Mira, "No rush, after lunch is fine :slightly_smiling_face:")
	say(DMKenji, 2*d, Kenji, "Thanks for the feedback on the colours!")
	m = say(DMKenji, 2*d-5*mn, Me, "Anytime, they look great")
	react(m, "heart", Kenji)
	say(GroupDM, 6*h, Priya, "Can we move our 1:1s to Wednesdays starting next week?")
	say(GroupDM, 5*h, Mira, "Works for me")

	// what you've read: most of it, but not the newest
	for _, c := range w.Convs {
		ms := w.Msgs[c.ID]
		w.LastRead[c.ID] = "0000000000.000000"
		for _, m := range ms {
			if m.Time().Before(now.Add(-3*h)) || m.User == Me {
				if slack.CmpTS(m.TS, w.LastRead[c.ID]) > 0 {
					w.LastRead[c.ID] = m.TS
				}
			}
		}
	}
	w.LastRead[Random] = at(0) // all read
	for ch := range w.Msgs {
		sortMsgs(w.Msgs[ch])
	}
	w.clock = now
}

func sortMsgs(ms []slack.Message) {
	for i := 1; i < len(ms); i++ {
		for j := i; j > 0 && slack.CmpTS(ms[j].TS, ms[j-1].TS) < 0; j-- {
			ms[j], ms[j-1] = ms[j-1], ms[j]
		}
	}
}

// Chatter is what people say in the demo while you watch.
var Chatter = []struct{ User, Channel, Text string }{
	{Sam, Engineering, "Merged the fix for the flaky checkout test :tada:"},
	{Mira, DMMira, "Also, did you see Priya's note about Thursday?"},
	{Kenji, Design, "Updated the nav mockups with everyone's feedback."},
	{Ola, Engineering, "Staging is back to read-write."},
	{Priya, General, "Great week everyone. Demos at 4pm in the big room!"},
	{Mira, Engineering, "<@" + Me + "> one more question on the retry fix: should 429s retry?"},
}
