package notify

import (
	"os"
	"os/exec"
	"testing"
)

// TestMacApp builds slk.app and puts up a real notification. It's opt-in:
// SLK_MAC_NOTIFY=1 go test ./internal/notify -run MacApp
func TestMacApp(t *testing.T) {
	if os.Getenv("SLK_MAC_NOTIFY") == "" {
		t.Skip("set SLK_MAC_NOTIFY=1 to build slk.app and show a notification")
	}
	exe, err := macApp()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(exe, "--title", "slk", "--subtitle", "#general · mira", "--body", "Hey! Now with a face 👋", "--group", "test").CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
