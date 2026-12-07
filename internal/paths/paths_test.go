package paths

import (
	"strings"
	"testing"
)

func TestFor(t *testing.T) {
	lin := For("linux", "/home/ada")
	if lin.State != "/var/lib/yardo" || lin.Log != "/var/log/yardo.log" || lin.Share != "/usr/local/share/yardo" {
		t.Errorf("linux = %+v", lin)
	}
	mac := For("darwin", "/Users/ada")
	if mac.State != "/Users/ada/Library/Application Support/yardo" || mac.Log != "/Users/ada/Library/Logs/yardo.log" {
		t.Errorf("darwin = %+v", mac)
	}
	// Shell scripts read these: no spaces.
	for _, p := range []string{mac.Share, mac.MCPCatalog} {
		if !strings.HasPrefix(p, "/Users/ada/") || strings.Contains(p, " ") {
			t.Errorf("darwin path %q", p)
		}
	}
}

func TestHomeOf(t *testing.T) {
	if got := HomeOf("darwin", "no-such-user-yardo"); got != "/Users/no-such-user-yardo" {
		t.Errorf("darwin: %q", got)
	}
	if got := HomeOf("linux", "no-such-user-yardo"); got != "/home/no-such-user-yardo" {
		t.Errorf("linux: %q", got)
	}
}
