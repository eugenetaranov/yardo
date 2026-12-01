package addon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"strings"
)

// Docker is the docker command; tests put a fake one first on PATH.
var Docker = "docker"

var imageRef = regexp.MustCompile(`^[a-z0-9][a-z0-9._/:@-]*$`)

// Image is a pulled image: Ref pinned to its digest (repo@sha256:…), and
// the user it runs as ("" is root). A local one (built here, never pushed
// or pulled: no digest) is run by its ID (sha256:…), which is as fixed.
type Image struct {
	Ref, User string
	// Pin is what's approved: Ref, or a local one's name and ID
	// (name:tag@sha256:…), so a rebuild of that tag is an update.
	Pin string
	// New: it wasn't here before the pull.
	New bool
	// Local: built here; nothing was pulled.
	Local bool
}

// ImageID is a local image's ID: sha256 and 64 hex digits.
var ImageID = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// localImage reads ref when it's here and was built here: its ID and user.
// ok is false for any other. Built here is: no digest from a registry
// (Docker's own image store), or, Docker's containerd store giving every
// image its ID as a digest, no registry having that tag.
func localImage(ctx context.Context, ref string) (img Image, ok bool) {
	out, err := exec.CommandContext(ctx, Docker, "image", "inspect", "--format", "{{json .}}", ref).Output()
	if err != nil {
		return Image{}, false
	}
	var in struct {
		ID          string `json:"Id"`
		RepoDigests []string
		Config      struct{ User string }
	}
	if json.Unmarshal(out, &in) != nil || !ImageID.MatchString(in.ID) {
		return Image{}, false
	}
	if len(in.RepoDigests) > 0 && inRegistry(ctx, ref) {
		return Image{}, false
	}
	return Image{Ref: in.ID, Pin: TagOf(ref) + "@" + in.ID, User: in.Config.User, Local: true}, true
}

// inRegistry says whether a registry has ref (nothing pulled).
var inRegistry = func(ctx context.Context, ref string) bool {
	return exec.CommandContext(ctx, Docker, "buildx", "imagetools", "inspect", "--format", "{{json .Manifest}}", ref).Run() == nil
}

// TagOf is ref with its tag (:latest when it has none).
func TagOf(ref string) string {
	if !strings.Contains(ref[strings.LastIndex(ref, "/")+1:], ":") {
		return ref + ":latest"
	}
	return ref
}

// GetImage is ref: the local build when it's one, else pulled (PullImage).
func GetImage(ctx context.Context, ref string) (Image, error) {
	if !imageRef.MatchString(ref) || strings.Contains(ref, "..") || strings.Contains(ref, "@") {
		return PullImage(ctx, ref)
	}
	if img, ok := localImage(ctx, ref); ok {
		return img, nil
	}
	return PullImage(ctx, ref)
}

// LocalImages are the images here, newest first, by name:tag (those with
// one). Which were built here isn't told until one's picked (it asks a
// registry).
func LocalImages(ctx context.Context) []string {
	out, err := exec.CommandContext(ctx, Docker, "image", "ls", "--format", "{{.Repository}}:{{.Tag}}").Output()
	if err != nil {
		return nil
	}
	var refs []string
	for _, ref := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if ref == "" || strings.Contains(ref, "<none>") || !imageRef.MatchString(ref) || slices.Contains(refs, ref) {
			continue
		}
		refs = append(refs, ref)
	}
	return refs
}

// PullImage pulls ref and reads its digest and config. It never creates
// or runs a container: an image held is only on disk.
func PullImage(ctx context.Context, ref string) (Image, error) {
	if !imageRef.MatchString(ref) || strings.Contains(ref, "..") {
		return Image{}, fmt.Errorf("%q: not an image name", ref)
	}
	had := exec.CommandContext(ctx, Docker, "image", "inspect", "--format", "{{.Id}}", ref).Run() == nil
	if out, err := exec.CommandContext(ctx, Docker, "pull", "--quiet", ref).CombinedOutput(); err != nil {
		return Image{}, fmt.Errorf("docker pull %s: %s", ref, lastLine(out, err))
	}
	out, err := exec.CommandContext(ctx, Docker, "image", "inspect", "--format", "{{json .}}", ref).Output()
	if err != nil {
		return Image{}, fmt.Errorf("docker image inspect %s: %w", ref, err)
	}
	var in struct {
		RepoDigests []string
		Config      struct{ User string }
	}
	if err := json.Unmarshal(out, &in); err != nil {
		return Image{}, err
	}
	repo := ref
	if i := strings.LastIndex(repo, "@"); i >= 0 {
		repo = repo[:i]
	}
	if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
		repo = repo[:i]
	}
	for _, d := range in.RepoDigests {
		if r, digest, ok := strings.Cut(d, "@"); ok && (r == repo || strings.HasSuffix(r, "/"+repo)) {
			ref := fmt.Sprintf("%s@%s", r, digest)
			return Image{Ref: ref, Pin: ref, User: in.Config.User, New: !had}, nil
		}
	}
	return Image{}, fmt.Errorf("%s: no digest to pin it by (a local build?): refused", ref)
}

// RemoveImage removes a pulled image (declined, or no longer held).
func RemoveImage(ctx context.Context, ref string) error {
	if out, err := exec.CommandContext(ctx, Docker, "image", "rm", ref).CombinedOutput(); err != nil {
		return fmt.Errorf("docker image rm %s: %s", ref, lastLine(out, err))
	}
	return nil
}

func lastLine(out []byte, err error) string {
	ls := strings.Split(strings.TrimSpace(string(out)), "\n")
	if l := ls[len(ls)-1]; l != "" {
		return l
	}
	return err.Error()
}

// CheckURL is u when it's an https address with a host, or why not.
func CheckURL(u string) (string, error) {
	p, err := url.Parse(strings.TrimSpace(u))
	switch {
	case err != nil:
		return "", err
	case p.Scheme != "https":
		return "", fmt.Errorf("%s: the address must be https", u)
	case p.Host == "" || p.User != nil:
		return "", fmt.Errorf("%s: not a server's address", u)
	}
	return p.String(), nil
}

// ImageEnv is the settings ref's image declares (its ENV), as KEY=value,
// without the ones every image has (PATH, HOME, versions of its tools…).
func ImageEnv(ctx context.Context, ref string) []string {
	out, err := exec.CommandContext(ctx, Docker, "image", "inspect", "--format", "{{json .Config.Env}}", ref).Output()
	if err != nil {
		return nil
	}
	var env []string
	if json.Unmarshal(out, &env) != nil {
		return nil
	}
	var keep []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch {
		case k == "PATH" || k == "HOME" || k == "HOSTNAME" || k == "TERM" || k == "LANG" || k == "GPG_KEY" || strings.HasPrefix(k, "LC_"),
			strings.HasSuffix(k, "_VERSION") || strings.HasSuffix(k, "_SHA256"),
			strings.HasPrefix(k, "PYTHON") || strings.HasPrefix(k, "PIP_") || strings.HasPrefix(k, "NODE_") || strings.HasPrefix(k, "NPM_") ||
				strings.HasPrefix(k, "GO") || strings.HasPrefix(k, "UV_") || strings.HasPrefix(k, "JAVA_"):
			continue
		}
		keep = append(keep, kv)
	}
	return keep
}
