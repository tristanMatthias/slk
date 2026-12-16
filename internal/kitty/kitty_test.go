package kitty

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestPlaceholderIsOneCellACharacter(t *testing.T) {
	lines := Placeholder(ID("F1"), 12, 3)
	if len(lines) != 3 {
		t.Fatalf("want 3 rows, got %d", len(lines))
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w != 12 {
			t.Fatalf("a row should be 12 cells wide, got %d", w)
		}
	}
	if !strings.Contains(lines[2], string([]rune{0x10EEEE, diacritics[2], diacritics[11]})) {
		t.Fatal("the last cell should say row 2, column 11")
	}
}

func TestTransmitChunks(t *testing.T) {
	s := Transmit(7, make([]byte, 10000), 20, 5)
	if !strings.HasPrefix(s, "\x1b_Ga=t,f=100,t=d,i=7,q=2,m=1;") || !strings.Contains(s, "\x1b_Gm=0,q=2;") || !strings.HasSuffix(s, "\x1b_Ga=p,U=1,i=7,c=20,r=5,q=2\x1b\\") {
		t.Fatalf("unexpected: %q…", s[:60])
	}
}

func TestFitKeepsShape(t *testing.T) {
	if c, r := Fit(1600, 900, 48, 14); c != 48 || r != 14 {
		t.Fatalf("16:9 in 48×14: got %d×%d", c, r)
	}
	if c, r := Fit(400, 1600, 48, 14); r != 14 || c != 7 {
		t.Fatalf("tall: got %d×%d", c, r)
	}
	if c, r := Fit(60, 60, 48, 14); c != 6 || r != 3 {
		t.Fatalf("small stays small: got %d×%d", c, r)
	}
}
