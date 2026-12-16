package ui

import (
	"fmt"
	"time"

	"charm.land/lipgloss/v2"
)

// User is someone's handle, "@name": magenta, or in st when given (a
// conversation colours each author by role).
func User(name string, st ...lipgloss.Style) Seg {
	if len(st) > 0 {
		return S("@"+name, st[0])
	}
	return S("@"+name, FgS(Magenta))
}

// Diffstat is lines added and deleted: green "+12", red "-3". Dimmed, it's
// one grey "+12 -3", for something already dealt with.
func Diffstat(add, del int, dimmed ...bool) Line {
	if len(dimmed) > 0 && dimmed[0] {
		return L(S(fmt.Sprintf("+%d -%d", add, del), Dim))
	}
	return L(S(fmt.Sprintf("+%d", add), FgS(Green)), S(" ", Dim), S(fmt.Sprintf("-%d", del), FgS(Red)))
}

// Age is how long ago t was, dimmed: "3h". Pad adds a space either side,
// for a cell at a row's right edge.
func Age(t time.Time, pad ...bool) Line {
	if len(pad) > 0 && pad[0] {
		return L(S(" "+Ago(t)+" ", Dim))
	}
	return L(S(Ago(t), Dim))
}

// Duration is how long something took, to the second: "49s", "1m 31s",
// "2h 5m". Zero is "".
func Duration(d time.Duration) string {
	d = d.Round(time.Second)
	switch {
	case d <= 0:
		return ""
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
}
