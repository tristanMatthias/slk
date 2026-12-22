<p align="center"><img src="assets/icon.svg" width="160" alt="slk: a Slack-style # drawn in green ASCII on black, with a terminal cursor"></p>

# slk

A fast, vim-style Slack client for the terminal. It's built the same way as
[gh-review](https://github.com/tristanMatthias/gh-review): one store, screens
made of key tables, and a shared design system.

## Install

On macOS, Linux or FreeBSD (no Go needed):

```sh
curl -fsSL https://raw.githubusercontent.com/tristanMatthias/slk/main/install.sh | sh
```

It downloads the right build from the
[releases](https://github.com/tristanMatthias/slk/releases), checks it against
the release's checksums, and puts it in `~/.local/bin` (set `SLK_INSTALL_DIR`
for elsewhere, `SLK_VERSION` for a specific release). On Windows, download the
`.exe` from the releases. Or with Go:

```sh
go install github.com/tristanmatthias/slk@latest
```

When a newer release is out, slk shows what's new and offers to upgrade: `u`
installs it (checksum-verified) and restarts where you were, `s` skips that
version, `esc` asks again next time. `slk update` does the same from the shell.
Set `SLK_NO_UPDATE_CHECK=1` to turn the check off.

## Set up

slk talks to Slack through a Slack app of your own, in your workspace. Slack
doesn't let a terminal app share one, and it means nothing goes through anyone
else. It takes a minute, once:

```sh
slk setup
```

It opens Slack's "create an app" page with slk's settings filled in (from
[its manifest](internal/slack/manifest.go): user scopes only, so slk acts as
you, plus Socket Mode for live updates). Create it, paste its Client ID, and,
for instant updates, an app-level token. Then sign in. Some workspaces need an
admin to approve new apps.

| Command          | What it does                                                    |
| ---------------- | --------------------------------------------------------------- |
| `slk`            | Open Slack. The first time, it runs `slk setup`.                |
| `slk <link>`     | Open a Slack message link (channel, message or thread).         |
| `slk setup`      | Make your Slack app, then sign in.                              |
| `slk login`      | Sign in through the browser (OAuth with PKCE, ports 9899–9903). |
| `slk logout`     | Forget the saved tokens.                                        |
| `slk app-token`  | Save the app-level token for live updates.                      |
| `slk session`    | Connect Activity read state (from the Slack app, or a browser). |
| `slk update`     | Install the newest release.                                     |
| `slk version`    | Print the version.                                              |
| `slk --demo`     | Try it on a simulated workspace. Nothing is sent anywhere.      |

Everything slk keeps is in `~/.config/slk` (tokens with mode 0600): the app's
Client ID in `oauth.json` (or set `SLK_CLIENT_ID`), and the sign-in in
`tokens.json`.

To build from source: `make build`, or `go build -o slk .`.

## Pages

Switch with `C`, `A`, `T`, `S`, or click the tabs. `ctrl+k` jumps to any
conversation or person. Paste a Slack link anywhere to open it. Press `?` on
any screen to see all its keys.

- **Chats** (`C`): sidebar of starred channels, channels and DMs, with unread
  counts and mentions. Moving the cursor previews a conversation. `u`/`U` go to
  the next or previous unread, `m` marks read, `M` marks everything read, `*`
  stars, `tab` switches between the sidebar and the messages. `ctrl+b` (or `\`)
  collapses the sidebar and slk remembers; while it's hidden the header counts
  unread conversations, and `h` shows the list until you're back in a chat.
- **People**: a green ● next to someone means they're active on Slack, a
  hollow ○ means away. It shows in the sidebar's DMs, a DM's header (with their
  local time if it's not yours), `ctrl+k`, and the @ popup. `p` on a message
  (or on a DM in the sidebar) opens their card: name, title, status, presence,
  local time, and a DM with them. Slack only tells apps one person at a time,
  so slk checks the people on screen every couple of minutes. People from
  other organizations in shared channels are looked up by name too.
- **You show as active** while you use slk, as with Slack's own apps, and go
  away after 10 minutes without a key; the header's dot is yours. Slack counts
  only clients holding a real-time connection, which needs the session
  `slk session` connects (an app's own token isn't allowed one). Without it,
  you show as away unless Slack is open somewhere else.
- **Threads** (`enter`/`l` on a message): the whole thread with a reply box.
  `b` also sends the reply to the channel.
- **Activity** (`A`): mentions (of you, `@here`, and groups you're in, like
  `@on-call`), replies in your threads, and DMs, one message per row. `v` marks that one message viewed and it's off the list; `V` marks
  everything listed viewed. `u` undoes, `ctrl+r` redoes (⌘z/⌘⇧z work too).
  `f`/`F` cycle what's shown: what's new, new mentions, threads or DMs, or
  **All**, which includes what you've viewed. A preview pane shows the
  thread on wide terminals.
- **Todo** (`T`): everything that needs you, grouped by conversation. `v` marks
  it viewed (`u` undoes), `x` marks done (✅), `X` marks all done, `J`/`K` select several,
  `H` shows done items, `t` sorts by time.
- **Search** (`S`): workspace search with Slack's search syntax.

On a message: `space` unfolds a long one, `r` reply, `+` react, `e` edit, `dd` delete, `y` copy link,
`p` the author's card, `O` open it in Slack. `o` opens what's in it: its one
link straight away, or a list when there are several (links, link previews,
files, `#channels`, people), where `1`-`9` opens one and `y` copies it; with no
links, the message in Slack. The bar says `o open link` or `o 3 links` when
there's something. Links to Slack messages and `#channels` open in slk, people
open their card. In a text box: `enter` sends, `shift+enter`/`ctrl+j`
adds a line, `↑` edits your last message, `esc` leaves the box. Counts work
(`5j`), as do `gg`/`G` and `ctrl+d`/`ctrl+u`.

Typing `@` opens a list of people above the box. It ranks matches on handle,
display name or real name, and people who spoke in the conversation recently
come first. `#` does the same for channels, and `:` plus two letters for emoji.
`↑`/`↓` (or `ctrl+n`/`ctrl+p`, `tab`) move, `enter`/`tab` put it in, and `esc`
closes the list but keeps your text.

When replying in a thread, the box's bottom edge has an `[ ] also send to
#channel` checkbox. Tick it with `alt+s` while typing, `b` outside the box, or
a click. Like Slack, it unticks after each reply.

**Images.** In terminals that support the kitty graphics protocol with
Unicode placeholders (kitty, Ghostty, Rex), images in messages show inline,
up to 48×14 cells. Each is fetched once with your token, shrunk, and sent to
the terminal; after that it scrolls and redraws like text. Other terminals
show a `🖼 name` line. `SLK_IMAGES=on` or `off` overrides the guess.

**Attaching files.** In a message box:
- **Paste an image:** `ctrl+v` (or `⌘v` in terminals that pass it through)
  attaches the clipboard's image. A paste with no text in it checks the
  clipboard for an image too.
- **Drop a file:** drag it onto the terminal, which types its path; slk
  attaches the file instead.
- Attachments show above your text. `⌫` in an empty box removes the last one.
- `enter` uploads them with your message. Text is optional.
- Reading the clipboard uses `osascript` on macOS, and `wl-paste` or `xclip`
  on Linux.

Every text box has undo (`ctrl+z`) and redo (`ctrl+y` or `ctrl+shift+z`).
Typing is undone a word at a time. Moving works like a text editor:
`home`/`end` go to the start or end of the line, and `ctrl+home`/`ctrl+end` to
the top or bottom. Hold `shift` with any move to select: `shift`+arrows,
`shift+home`/`shift+end`, `ctrl+shift+home`/`ctrl+shift+end`, `alt+shift+←/→`
for words, and `ctrl+g` for everything. With the kitty keyboard protocol the
`⌘` versions work too (`⌘z`, `⌘←`, `⌘⇧→`, `⌘a`).

Markdown keys work in every text box. Select with `shift`+arrows; with no
selection, a key wraps the word at the cursor, or starts an empty pair that
pressing the key again steps out of. Pressing a key on text that already has
that format removes it.

| key | does |
| --- | --- |
| `ctrl+b` | **bold** |
| `alt+i` | _italic_ (`ctrl+i` is tab in a terminal) |
| `ctrl+s` | ~~strikethrough~~ |
| `alt+c` / ``alt+` `` | `code` |
| `alt+shift+c` | code block |
| `alt+q` | > quote |
| `alt+8` / `alt+-` | bullets |
| `alt+7` | numbered list |
| `alt+k` | [link](url): wraps the selection, or a URL the cursor is on |

Slack's `⌘` keys (`⌘b`, `⌘i`, `⌘⇧x`, ...) also work in terminals that pass
`⌘` through (kitty keyboard protocol).

## Notifications

When something arrives for you, slk shows a toast. That means a mention, a
DM, a keyword of yours, or a reply in a thread you follow: one you wrote in,
one under your message, one you were mentioned in, or one you followed in
Slack. If the terminal isn't in focus, it also puts
up a desktop notification. If the terminal is in focus, it rings the bell
instead. Terminals that don't report focus are treated as out of focus.

Desktop notifications go through the terminal where it supports them, so a
click brings the terminal forward: OSC 9 in iTerm2, WezTerm and Ghostty, and
OSC 99 in kitty. Elsewhere (and inside tmux) slk uses the system notifier:
`terminal-notifier` if it's installed (`brew install terminal-notifier`), else
`osascript` on macOS and `notify-send` on Linux. Set `SLK_NOTIFY` to
`terminal`, `kitty`, `system` or `off` to choose.

`Z` opens the notifications menu:

- **Pause** for 30 minutes to 4 hours, or until 9 AM tomorrow. This also
  snoozes Slack itself, so your phone stays quiet too. The header shows 🔕
  until it ends.
- **Mute** the conversation you're on. You then get notified only when you're
  mentioned, and it's dimmed in the sidebar. Slack doesn't let user tokens
  read its own mute list, so this list is slk's.
- Turn desktop notifications or the bell on or off, or send a test.

While the terminal is out of focus, slk doesn't mark the open conversation
read. It also notifies you about new messages in that conversation.

## How Activity and Todo work

Slack's own Activity, Saved and unread-count endpoints refuse OAuth user
tokens (`not_allowed_token_type`). So slk builds them from what is allowed:

- **Activity** comes from searches for your mentions, messages to you, and
  replies in threads you've written in. A sweep every few seconds picks up new
  ones and shows a toast (and rings the bell).
- **Todo** is your activity, plus messages you kept with `v` in a
  conversation, plus anything you've reacted to with ✅.
  - **Viewed** is a mark on one message, the same one on Activity and Todo.
    It follows Slack's own Activity read state ("Mark as read" / "Mark as
    unread" in Slack's Activity tab) as far as Slack allows:
    - A mention is its own item in Slack, so viewing it marks it read there.
    - A thread or a DM is one item in Slack for all its messages. slk marks
      each message, and marks the item read in Slack once every message of it
      on your list is viewed. Un-viewing one marks the item unread again; the
      others stay viewed.
    - Reading something in Slack or on your phone shows here within about 30
      seconds. Everything a thread or DM had when you read it stays viewed
      when something new comes in.
    - Opening or replying doesn't mark anything; only `v`/`V` do.
    - No reactions, and the conversation's read line doesn't move.
  - Slack only gives this to its own apps' sign-in, not to OAuth apps, so slk
    also uses your Slack session for these calls. You don't copy anything:
    - **From the Slack desktop app** (macOS and Linux), if it's installed and
      signed in. slk reads the app's cookies; on a Mac, macOS asks once to
      let it use "Slack Safe Storage" (choose Always Allow). This happens on
      first run, after `slk login`, or with `slk session`.
    - **Otherwise, a browser sign-in:** `slk session` opens a window (Chrome,
      Chromium, Brave, Edge or Arc, with slk's own profile). Sign in and it
      closes by itself.
    - The session is checked against the account you signed in with, and
      stored in `~/.config/slk/session.json` (mode 0600). If it stops working,
      slk takes it from the desktop app again by itself; otherwise run
      `slk session`.
    - Without it, everything else still works, and viewed marks are kept
      locally in `todo.json` in slk's state directory.
    - These are Slack's internal APIs, so they can change without notice.
  - **Done** is still a real ✅ reaction, so it syncs with Slack on your phone,
    and others can see it. Writing after a message (in its thread or DM) also
    counts as done.
  - 👀 reactions you added before this change still count as viewed. `v`
    removes them.

## Live updates

With Slack's Socket Mode, everything arrives the moment it happens over a
websocket: messages, edits, deletions and reactions. The header shows ⚡
while it's connected. Slack shares a Socket Mode app's events out among its
connections, so several slk windows share one: the first holds it and passes
everything on to the others, and another takes over when it closes.

slk's app has Socket Mode and the events on already; it just needs an
app-level token. `slk setup` asks for one, or later: in your app's settings at
[api.slack.com/apps](https://api.slack.com/apps), under *Basic Information →
App-Level Tokens*, generate one with the `connections:write` scope, then run
`slk app-token` and paste it (`xapp-…`). It's saved to `~/.config/slk/app-token`
(mode 0600). `SLK_APP_TOKEN` works too.

Without the token, slk polls: the open conversation every 3 seconds and the
whole workspace every 6. While the socket is up, polling drops to a check
every 30 seconds in case anything was missed. The demo always runs live,
over a simulated socket.

## Speed

- Startup shows the last session's data from a disk cache right away, then
  refreshes.
- Sends, edits, deletes and reactions show at once and roll back on failure.
- Each message is rendered once per width and theme and then cached.
- Live updates come over a websocket when it's set up (see above). Without
  it, the open channel is polled every 3 seconds and the open thread every 6.
  At most 8 requests run at once, and rate limits (`429`) are retried after
  `Retry-After`.

## Layout

```
internal/
  slack/      gateway: OAuth, Web API client, mrkdwn ⇄ markdown, emoji, domain types
  slack/sim/  a simulated workspace (an http.RoundTripper) for --demo and tests
  store/      everything from Slack, once: channels, threads, activity, unread, cache, writes
  chat/       message rendering, the message log, the input box, message actions
  chats/      the Chats page: sidebar + log + input
  thread/     the thread screen
  notify/     desktop notifications: OSC 9/99, terminal-notifier, osascript, notify-send
  activity/   the Activity page
  todo/       the Todo page: rules.go is the reason table
  search/     the Search page
  app/        the shell: pages, overlays (help, switcher, composer), header and footer
  ui/         design system and keymaps, shared with gh-review
  state/      settings, cache and state on disk (the OS config dir + /slk, or SLK_STATE_DIR)
```

## Tests

```sh
go test -race ./...
```

`internal/app/app_test.go` drives the whole program against the simulated
workspace: jumping, sending, threads, Activity, Todo marks, search, and
notifications (focus, mute, pause). The socket is tested against the
simulator's own websocket (`internal/slack/sim/socket_test.go`), and what its
events do to the store in `internal/store/socket_test.go`.

`go run ./_dev/shot out.html <channel>…` renders screens to HTML for looking
at them, from real Slack (read-only: nothing is marked read or sent) or with
`-demo`.
