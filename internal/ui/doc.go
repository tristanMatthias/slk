// Package ui is the design system. Pages are built only from what's here,
// so every screen looks and behaves alike; when a page needs something new,
// it's added here first.
//
// # Foundations
//
//	theme.go     the palette, learned from the terminal (Blue, BgRaised, Dim…)
//	segs.go      styled text: S/L build a Line; Render, Spread, FitLines lay it out
//	helpers.go   Canvas (a screen's base layer), Raw, Gap, Plural, Browse
//	keys.go      K: every key, by what it does (K.PR.Merge); never strings
//	keymap.go    Keymap: keys, help, docs and screenshots from one table
//	badges.go    status badges: PR state, checks, review decisions
//
// # Components
//
//	List         a cursor over rows of any height, in a window   list.go
//	ListKeys     j/k, ctrl+d/u, g/G for any List                 list.go
//	Selected     a row's cursor look: background and ▌ bar       list.go
//	Mark         the ▌ bar alone, in any colour                  list.go
//	Table        columns declared once: widths, header, rows     table.go
//	Flatten      a tree laid out as list rows, with folding      tree.go
//	Folds        which groups are folded; Toggle, All            tree.go
//	Seek, Land   jump to the next group; land on a header        list.go
//	Pager        long text a window at a time, with / search     pager.go
//	PagerKeys    j/k, ^d/^u, g/G, / and n/N for any Pager        pager.go
//	TreeGuide    ├─ └─ │ guides; Fold, the ▾/▸ marker           tree.go
//	Tabs         a row of tabs with counts, clickable            tabs.go
//	TabKeys      ⇥/⇤ and 1-9 for any tabbed page                 tabs.go
//	Panel        a rounded box, filled or not                    panel.go
//	Modal        a box in front of everything, with key Hints    panel.go
//	Center       places a modal mid-screen                       panel.go
//	Split        two panes side by side, a Divider between       panel.go
//	Drawer       a list over the left, the rest Dimmed behind    drawer.go
//	Rule         a horizontal line under a header                panel.go
//	Indent       tree indentation, two columns a level           panel.go
//	Empty, Failed  what a list shows with nothing, or an error   panel.go
//	Search       a field that narrows a list as you type         search.go
//	TextBox      the frame around every text field               textbox.go
//	Composer     the box for writing; Run works while it's open  composer.go
//	Merging      two pipes of water running into one, animated   merging.go
//	Showcase     pages with a clip each: what's new               showcase.go
//	Confirm      a yes/no question                               confirm.go
//	Ask          a one-line field in front of everything         ask.go
//	Progress     a bar split between parts; Legend names them    progress.go
//	ProgressRule  a Rule that fills, and glints at a milestone   progress.go
//	Pips         a level as circles; the highest is a rainbow     pips.go
//	Metric       a number in a coloured block                    progress.go
//	User         @name                                           people.go
//	Reviewers    who has reviewed, or been asked to, on a line   people.go
//	Diffstat     +12 -3                                          people.go
//	Age          3h, dimmed                                      people.go
//	Skel*        loading placeholders that shimmer               skeleton.go
//	Busy         a spinner and what's going on                   skeleton.go
//	Markdown     GitHub's markdown as lines, at any width        markdown.go
//	MarkdownView  one whose tasks tick and sections fold         markdown_view.go
//	MarkdownPager  a Pager with texts in it; MarkdownKeys        markdown_view.go
//	Reader       a markdown text in a modal                      reader.go
//	TaskSaver    saves ticked tasks, one at a time               tasks.go
//	Language     highlighted code, in the diff and in markdown   code.go
//	Help         the ? overlay and the footer's key bar          help.go
//	Toast        a message in the footer                         screen.go
//
// A page is a Screen (screen.go): it lays its parts out on a Canvas as
// layers, and takes keys through its Keymap and the mouse as ClickMsg and
// WheelMsg in the zones it names. One that is Immersive can take the whole
// terminal.
package ui
