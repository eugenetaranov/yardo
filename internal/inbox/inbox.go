// Package inbox is the upload side of ~/pages: a page where the user
// drops, chooses or pastes files (screenshots, mostly) from their laptop's
// browser, saved in a folder an agent on this machine reads. Its URLs are
// relative: Caddy serves it under /inbox/ (or /pages/inbox/ on the
// internet), the prefix stripped.
package inbox

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

//go:embed page.html
var page []byte

// MaxUpload is the most one upload (all its files) may be.
const MaxUpload = 50 << 20

// listed is how many of the newest files the page lists.
const listed = 30

// Keep is how long an upload stays before Prune takes it away.
const Keep = 7 * 24 * time.Hour

// File is an upload, as the page shows it.
type File struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"` // Unix milliseconds
}

// Handler serves dir's page, uploads, list and files. keep is how long
// files stay, as the page says it (0: for good); now names pasted files
// (nil: time.Now).
func Handler(dir string, keep time.Duration, now func() time.Time) http.Handler {
	if now == nil {
		now = time.Now
	}
	s := server{dir: dir, now: now}
	pg := bytes.Replace(page, []byte(`data-keep=""`), fmt.Appendf(nil, `data-keep="%d"`, int(keep.Hours()/24)), 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(pg)
	})
	mux.HandleFunc("POST /upload", same(s.upload))
	mux.HandleFunc("GET /list", s.list)
	mux.HandleFunc("GET /f/{name}", s.file)
	mux.HandleFunc("DELETE /f/{name}", same(s.remove))
	return mux
}

// Header is what the page sends with every change. Another site's page
// can't (a header of its own needs a preflight, which isn't answered), so
// it can't slip a file in for an agent to read as the user's.
const Header = "X-Yardo-Inbox"

func same(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(Header) != "1" {
			http.Error(w, "from the inbox page only", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

type server struct {
	dir string
	now func() time.Time
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}

// upload saves each "file" part of a multipart form in the folder.
func (s server) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxUpload)
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "want a multipart form", http.StatusBadRequest)
		return
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	out := []File{}
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			s.fail(w, out, err)
			return
		}
		if p.FormName() != "file" {
			continue
		}
		f, err := s.save(p.FileName(), p.Header.Get("Content-Type"), p)
		if err != nil {
			s.fail(w, out, err)
			return
		}
		out = append(out, f)
	}
	if len(out) == 0 {
		http.Error(w, "no file in the upload", http.StatusBadRequest)
		return
	}
	writeJSON(w, out)
}

// fail answers an upload that broke off, taking away what it saved.
func (s server) fail(w http.ResponseWriter, saved []File, err error) {
	for _, f := range saved {
		_ = os.Remove(f.Path)
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		http.Error(w, fmt.Sprintf("too big: %d MB at most", MaxUpload>>20), http.StatusRequestEntityTooLarge)
		return
	}
	http.Error(w, err.Error(), http.StatusBadRequest)
}

// save writes body under name (made safe), never over a file there.
func (s server) save(name, ctype string, body io.Reader) (File, error) {
	base := Name(name, ctype, s.now())
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for n := 0; ; n++ {
		cand := base
		if n > 0 {
			cand = fmt.Sprintf("%s-%d%s", stem, n, ext)
		}
		p := filepath.Join(s.dir, cand)
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return File{}, err
		}
		size, err := io.Copy(f, body)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(p)
			return File{}, err
		}
		return File{Name: cand, Path: p, Size: size, MTime: s.now().UnixMilli()}, nil
	}
}

var unsafeRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// pasted are the names browsers give a pasted image or text.
var pasted = []string{"", "image.png", "image.jpg", "image.jpeg", "image.gif", "image.webp", "blob", "paste.txt"}

// Name is the name an upload is saved under: its base name, with
// anything but letters, digits, dots, dashes and underscores made a
// dash and no leading dot; a pasted one (no name, or a browser's
// image.png) is paste-<date>_<time> with its type's extension.
func Name(name, ctype string, t time.Time) string {
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	if name == "." || name == "/" {
		name = ""
	}
	if slices.Contains(pasted, strings.ToLower(name)) {
		ext := filepath.Ext(name)
		if ext == "" {
			ext = extOf(ctype)
		}
		return "paste-" + t.Format("2006-01-02_15-04-05") + ext
	}
	name = strings.TrimLeft(unsafeRe.ReplaceAllString(name, "-"), ".-")
	if name == "" {
		return "paste-" + t.Format("2006-01-02_15-04-05") + extOf(ctype)
	}
	return name
}

func extOf(ctype string) string {
	mt, _, _ := mime.ParseMediaType(ctype)
	switch mt {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "text/plain", "":
		return ".txt"
	}
	if exts, _ := mime.ExtensionsByType(mt); len(exts) > 0 {
		return exts[0]
	}
	return ""
}

// list is the newest files in the folder.
func (s server) list(w http.ResponseWriter, _ *http.Request) {
	ents, err := os.ReadDir(s.dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	out := []File{}
	for _, d := range ents {
		if !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".") {
			continue
		}
		fi, err := d.Info()
		if err != nil {
			continue
		}
		out = append(out, File{Name: d.Name(), Path: filepath.Join(s.dir, d.Name()), Size: fi.Size(), MTime: fi.ModTime().UnixMilli()})
	}
	slices.SortFunc(out, func(a, b File) int {
		if a.MTime != b.MTime {
			return int(b.MTime - a.MTime)
		}
		return strings.Compare(a.Name, b.Name)
	})
	writeJSON(w, out[:min(len(out), listed)])
}

// path is the folder's regular file name, or "" when that's not one.
func (s server) path(name string) string {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return ""
	}
	p := filepath.Join(s.dir, name)
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	return p
}

func (s server) file(w http.ResponseWriter, r *http.Request) {
	p := s.path(r.PathValue("name"))
	if p == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	http.ServeFile(w, r, p)
}

func (s server) remove(w http.ResponseWriter, r *http.Request) {
	p := s.path(r.PathValue("name"))
	if p == "" {
		http.NotFound(w, r)
		return
	}
	if err := os.Remove(p); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Prune removes the folder's files last changed before now-keep: its
// regular files at the top, not hidden ones, as the page lists them. It
// returns what it removed.
func Prune(dir string, keep time.Duration, now time.Time) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var gone []string
	var errs []error
	for _, d := range ents {
		if !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".") {
			continue
		}
		fi, err := d.Info()
		if err != nil || !fi.ModTime().Before(now.Add(-keep)) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, d.Name())); err != nil {
			errs = append(errs, err)
			continue
		}
		gone = append(gone, d.Name())
	}
	return gone, errors.Join(errs...)
}
