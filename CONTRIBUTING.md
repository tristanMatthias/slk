# Contributing

1. Fork and branch from `main`.
2. Make your change. Add or update tests next to the code (`*_test.go`).
3. Run `make check` (needs [golangci-lint](https://golangci-lint.run/welcome/install/)). This is what CI runs.
4. Open a pull request describing what changed and why.

## Commit messages

Commits and PR titles follow [Conventional Commits](https://www.conventionalcommits.org),
checked by commitlint in CI. Release notes are generated from them, so write
them for users:

- `feat: open the links in a message with o` → **Features**
- `fix(live): every window gets every event` → **Fixes**
- `perf:`, `refactor:`, `docs:` get their own sections
- `chore:`, `ci:`, `test:`, `build:`, `style:` are left out of the notes
- `feat!:` or a `BREAKING CHANGE:` footer marks a breaking change

## Tests

Nothing in the tests talks to a real Slack.

- `internal/slack/sim` is a simulated Slack: an `Acme` workspace with
  channels, DMs, threads, mentions, files, Activity, presence and a Socket
  Mode socket. `w := sim.New(); c := w.Client()` gives a real client answered
  by it; `w.Say(...)` has someone write, `w.Called("method")` counts calls.
  It backs `slk --demo` too.
- `internal/ui/uitest` drives the app: `d.Press("j", "enter")`,
  `d.Type("text")`, then assert with `d.Contains(...)` / `d.Lacks(...)`. See
  `internal/app/app_test.go`.

Keep real workspace data (names, messages, IDs, tokens) out of code, tests,
issues and commits.

## Releasing

Push a `v*` tag (e.g. `git tag v0.2.0 && git push origin v0.2.0`). The
release workflow writes the notes with [git-cliff](https://git-cliff.org) from
the commits since the last tag, builds every platform, and attaches the
binaries, their checksums and build attestations. Running copies mention the
new release once, and `slk update` installs it.

Preview the notes locally: `git cliff --unreleased`.
