package steps

import (
	"os"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

// resolved on Docker's bridge: the drop-in with the bridge's address and
// resolved restarted; nothing where resolv.conf isn't resolved's stub.
func TestDockerDNS(t *testing.T) {
	x := &fakeExec{reply: func(c Cmd) ([]byte, error) {
		if c.Name == "docker" {
			return []byte("10.200.0.1\n"), nil
		}
		return nil, nil
	}}
	e := testEnv(t, x)
	st := step(t, catalog.Step{Type: "go:docker_dns"})
	put(t, e.Path("/etc/resolv.conf"), "nameserver 192.168.0.1\n")
	if !check(t, e, st) {
		t.Error("Check = false without resolved's stub")
	}
	put(t, e.Path("/etc/resolv.conf"), "nameserver 127.0.0.53\noptions edns0\n")
	if check(t, e, st) {
		t.Fatal("Check = true before Apply")
	}
	apply(t, e, st)
	if got := read(t, e.Path(DockerDNSConf)); !strings.HasSuffix(got, "[Resolve]\nDNSStubListenerExtra=10.200.0.1\n") {
		t.Errorf("drop-in:\n%s", got)
	}
	if !strings.Contains(strings.Join(x.commands(), "\n"), "systemctl restart systemd-resolved") {
		t.Errorf("ran %v", x.commands())
	}
	if !check(t, e, st) {
		t.Error("Check = false after Apply")
	}
	if fi, err := os.Stat(e.Path(DockerDNSConf)); err != nil || fi.Mode().Perm() != 0o644 {
		t.Errorf("mode: %v %v", fi, err)
	}
}
