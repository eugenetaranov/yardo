package inbox

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var at = time.Date(2026, 12, 2, 14, 30, 5, 0, time.UTC)

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type part struct{ name, ctype, body string }

func post(t *testing.T, h http.Handler, header bool, parts ...part) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	for _, p := range parts {
		hd := textproto.MIMEHeader{}
		hd.Set("Content-Disposition", `form-data; name="file"; filename="`+p.name+`"`)
		hd.Set("Content-Type", p.ctype)
		w, err := mw.CreatePart(hd)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(p.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/upload", &b)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if header {
		r.Header.Set(Header, "1")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func saved(t *testing.T, w *httptest.ResponseRecorder) []File {
	t.Helper()
	if w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	var out []File
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestUpload(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "inbox")
	h := Handler(dir, Keep, func() time.Time { return at })
	got := saved(t, post(t, h, true, part{"image.png", "image/png", "png!"}, part{"../../.ssh/authorized_keys", "text/plain", "k"}, part{"my shot (2).PNG", "image/png", "x"}))
	want := []string{"paste-2026-12-02_14-30-05.png", "authorized_keys", "my-shot-2-.PNG"}
	if len(got) != len(want) {
		t.Fatalf("saved %v", got)
	}
	for i, f := range got {
		if f.Name != want[i] || f.Path != filepath.Join(dir, want[i]) {
			t.Errorf("file %d = %+v, want %s", i, f, want[i])
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "paste-2026-12-02_14-30-05.png")); string(b) != "png!" {
		t.Errorf("pasted image = %q", b)
	}
	// Same name again: a suffix, never over the first.
	again := saved(t, post(t, h, true, part{"authorized_keys", "text/plain", "2"}, part{"", "text/plain", "hi"}))
	if again[0].Name != "authorized_keys-1" || again[1].Name != "paste-2026-12-02_14-30-05.txt" {
		t.Errorf("again = %+v", again)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "authorized_keys")); string(b) != "k" {
		t.Errorf("first file overwritten: %q", b)
	}
}

func TestUploadGuards(t *testing.T) {
	dir := t.TempDir()
	h := Handler(dir, Keep, func() time.Time { return at })
	if w := post(t, h, false, part{"a.txt", "text/plain", "x"}); w.Code != http.StatusForbidden {
		t.Errorf("without the page's header: %d", w.Code)
	}
	big := strings.Repeat("x", MaxUpload+1)
	if w := post(t, h, true, part{"ok.txt", "text/plain", "x"}, part{"big.bin", "application/octet-stream", big}); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("too big: %d", w.Code)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("a refused upload left %v", ents)
	}
}

func TestListFileDelete(t *testing.T) {
	dir := t.TempDir()
	h := Handler(dir, Keep, nil)
	for i, n := range []string{"old.png", "new.png", ".hidden"} {
		p := filepath.Join(dir, n)
		ok(t, os.WriteFile(p, []byte(n), 0o644))
		ok(t, os.Chtimes(p, at.Add(time.Duration(i)*time.Minute), at.Add(time.Duration(i)*time.Minute)))
	}
	ok(t, os.Mkdir(filepath.Join(dir, "sub"), 0o755))
	ok(t, os.Symlink("/etc/passwd", filepath.Join(dir, "link")))

	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/list", nil))
	var ls []File
	ok(t, json.Unmarshal(w.Body.Bytes(), &ls))
	if len(ls) != 2 || ls[0].Name != "new.png" || ls[1].Name != "old.png" || ls[0].Size != 7 {
		t.Errorf("list = %+v", ls)
	}

	get := func(method, path string, header bool) int {
		r := httptest.NewRequest(method, path, nil)
		if header {
			r.Header.Set(Header, "1")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := get("GET", "/f/new.png", false); c != 200 {
		t.Errorf("GET new.png: %d", c)
	}
	for _, p := range []string{"/f/link", "/f/.hidden", "/f/sub", "/f/..%2Fetc%2Fpasswd", "/f/nope"} {
		if c := get("GET", p, false); c != 404 {
			t.Errorf("GET %s: %d", p, c)
		}
	}
	if c := get("DELETE", "/f/old.png", false); c != http.StatusForbidden {
		t.Errorf("DELETE without the header: %d", c)
	}
	if c := get("DELETE", "/f/link", true); c != 404 {
		t.Errorf("DELETE link: %d", c)
	}
	if c := get("DELETE", "/f/old.png", true); c != http.StatusNoContent {
		t.Errorf("DELETE: %d", c)
	}
	if _, err := os.Stat(filepath.Join(dir, "old.png")); err == nil {
		t.Error("old.png still there")
	}
	pw := httptest.NewRecorder()
	h.ServeHTTP(pw, httptest.NewRequest("GET", "/", nil))
	if pw.Code != 200 || !strings.Contains(pw.Body.String(), `data-keep="7"`) {
		t.Errorf("page: %d, no data-keep=\"7\"", pw.Code)
	}
}

func TestName(t *testing.T) {
	for _, c := range []struct{ in, ctype, want string }{
		{"Screenshot 2026-12-02 at 14.30.05.png", "image/png", "Screenshot-2026-12-02-at-14.30.05.png"},
		{`C:\Users\me\shot.jpg`, "image/jpeg", "shot.jpg"},
		{".bashrc", "text/plain", "bashrc"},
		{"image.jpeg", "image/jpeg", "paste-2026-12-02_14-30-05.jpeg"},
		{"blob", "image/webp", "paste-2026-12-02_14-30-05.webp"},
		{"...", "image/png", "paste-2026-12-02_14-30-05.png"},
	} {
		if got := Name(c.in, c.ctype, at); got != c.want {
			t.Errorf("Name(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestPrune(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []struct {
		name string
		age  time.Duration
	}{{"old.png", 8 * 24 * time.Hour}, {"new.png", 6 * 24 * time.Hour}, {".old", 30 * 24 * time.Hour}} {
		p := filepath.Join(dir, f.name)
		ok(t, os.WriteFile(p, nil, 0o644))
		ok(t, os.Chtimes(p, at.Add(-f.age), at.Add(-f.age)))
	}
	ok(t, os.Mkdir(filepath.Join(dir, "sub"), 0o755))
	ok(t, os.Chtimes(filepath.Join(dir, "sub"), at.Add(-30*24*time.Hour), at.Add(-30*24*time.Hour)))

	gone, err := Prune(dir, Keep, at)
	ok(t, err)
	if len(gone) != 1 || gone[0] != "old.png" {
		t.Errorf("pruned %v, want [old.png]", gone)
	}
	for _, n := range []string{"new.png", ".old", "sub"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	if gone, err := Prune(filepath.Join(dir, "none"), Keep, at); err != nil || gone != nil {
		t.Errorf("no folder: %v %v", gone, err)
	}
}
