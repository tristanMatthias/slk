package notify

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
)

// slk.app is built on this Mac the first time it's needed, from the Swift
// source and icon in the binary: notifications then come from slk, with
// its icon, and a click comes back here. It needs the Xcode command line
// tools (swiftc); without them, notifications fall back to osascript.

//go:embed mac/notifier.swift mac/Info.plist
var macSrc embed.FS

// appDir is where slk.app lives.
func appDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "slk", "slk.app")
}

// macApp is the path of slk.app's executable, building it if it's missing
// or out of date; "" if it can't be had.
var macApp = sync.OnceValues(func() (string, error) {
	if runtime.GOOS != "darwin" {
		return "", fmt.Errorf("not a Mac")
	}
	app := appDir()
	if app == "" {
		return "", fmt.Errorf("no config dir")
	}
	exe := filepath.Join(app, "Contents", "MacOS", "slk-notify")
	stamp := filepath.Join(app, "Contents", "Resources", "build")
	want := version()
	if b, err := os.ReadFile(stamp); err == nil && string(b) == want {
		return exe, nil
	}
	if err := build(app, exe); err != nil {
		return "", err
	}
	return exe, os.WriteFile(stamp, []byte(want), 0o644)
})

// Prepare builds slk.app in the background so the first notification
// doesn't wait on it.
func Prepare() {
	if runtime.GOOS == "darwin" && Method() == System {
		go macApp() //nolint:errcheck // reported when a notification is sent
	}
}

func version() string {
	h := sha256.New()
	for _, f := range []string{"mac/notifier.swift", "mac/Info.plist"} {
		b, _ := macSrc.ReadFile(f)
		h.Write(b)
	}
	h.Write(icon)
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func build(app, exe string) error {
	swiftc, err := exec.LookPath("swiftc")
	if err != nil {
		return fmt.Errorf("swiftc isn't installed (xcode-select --install)")
	}
	tmp, err := os.MkdirTemp("", "slk-app")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	src := filepath.Join(tmp, "notifier.swift")
	b, _ := macSrc.ReadFile("mac/notifier.swift")
	if err := os.WriteFile(src, b, 0o644); err != nil {
		return err
	}
	// Built beside, then swapped in: a half-built app is never used.
	next := app + ".new"
	_ = os.RemoveAll(next)
	res := filepath.Join(next, "Contents", "Resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(next, "Contents", "MacOS"), 0o755); err != nil {
		return err
	}
	plist, _ := macSrc.ReadFile("mac/Info.plist")
	if err := os.WriteFile(filepath.Join(next, "Contents", "Info.plist"), plist, 0o644); err != nil {
		return err
	}
	run := func(name string, args ...string) error {
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %w: %s", name, err, out)
		}
		return nil
	}
	newExe := filepath.Join(next, "Contents", "MacOS", "slk-notify")
	if err := run(swiftc, "-O", "-o", newExe, src); err != nil {
		return err
	}
	if err := icns(tmp, filepath.Join(res, "icon.icns"), run); err != nil {
		return err
	}
	if err := run("codesign", "--force", "--sign", "-", next); err != nil {
		return err
	}
	_ = os.RemoveAll(app)
	if err := os.Rename(next, app); err != nil {
		return err
	}
	// Tell Launch Services about it, so a click can find it.
	_ = exec.Command("/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister", "-f", app).Run()
	return nil
}

// icns makes the app icon from the embedded PNG.
func icns(tmp, out string, run func(string, ...string) error) error {
	set := filepath.Join(tmp, "icon.iconset")
	if err := os.MkdirAll(set, 0o755); err != nil {
		return err
	}
	src := filepath.Join(tmp, "icon.png")
	if err := os.WriteFile(src, icon, 0o644); err != nil {
		return err
	}
	for _, s := range []int{16, 32, 128, 256, 512} {
		for _, scale := range []int{1, 2} {
			name := fmt.Sprintf("icon_%dx%d.png", s, s)
			if scale == 2 {
				name = fmt.Sprintf("icon_%dx%d@2x.png", s, s)
			}
			px := fmt.Sprint(s * scale)
			if err := run("sips", "-z", px, px, src, "--out", filepath.Join(set, name)); err != nil {
				return err
			}
		}
	}
	return run("iconutil", "-c", "icns", set, "-o", out)
}
