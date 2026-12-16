package slack

import "testing"

func TestLinks(t *testing.T) {
	m := Message{
		Text: "see <https://acme.slack.com/archives/C02ENG/p1700000000123456?thread_ts=1699999999.000100&amp;cid=C02ENG> " +
			"and <https://example.com/a?x=1&amp;y=2|the doc>, <mailto:a@b.test|a@b.test>, <@U1>, <#C9|ops>, <!here>, " +
			"<https://example.com/a?x=1&amp;y=2> again",
		Attachments: []Attachment{{Title: "PR #7", Link: "https://github.com/acme/api/pull/7"}},
		Files:       []File{{Name: "shot.png", URL: "https://acme.slack.com/files/U1/F1/shot.png"}},
	}
	ls := Links(m)
	want := []struct {
		kind  LinkKind
		url   string
		label string
		id    string
	}{
		{LinkSlack, "https://acme.slack.com/archives/C02ENG/p1700000000123456?thread_ts=1699999999.000100&cid=C02ENG", "", ""},
		{LinkURL, "https://example.com/a?x=1&y=2", "the doc", ""},
		{LinkURL, "mailto:a@b.test", "a@b.test", ""},
		{LinkPerson, "", "", "U1"},
		{LinkChannel, "", "ops", "C9"},
		{LinkURL, "https://github.com/acme/api/pull/7", "PR #7", ""},
		{LinkFile, "https://acme.slack.com/files/U1/F1/shot.png", "shot.png", ""},
	}
	if len(ls) != len(want) {
		t.Fatalf("got %d links: %+v", len(ls), ls)
	}
	for i, w := range want {
		l := ls[i]
		if l.Kind != w.kind || l.URL != w.url || l.Label != w.label || l.ID != w.id {
			t.Errorf("link %d = %+v, want %+v", i, l, w)
		}
	}
	if r := ls[0].Ref; r.Channel != "C02ENG" || r.TS != "1700000000.123456" || r.Thread != "1699999999.000100" {
		t.Errorf("slack ref = %+v", r)
	}
	if Host("https://www.github.com/x") != "github.com" || Host("mailto:a@b.test") != "a@b.test" {
		t.Error("host")
	}
}
