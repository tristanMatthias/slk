// Package update finds newer releases of slk and installs them in place.
package update

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/tristanmatthias/slk/internal/state"
)

// Repo is where releases are published.
const Repo = "tristanMatthias/slk"

// API is GitHub's; tests point it elsewhere.
var API = "https://api.github.com"

// version is set at build time with -ldflags "-X .../internal/update.version=v1.2.3".
// When unset, the module version Go stamps from the git tag is used.
var version string

// Version is the running build's version, or "dev" for an untagged build.
func Version() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && parse(bi.Main.Version) != nil {
		return bi.Main.Version
	}
	return "dev"
}

// Release is a published GitHub release.
type Release struct {
	Tag    string  `json:"tag_name"`
	URL    string  `json:"html_url"`
	Notes  string  `json:"body"`
	Assets []Asset `json:"assets"`
}

type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

var httpClient = &http.Client{Timeout: 5 * time.Minute}

// Latest fetches the newest release (not a pre-release).
func Latest() (Release, error) {
	req, err := http.NewRequest(http.MethodGet, API+"/repos/"+Repo+"/releases/latest", nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	c := &http.Client{Timeout: 10 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("looking for releases: %s", resp.Status)
	}
	var r Release
	return r, json.NewDecoder(resp.Body).Decode(&r)
}

// Check returns the latest release if it's newer than the running build,
// has a build for this machine, and you haven't skipped it.
// Dev builds never see updates; SLK_NO_UPDATE_CHECK turns it off.
func Check() (Release, bool) {
	if os.Getenv("SLK_NO_UPDATE_CHECK") != "" || Version() == "dev" {
		return Release{}, false
	}
	r, err := Latest()
	if err != nil || !Newer(r.Tag, Version()) || !r.HasBuild() || skipped.Get("") == r.Tag {
		return r, false
	}
	return r, true
}

// HasBuild is whether r has a binary for this machine yet: a release is
// visible a little before its builds are attached.
func (r Release) HasBuild() bool {
	want := AssetName(runtime.GOOS, runtime.GOARCH)
	for _, a := range r.Assets {
		if a.Name == want {
			return true
		}
	}
	return false
}

// Newer reports whether version a is strictly newer than b ("v1.2.3" form;
// pre-release suffixes sort before the release).
func Newer(a, b string) bool {
	pa, pb := parse(a), parse(b)
	if pa == nil || pb == nil {
		return false
	}
	for i := range 3 {
		if c := cmp.Compare(pa[i], pb[i]); c != 0 {
			return c > 0
		}
	}
	return pa[3] > pb[3] // 1 = release, 0 = pre-release
}

// parse turns "v1.2.3[-pre][+meta]" into [major minor patch isRelease].
func parse(v string) []int {
	v, ok := strings.CutPrefix(v, "v")
	if !ok {
		return nil
	}
	v, _, _ = strings.Cut(v, "+")
	core, pre, hasPre := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return nil
	}
	out := make([]int, 4)
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		out[i] = n
	}
	if !hasPre || pre == "" {
		out[3] = 1
	}
	// Go pseudo-versions (v0.0.0-2026…-abcdef) are untagged builds.
	if hasPre && strings.Count(pre, "-") >= 1 && len(pre) > 14 {
		return nil
	}
	return out
}

// AssetName is the binary the release workflow publishes for a platform.
func AssetName(goos, goarch string) string {
	name := "slk-" + goos + "-" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

// Apply installs r over the running binary, checked against the release's
// checksums.
func Apply(r Release) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	want := AssetName(runtime.GOOS, runtime.GOARCH)
	for _, a := range r.Assets {
		if a.Name == want {
			sum, err := expectedSum(r, want)
			if err != nil {
				return err
			}
			return replace(exe, a.URL, sum)
		}
	}
	return fmt.Errorf("no %s build in %s; see %s", runtime.GOOS+"/"+runtime.GOARCH, r.Tag, r.URL)
}

// expectedSum is name's SHA-256 from the release's checksums.txt.
func expectedSum(r Release, name string) (string, error) {
	for _, a := range r.Assets {
		if a.Name != "checksums.txt" {
			continue
		}
		resp, err := httpClient.Get(a.URL)
		if err != nil {
			return "", err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("download checksums: %s", resp.Status)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return "", err
		}
		if sum := findSum(string(b), name); sum != "" {
			return sum, nil
		}
		return "", fmt.Errorf("checksums.txt has no entry for %s", name)
	}
	return "", fmt.Errorf("%s has no checksums.txt; not installing an unchecked binary", r.Tag)
}

// findSum reads `sha256sum` output ("<hex>  <name>" per line).
func findSum(sums, name string) string {
	for line := range strings.Lines(sums) {
		f := strings.Fields(line)
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name {
			return strings.ToLower(f[0])
		}
	}
	return ""
}

// replace downloads url next to exe, checks it against sum, and swaps it in
// atomically.
func replace(exe, url, sum string) error {
	resp, err := httpClient.Get(url)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", url, resp.Status)
	}
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".slk-update-*")
	if err != nil {
		return fmt.Errorf("can't write next to %s (try sudo or reinstall): %w", exe, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, h), resp.Body); err != nil {
		_ = tmp.Close()
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != sum {
		_ = tmp.Close()
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s; not installed", url, got, sum)
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	// Windows can't overwrite a running binary, but it can rename it.
	if runtime.GOOS == "windows" {
		old := exe + ".old"
		_ = os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			return err
		}
	}
	return os.Rename(tmp.Name(), exe)
}

// Cleanup removes what a previous update on Windows left behind.
func Cleanup() {
	if runtime.GOOS != "windows" {
		return
	}
	if exe, err := os.Executable(); err == nil {
		_ = os.Remove(exe + ".old")
	}
}

// skipped is the release you said not to be offered again.
var skipped = state.Setting[string]{Key: "update.skipped"}

// Skip stops tag being offered; a later release is offered as usual.
func Skip(tag string) { skipped.Set(tag) }

// Run is the `slk update` command.
func Run(w io.Writer) error {
	r, err := Latest()
	if err != nil {
		return err
	}
	cur := Version()
	if cur != "dev" && !Newer(r.Tag, cur) {
		_, _ = fmt.Fprintf(w, "slk %s is the latest version\n", cur)
		return nil
	}
	_, _ = fmt.Fprintf(w, "Updating slk %s → %s…\n", cur, r.Tag)
	if err := Apply(r); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(w, "Updated to %s\n", r.Tag)
	return nil
}
