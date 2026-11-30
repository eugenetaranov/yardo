package steps

import (
	"os"
	"path/filepath"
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
