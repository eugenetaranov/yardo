package steps

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

func init() {
	RegisterGo("docker_dns", func(catalog.Step) Step { return dockerDNSStep{} })
}

// dockerDNSStep has systemd-resolved answer on Docker's bridge too, so MCP
// containers (mcp-sync gives them --dns <it>) resolve names as this machine
// does: a VPN's split DNS included, where Docker's copy of the resolvers
// would ask the router first and get a host's public address (one that
// only answers over the VPN refuses it). Nothing on a machine whose
// /etc/resolv.conf isn't resolved's stub, or without Docker's bridge.
type dockerDNSStep struct{}

// DockerDNSConf is the resolved drop-in; mcp-sync reads the address in it.
const DockerDNSConf = "/etc/systemd/resolved.conf.d/yardo-docker-dns.conf"

// bridgeIP is Docker's default bridge's gateway ("" none).
func bridgeIP(ctx context.Context, e *Env) string {
	out, err := e.Exec.Run(ctx, Cmd{Name: "docker", Args: []string{"network", "inspect", "bridge", "--format", "{{(index .IPAM.Config 0).Gateway}}"}})
	ip := net.ParseIP(strings.TrimSpace(string(out)))
	if err != nil || ip == nil || ip.To4() == nil {
		return ""
	}
	return ip.String()
}

// resolvedStub reports whether /etc/resolv.conf is resolved's stub.
func resolvedStub(e *Env) bool {
	b, err := os.ReadFile(e.Path("/etc/resolv.conf"))
	return err == nil && bytes.Contains(b, []byte("nameserver 127.0.0.53"))
}

func dockerDNSText(ip string) []byte {
	return fmt.Appendf(nil, "# yardo: resolved answers on Docker's bridge too, for the MCP servers'\n# containers (mcp-sync gives them --dns %s).\n[Resolve]\nDNSStubListenerExtra=%s\n", ip, ip)
}

// want is the drop-in's text ("" when there's to be none) and whether
// this machine can have it.
func (dockerDNSStep) want(ctx context.Context, e *Env) ([]byte, bool) {
	if !resolvedStub(e) {
		return nil, false
	}
	ip := bridgeIP(ctx, e)
	if ip == "" {
		return nil, false
	}
	return dockerDNSText(ip), true
}

func (dockerDNSStep) Plan(*Env) []Action {
	return []Action{{"file", DockerDNSConf + " (systemd-resolved also on Docker's bridge, for the MCP containers)"}}
}

func (s dockerDNSStep) Check(ctx context.Context, e *Env) (bool, error) {
	want, ok := s.want(ctx, e)
	if !ok {
		return true, nil
	}
	have, err := os.ReadFile(e.Path(DockerDNSConf))
	return err == nil && bytes.Equal(have, want), nil
}

func (s dockerDNSStep) Apply(ctx context.Context, e *Env) error {
	want, ok := s.want(ctx, e)
	if !ok {
		return nil
	}
	if have, err := os.ReadFile(e.Path(DockerDNSConf)); err == nil && bytes.Equal(have, want) {
		return nil
	}
	if err := os.MkdirAll(e.Path("/etc/systemd/resolved.conf.d"), 0o755); err != nil {
		return err
	}
	if err := writeFile(e.Path(DockerDNSConf), want, 0o644); err != nil {
		return err
	}
	_, err := e.run(ctx, Cmd{Name: "systemctl", Args: []string{"restart", "systemd-resolved"}})
	return err
}
