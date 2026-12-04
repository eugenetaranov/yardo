package steps

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

// A picked server that writes to ~/designs (MOUNT_DESIGNS=1) has the run
// make it, and link it in ~/pages for the pages server; a folder of the
// user's there stays theirs.
func TestMCPServersDesigns(t *testing.T) {
	e := mcpEnv(t, &fakeExec{})
	put(t, filepath.Join(e.Share, "conf", "mcp-catalog", "cad.spec"), "KIND=docker\nIMAGE=x:1\nMOUNT_DESIGNS=1\nskeleton() { echo '# none'; }\n")
	if err := os.MkdirAll(e.Path("~/pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	st := step(t, catalog.Step{Type: "go:mcp_servers"})
	apply(t, e, st)
	if _, err := os.Stat(e.Path(DesignsDir)); err == nil {
		t.Fatal("~/designs made for servers that don't write there")
	}
	e.Answers.MCPServers = append(e.Answers.MCPServers, "cad")
	if check(t, e, st) {
		t.Fatal("Check = true with no ~/designs")
	}
	apply(t, e, st)
	if _, err := os.Stat(e.Path(DesignsDir + "/README.txt")); err != nil {
		t.Errorf("no ~/designs: %v", err)
	}
	if !designsLinked(e) {
		t.Error("~/pages/designs isn't a link to ~/designs")
	}
	if !check(t, e, st) {
		t.Error("Check = false once applied")
	}

	// The user's own ~/pages/designs is left as it is.
	if err := os.Remove(e.Path(pagesDesigns)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(e.Path(pagesDesigns), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ensureDesigns(e); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(e.Path(pagesDesigns)); err != nil || !fi.IsDir() {
		t.Errorf("the user's ~/pages/designs: %v %v", fi, err)
	}
}

// A picked server that reads ~/.aws (MOUNT_AWS=1) has the run make its SSO
// cache, the user's, 0700, when ~/.aws is there; a link there stays.
func TestMCPServersAWSCache(t *testing.T) {
	e := mcpEnv(t, &fakeExec{})
	put(t, filepath.Join(e.Share, "conf", "mcp-catalog", "cloud.spec"), "KIND=docker\nIMAGE=x:1\nMOUNT_AWS=1\nskeleton() { echo '# none'; }\n")
	st := step(t, catalog.Step{Type: "go:mcp_servers"})
	e.Answers.MCPServers = append(e.Answers.MCPServers, "cloud")
	apply(t, e, st)
	if _, err := os.Lstat(e.Path(awsCacheDir)); err == nil {
		t.Fatal("made ~/.aws for a user without one")
	}
	if err := os.MkdirAll(e.Path("~/.aws"), 0o700); err != nil {
		t.Fatal(err)
	}
	if check(t, e, st) {
		t.Fatal("Check = true with no SSO cache")
	}
	apply(t, e, st)
	for _, d := range []string{awsCacheDir, awsCLICacheDir} {
		if fi, err := os.Stat(e.Path(d)); err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("%s: %v %v", d, fi, err)
		}
	}
	if !check(t, e, st) {
		t.Error("Check = false once applied")
	}
	// The login watch: the template units, and the user's drop-in on their
	// cache, turned on.
	if b, err := os.ReadFile(e.Path("/etc/systemd/system/yardo-aws-login@" + e.User + ".path.d/cache.conf")); err != nil ||
		string(b) != "[Path]\nPathChanged="+filepath.Join(e.Home, ".aws/sso/cache")+"\n" {
		t.Errorf("drop-in %q %v", b, err)
	}
	if b, _ := os.ReadFile(e.Path(awsLoginService)); !strings.Contains(string(b), "ExecStart=/usr/local/bin/yardo --user %i aws relogin") {
		t.Errorf("service:\n%s", b)
	}
	if err := os.Remove(e.Path(awsLoginPath)); err != nil {
		t.Fatal(err)
	}
	if check(t, e, st) {
		t.Error("Check = true without the watch")
	}
	apply(t, e, st)
	if !check(t, e, st) {
		t.Error("Check = false with the watch back")
	}
	// A link of the user's there: left, and done.
	if err := os.RemoveAll(e.Path("~/.aws/sso")); err != nil {
		t.Fatal(err)
	}
	away := t.TempDir()
	if err := os.Symlink(away, e.Path("~/.aws/sso")); err != nil {
		t.Fatal(err)
	}
	apply(t, e, st)
	if _, err := os.Lstat(filepath.Join(away, "cache")); err == nil {
		t.Error("made the cache through the user's link")
	}
	if fi, err := os.Lstat(e.Path("~/.aws/sso")); err != nil || fi.Mode()&os.ModeSymlink == 0 || !check(t, e, st) {
		t.Errorf("the user's link: %v %v", fi, err)
	}
}
