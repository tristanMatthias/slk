// Command emoji writes internal/slack/emoji.tsv: Slack's own emoji names,
// from iamcal/emoji-data (MIT), which Slack's clients use. slk needs Slack's
// names, not GitHub's: a name Slack doesn't know is sent as plain text.
//
//	go run ./internal/tools/emoji            # fetches the newest list
//	go run ./internal/tools/emoji emoji.json # or reads one you have
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
)

const source = "https://raw.githubusercontent.com/iamcal/emoji-data/master/emoji.json"

type entry struct {
	ShortNames []string `json:"short_names"`
	Unified    string   `json:"unified"`
	SortOrder  int      `json:"sort_order"`
}

func main() {
	b, err := read()
	if err != nil {
		fail(err)
	}
	var all []entry
	if err := json.Unmarshal(b, &all); err != nil {
		fail(err)
	}
	slices.SortFunc(all, func(a, b entry) int { return a.SortOrder - b.SortOrder })
	var out strings.Builder
	out.WriteString("# Slack's emoji, in its picker's order: names (the first is Slack's own), then the emoji.\n")
	out.WriteString("# From iamcal/emoji-data (MIT, Cal Henderson); go run ./internal/tools/emoji to update.\n")
	for _, e := range all {
		if len(e.ShortNames) == 0 {
			continue
		}
		var r strings.Builder
		for _, cp := range strings.Split(e.Unified, "-") {
			n, err := strconv.ParseUint(cp, 16, 32)
			if err != nil {
				fail(fmt.Errorf("%s: %w", e.Unified, err))
			}
			r.WriteRune(rune(n))
		}
		fmt.Fprintf(&out, "%s\t%s\n", strings.Join(e.ShortNames, ","), r.String())
	}
	if err := os.WriteFile("internal/slack/emoji.tsv", []byte(out.String()), 0o644); err != nil {
		fail(err)
	}
	fmt.Println("wrote internal/slack/emoji.tsv:", len(all), "emoji")
}

func read() ([]byte, error) {
	if len(os.Args) > 1 {
		return os.ReadFile(os.Args[1])
	}
	resp, err := http.Get(source)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", source, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "emoji:", err)
	os.Exit(1)
}
