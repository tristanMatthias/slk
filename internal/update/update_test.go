package update

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"v1.2.4", "v1.2.3", true},
		{"v1.3.0", "v1.2.9", true},
		{"v2.0.0", "v1.99.99", true},
		{"v1.2.3", "v1.2.3", false},
		{"v1.2.3", "v1.2.3-rc.1", true},
		{"v1.2.3-rc.1", "v1.2.3", false},
		{"v1.2.3", "dev", false},
		{"v0.0.0-20261208010203-abcdef123456", "v0.0.1", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestFindSum(t *testing.T) {
	sums := "abc123  slk-darwin-arm64\nDEF456 *slk-windows-amd64.exe\n"
	if findSum(sums, "slk-darwin-arm64") != "abc123" || findSum(sums, "slk-windows-amd64.exe") != "def456" || findSum(sums, "nope") != "" {
		t.Fatal("findSum")
	}
}

func TestApplyChecksAndReplaces(t *testing.T) {
	const body = "new binary contents"
	h := sha256.Sum256([]byte(body))
	name := AssetName(runtime.GOOS, runtime.GOARCH)
	files := map[string]string{name: body, "checksums.txt": hex.EncodeToString(h[:]) + "  " + name + "\n"}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[strings.TrimPrefix(r.URL.Path, "/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(b))
	}))
	defer s.Close()
	exe := filepath.Join(t.TempDir(), "slk")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := replace(exe, s.URL+"/"+name, hex.EncodeToString(h[:])); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != body {
		t.Fatalf("not replaced: %q", b)
	}
	if err := replace(exe, s.URL+"/"+name, strings.Repeat("0", 64)); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("a bad checksum should stop it: %v", err)
	}
	r := Release{Tag: "v9.9.9", Assets: []Asset{{Name: name, URL: s.URL + "/" + name}}}
	if _, err := expectedSum(r, name); err == nil {
		t.Fatal("no checksums.txt: refuse")
	}
}

func FuzzNewer(f *testing.F) {
	for _, s := range []string{"v1.2.3", "v1.2.3-rc.1", "v0.0.0-20261208010203-abcdef123456", "v1.2.3+dirty", "dev", "", "v1..2", "v-1.0.0"} {
		f.Add(s, "v1.0.0")
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		if Newer(a, a) {
			t.Errorf("%q newer than itself", a)
		}
		if Newer(a, b) && Newer(b, a) {
			t.Errorf("%q and %q each newer than the other", a, b)
		}
	})
}
