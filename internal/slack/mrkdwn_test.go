package slack

import (
	"strings"
	"testing"
)

type names struct{}

func (names) UserName(id string) string    { return map[string]string{"U1": "ada", "U2": "bob"}[id] }
func (names) ChannelName(id string) string { return map[string]string{"C1": "general"}[id] }
func (names) UserID(n string) string       { return map[string]string{"ada": "U1", "bob": "U2"}[n] }
func (names) ChannelID(n string) string    { return map[string]string{"general": "C1"}[n] }

func TestToMarkdown(t *testing.T) {
	for in, want := range map[string]string{
		"hi <@U2> see <#C1>":                      "hi **@bob** see **#general**",
		"hey <@U1>":                               "hey **`@ada`**",
		"*bold* and _it_ and ~gone~":              "**bold** and _it_ and ~~gone~~",
		"<https://x.com|the site> <https://y.io>": "[the site](https://x.com) <https://y.io>",
		"a &lt;b&gt; &amp; c":                     `a \<b> & c`,
		"# not a heading":                         `\# not a heading`,
		"one\ntwo":                                "one  \ntwo",
		"```code *x*```":                          "```\ncode *x*\n```",
		"<!here> look":                            "**`@here`** look",
		"b'<!DOCTYPE html>'":                      "b'\\<!DOCTYPE html\\>'",
		"`*not bold*`":                            "`*not bold*`",
	} {
		if got := ToMarkdown(in, names{}, "U1"); got != want {
			t.Errorf("ToMarkdown(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFromMarkdown(t *testing.T) {
	for in, want := range map[string]string{
		"hi @bob in #general":      "hi <@U2> in <#C1>",
		"**bold** ~~x~~":           "*bold* ~x~",
		"[site](https://x.com) <3": "<https://x.com|site> &lt;3",
		"`a<b` @here":              "`a&lt;b` <!here>",
		"@nobody":                  "@nobody",
	} {
		if got := FromMarkdown(in, names{}); got != want {
			t.Errorf("FromMarkdown(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEmoji(t *testing.T) {
	for name, want := range map[string]string{"+1": "👍", "thumbsup": "👍", "white_check_mark": "✅", "eyes": "👀", "heart": "❤️", "nope_custom": ""} {
		if got := Emoji(name); got != want {
			t.Errorf("Emoji(%q) = %q, want %q", name, got, want)
		}
	}
	if got := EmojiText("ok :+1::skin-tone-3: :custom:"); got != "ok 👍 :custom:" {
		t.Errorf("EmojiText = %q", got)
	}
	if n := EmojiNames("thu", 5); len(n) == 0 || !strings.HasPrefix(n[0], "thu") {
		t.Errorf("EmojiNames(thu) = %v", n)
	}
}

func TestTS(t *testing.T) {
	if CmpTS("1797296000.023629", "999999999.999999") <= 0 || CmpTS("1.2", "1.3") >= 0 {
		t.Error("CmpTS")
	}
	if got := TS(TSTime("1797296000.023629")); got != "1797296000.023629" {
		t.Errorf("TS round trip = %s", got)
	}
	r, ok := ParseLink("see https://acme.slack.com/archives/C0BV4JJRDNW/p1797295257231359?thread_ts=1797295162.865629&cid=C0BV4JJRDNW ok")
	if !ok || r.Channel != "C0BV4JJRDNW" || r.TS != "1797295257.231359" || r.Thread != "1797295162.865629" {
		t.Errorf("ParseLink = %+v %v", r, ok)
	}
}
