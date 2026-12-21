package slack

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAppMessagesShowTheirBlocks(t *testing.T) {
	var w wireMessage
	raw := `{"ts":"1.1","bot_id":"B1","text":"Alert triggered","blocks":[
		{"type":"header","text":{"type":"plain_text","text":"Errors > 10"}},
		{"type":"section","text":{"type":"mrkdwn","text":":red_circle: <https://sentry.io/1|TypeError: x is undefined>"}},
		{"type":"context","elements":[{"type":"mrkdwn","text":"api"},{"type":"image","image_url":"x"},{"type":"plain_text","text":"prod"}]},
		{"type":"divider"},
		{"type":"section","fields":[{"type":"mrkdwn","text":"*Users* 12"}]},
		{"type":"actions","elements":[{"type":"button","text":{"type":"plain_text","text":"Resolve"}}]}]}`
	if err := json.Unmarshal([]byte(raw), &w); err != nil {
		t.Fatal(err)
	}
	m := w.message("D1")
	want := "*Errors &gt; 10*\n:red_circle: <https://sentry.io/1|TypeError: x is undefined>\napi · prod\n*Users* 12"
	if m.Text != want {
		t.Fatalf("got\n%s\nwant\n%s", m.Text, want)
	}
}

func TestPeoplesRichTextKeepsTheirText(t *testing.T) {
	var w wireMessage
	_ = json.Unmarshal([]byte(`{"ts":"1.1","user":"U1","text":"hi <@U2>","blocks":[{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"hi "},{"type":"user","user_id":"U2"}]}]}]}`), &w)
	if m := w.message("C1"); m.Text != "hi <@U2>" {
		t.Fatalf("a person's message is its text, got %q", m.Text)
	}
}

func TestRichTextWithoutText(t *testing.T) {
	var w wireMessage
	_ = json.Unmarshal([]byte(`{"ts":"1.1","bot_id":"B1","text":"","blocks":[{"type":"rich_text","elements":[
		{"type":"rich_text_section","elements":[{"type":"text","text":"deploy ","style":{"bold":true}},{"type":"link","url":"https://x.dev","text":"done"},{"type":"emoji","name":"tada"}]},
		{"type":"rich_text_list","style":"ordered","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"one"}]},{"type":"rich_text_section","elements":[{"type":"text","text":"two"}]}]},
		{"type":"rich_text_preformatted","elements":[{"type":"text","text":"x := 1"}]}]}]}`), &w)
	want := "*deploy *<https://x.dev|done>:tada:\n1. one\n2. two\n```x := 1```"
	if m := w.message("C1"); m.Text != want {
		t.Fatalf("got\n%s\nwant\n%s", m.Text, want)
	}
}

func TestAttachmentFieldsAndSummary(t *testing.T) {
	var w wireMessage
	_ = json.Unmarshal([]byte(`{"ts":"1.1","bot_id":"B1","text":"","attachments":[{"pretext":"Deployment to prod succeeded","color":"28a745","fields":[{"title":"Status","value":"Success"}],
		"blocks":[{"type":"section","text":{"type":"mrkdwn","text":"from blocks"}}]}]}`), &w)
	m := w.message("D1")
	if m.Summary() != "Deployment to prod succeeded" {
		t.Fatalf("summary %q", m.Summary())
	}
	a := m.Attachments[0]
	if len(a.Fields) != 1 || a.Fields[0].Value != "Success" || a.Text != "from blocks" || a.Blocks != nil {
		t.Fatalf("attachment %+v", a)
	}
	if !strings.Contains(m.Attachments[0].Pretext, "prod") {
		t.Fatal("pretext kept")
	}
}

func TestALinkWithCodeInItsLabelIsStillALink(t *testing.T) {
	got := ToMarkdown("*Commit* <https://github.com/o/r/commit/abc|`abc1234 (main)`> and `<b>`", nil, "")
	want := "**Commit** [`abc1234 (main)`](https://github.com/o/r/commit/abc) and `<b>`"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestPlainDropsFormatting(t *testing.T) {
	got := Plain("🔴 *<https://sentry.io/1|InvalidStatusCodeError>* in _api_ ~old~ snake_case_name", nil, "")
	if want := "🔴 InvalidStatusCodeError in api old snake_case_name"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestAMessageSentThroughAnAppKeepsWhatItSays(t *testing.T) {
	var w wireMessage
	_ = json.Unmarshal([]byte(`{"ts":"1.1","user":"U1","text":"here's the plan\n• one","blocks":[
		{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"here's the plan"}]}]},
		{"type":"context","elements":[{"type":"mrkdwn","text":"*Sent using* Claude"}]}]}`), &w)
	if m, want := w.message("C1"), "here's the plan\n• one\n*Sent using* Claude"; m.Text != want {
		t.Fatalf("got %q want %q", m.Text, want)
	}
}
