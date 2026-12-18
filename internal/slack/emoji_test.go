package slack

import (
	"slices"
	"testing"
)

func TestEmojiAreSlacksNames(t *testing.T) {
	if got := EmojiNames("vomit", 10); slices.Contains(got, "vomiting_face") {
		t.Fatalf("GitHub's name isn't Slack's: %v", got)
	}
	if got := EmojiNames("face_vom", 10); len(got) == 0 || got[0] != "face_vomiting" {
		t.Fatalf("Slack's name should be offered, got %v", got)
	}
	if got := EmojiNames("thumbs", 5); !slices.Contains(got, "thumbsup") {
		t.Fatalf("Slack's other names find it too, got %v", got)
	}
	all := EmojiNames("", 5000)
	if len(all) < 1800 || all[0] != "+1" {
		t.Fatalf("every emoji once, common first: %d, first %q", len(all), all[0])
	}
	for _, n := range all {
		if Emoji(n) == "" {
			t.Fatalf("%q offered but not drawn", n)
		}
	}
}

func TestWhatYouWriteGoesOutInSlacksNames(t *testing.T) {
	for in, want := range map[string]string{
		"ugh :vomiting_face:":         "ugh :face_vomiting:",
		":face_vomiting: :thumbsup:":  ":face_vomiting: :thumbsup:",
		":wave::skin-tone-3:":         ":wave::skin-tone-3:",
		"at 10:30:45, :party_blobby:": "at 10:30:45, :party_blobby:", // a workspace's own stays
		"`:vomiting_face:`":           "`:vomiting_face:`",           // code is as written
	} {
		if got := FromMarkdown(in, nil); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
	if Emoji("vomiting_face") != "🤮" || Emoji("face_vomiting") != "🤮" {
		t.Fatal("both names still draw")
	}
	if SlackEmoji("vomiting_face") != "face_vomiting" {
		t.Fatal("reactions go out in Slack's name too")
	}
}
