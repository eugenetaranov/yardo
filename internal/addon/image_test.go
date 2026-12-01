package addon

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeDocker is a docker that records its calls (read by the func it
// returns) and inspects as inspect says.
func fakeDocker(t *testing.T, inspect string) func() string {
	t.Helper()
	d := t.TempDir()
	log := filepath.Join(d, "calls")
	body := fmt.Sprintf("#!/bin/sh\necho \"$*\" >> %s\ncase \"$1 $2\" in 'image inspect') printf '%%s' '%s' ;; esac\n", log, inspect)
	if err := os.WriteFile(filepath.Join(d, "docker"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	old := Docker
	Docker = filepath.Join(d, "docker")
	t.Cleanup(func() { Docker = old })
	return func() string { b, _ := os.ReadFile(log); return string(b) }
}

// An image is pulled and inspected, pinned to its digest; nothing else
// is asked of docker (no create, no run).
func TestPullImage(t *testing.T) {
	digest := "sha256:" + strings.Repeat("d", 64)
	calls := fakeDocker(t, fmt.Sprintf("{\"RepoDigests\":[\"ghcr.io/acme/mcp-x@%s\"],\"Config\":{\"User\":\"\"}}", digest))
	img, err := PullImage(context.Background(), "ghcr.io/acme/mcp-x:1.2")
	if err != nil {
		t.Fatal(err)
	}
	if img.Ref != "ghcr.io/acme/mcp-x@"+digest || img.User != "" || img.New {
		t.Errorf("image: %+v", img)
	}
	for _, l := range strings.Split(strings.TrimSpace(calls()), "\n") {
		if !strings.HasPrefix(l, "pull ") && !strings.HasPrefix(l, "image inspect ") {
			t.Errorf("docker %s", l)
		}
	}
	fakeDocker(t, `{"RepoDigests":[],"Config":{}}`)
	if _, err := PullImage(context.Background(), "local:dev"); err == nil || !strings.Contains(err.Error(), "no digest") {
		t.Errorf("no digest: %v", err)
	}
	if _, err := PullImage(context.Background(), "x; rm -rf /"); err == nil {
		t.Error("a name with a command: pulled")
	}
	if _, err := CheckURL("http://example.com/mcp"); err == nil || !strings.Contains(err.Error(), "must be https") {
		t.Errorf("http: %v", err)
	}
	if u, err := CheckURL("https://example.com/mcp"); err != nil || u != "https://example.com/mcp" {
		t.Errorf("https: %q %v", u, err)
	}
}

// A local build (no digest from a registry) is used by its ID, never
// pulled; its pin names its tag, so a rebuild is an update.
func TestLocalImage(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	calls := fakeDocker(t, fmt.Sprintf(`{"Id":"%s","RepoDigests":[],"Config":{"User":"app"}}`, id))
	img, err := GetImage(context.Background(), "my-mcp")
	if err != nil {
		t.Fatal(err)
	}
	if !img.Local || img.Ref != id || img.Pin != "my-mcp:latest@"+id || img.User != "app" {
		t.Errorf("image: %+v", img)
	}
	if strings.Contains(calls(), "pull") {
		t.Errorf("pulled a local build:\n%s", calls())
	}
	l, err := Latest(context.Background(), Approval{Kind: "mcp", Name: "x", Source: "my-mcp", Pin: "my-mcp:latest@sha256:" + strings.Repeat("b", 64)})
	if err != nil || l != img.Pin {
		t.Errorf("latest %q %v", l, err)
	}
	// Its spec, pinned by the ID, passes the pin rule.
	if !ImageID.MatchString(id) || ImageID.MatchString("sha256:abc") {
		t.Error("ImageID")
	}
}

// Docker's containerd store: a local build has its ID as a digest too;
// no registry having its tag makes it local. One a registry has is
// pulled as before.
func TestLocalImageContainerd(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	calls := fakeDocker(t, fmt.Sprintf(`{"Id":"%s","RepoDigests":["my-mcp@%s"],"Config":{"User":""}}`, id, id))
	old := inRegistry
	inRegistry = func(context.Context, string) bool { return false }
	t.Cleanup(func() { inRegistry = old })
	img, err := GetImage(context.Background(), "my-mcp:dev")
	if err != nil || !img.Local || img.Ref != id || img.Pin != "my-mcp:dev@"+id || strings.Contains(calls(), "pull") {
		t.Errorf("image %+v %v\n%s", img, err, calls())
	}
}

// One from a registry is pulled as before.
func TestGetImagePulls(t *testing.T) {
	old := inRegistry
	inRegistry = func(context.Context, string) bool { return true }
	t.Cleanup(func() { inRegistry = old })
	digest := "sha256:" + strings.Repeat("d", 64)
	calls := fakeDocker(t, fmt.Sprintf(`{"Id":"sha256:%s","RepoDigests":["ghcr.io/acme/mcp-x@%s"],"Config":{"User":""}}`, strings.Repeat("e", 64), digest))
	img, err := GetImage(context.Background(), "ghcr.io/acme/mcp-x:1.2")
	if err != nil || img.Local || img.Ref != "ghcr.io/acme/mcp-x@"+digest || img.Pin != img.Ref {
		t.Fatalf("image: %+v %v", img, err)
	}
	if !strings.Contains(calls(), "pull --quiet ghcr.io/acme/mcp-x:1.2") {
		t.Errorf("not pulled:\n%s", calls())
	}
}

// The images offered: those here with a name, once each.
func TestLocalImages(t *testing.T) {
	d := t.TempDir()
	body := "#!/bin/sh\nprintf 'my-mcp:dev\\nghcr.io/acme/x:1\\n<none>:<none>\\nmy-mcp:dev\\n'\n"
	if err := os.WriteFile(filepath.Join(d, "docker"), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	old := Docker
	Docker = filepath.Join(d, "docker")
	t.Cleanup(func() { Docker = old })
	if got := strings.Join(LocalImages(context.Background()), ","); got != "my-mcp:dev,ghcr.io/acme/x:1" {
		t.Errorf("local images %q", got)
	}
}

func TestImageEnv(t *testing.T) {
	fakeDocker(t, `["PATH=/usr/bin","PYTHON_VERSION=3.13","API_URL=https://x","LOG_LEVEL=info","HOME=/root"]`)
	if got := strings.Join(ImageEnv(context.Background(), "x"), ","); got != "API_URL=https://x,LOG_LEVEL=info" {
		t.Errorf("env %q", got)
	}
}
