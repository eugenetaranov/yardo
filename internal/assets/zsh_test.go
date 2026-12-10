package assets

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func readEmbedded(t *testing.T, p string) string {
	t.Helper()
	b, err := files.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The template sources the completion drop-in before oh-my-zsh (which
// runs compinit), builds plugins from installed tools, and keeps
// zsh-syntax-highlighting last.
func TestZshrcTemplateOrder(t *testing.T) {
	tmpl := readEmbedded(t, "conf/zshrc.tmpl")
	comp := strings.Index(tmpl, "source ~/.config/yardo/completions.zsh")
	omz := strings.Index(tmpl, `source "$ZSH/oh-my-zsh.sh"`)
	if comp < 0 || omz < 0 || comp > omz {
		t.Fatalf("completions.zsh must be sourced before oh-my-zsh (comp=%d omz=%d)", comp, omz)
	}
	if strings.Contains(tmpl, "yardo_zsh_plugins") {
		t.Error("the plugin list must be built at shell start, not substituted")
	}
	last := strings.LastIndex(tmpl, "plugins+=(")
	if last < 0 || !strings.Contains(tmpl[last:strings.Index(tmpl[last:], "\n")+last], "zsh-syntax-highlighting)") {
		t.Error("zsh-syntax-highlighting must be the last plugin added")
	}
	if strings.Index(tmpl, "yardo_bash_completers") < omz {
		t.Error("bash-style completers must be registered after oh-my-zsh's compinit")
	}
	if strings.Contains(readEmbedded(t, "yardo.sh"), "ZSH_PLUGINS") {
		t.Error("yardo still carries a fixed plugin list")
	}
}

func needZsh(t *testing.T) string {
	t.Helper()
	z, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not installed")
	}
	return z
}

func TestZshFilesParse(t *testing.T) {
	z := needZsh(t)
	for _, p := range []string{"conf/completions.zsh", "conf/session.zsh", "conf/zshrc.tmpl", "conf/shell.sh", "conf/helpers.sh", "conf/aws.sh", "conf/p10k-yardo.zsh"} {
		f := filepath.Join(t.TempDir(), filepath.Base(p))
		if err := os.WriteFile(f, []byte(readEmbedded(t, p)), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(z, "-n", f).CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", p, err, out)
		}
	}
}

// completions.zsh caches a tool's #compdef script once, skips output that
// isn't one, does nothing on a warm start, and refreshes after an upgrade.
func TestCompletionCache(t *testing.T) {
	z := needZsh(t)
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	cache := filepath.Join(dir, "cache")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	calls := filepath.Join(dir, "calls")
	// "just" prints a real completion; "yq" prints junk.
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(fmt.Sprintf("#!/bin/sh\necho %s >> %s\n%s", name, calls, body)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("just", "printf '#compdef just\\n_just() { :; }\\n'\n")
	write("yq", "echo 'unknown command'\n")
	dropin := filepath.Join(dir, "completions.zsh")
	if err := os.WriteFile(dropin, []byte(readEmbedded(t, "conf/completions.zsh")), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func() {
		t.Helper()
		c := exec.Command(z, "-f", "-c", fmt.Sprintf("source %s; print -r -- $fpath[1]", dropin))
		c.Env = []string{fmt.Sprintf("PATH=%s:/usr/bin:/bin", bin), "HOME=" + dir, "XDG_CACHE_HOME=" + cache}
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("zsh: %v\n%s", err, out)
		}
		if got := strings.TrimSpace(string(out)); got != filepath.Join(cache, "yardo", "zsh-completions") {
			t.Fatalf("fpath[1] = %q", got)
		}
	}
	countCalls := func(name string) int {
		b, _ := os.ReadFile(calls)
		return strings.Count(string(b), name+"\n")
	}

	run()
	compDir := filepath.Join(cache, "yardo", "zsh-completions")
	if b, err := os.ReadFile(filepath.Join(compDir, "_just")); err != nil || !strings.HasPrefix(string(b), "#compdef just") {
		t.Fatalf("_just not cached: %v %q", err, b)
	}
	if _, err := os.Stat(filepath.Join(compDir, "_yq")); err == nil {
		t.Error("junk output must not be cached")
	}

	run() // warm: just is current, so it isn't run again
	if n := countCalls("just"); n != 1 {
		t.Errorf("just ran %d times, want 1 (warm start must do no work)", n)
	}

	// Upgrade: the binary becomes newer than its cache file.
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(bin, "just"), future, future); err != nil {
		t.Fatal(err)
	}
	run()
	if n := countCalls("just"); n != 2 {
		t.Errorf("just ran %d times after an upgrade, want 2", n)
	}
}

// The p10k item's config is the lean preset from the clone plus our
// overrides; `p10k configure` must still write ~/.p10k.zsh, not the preset.
func TestP10kConfig(t *testing.T) {
	c := readEmbedded(t, "conf/p10k-yardo.zsh")
	src := strings.Index(c, "source ~/.oh-my-zsh/custom/themes/powerlevel10k/config/p10k-lean.zsh")
	if src < 0 {
		t.Fatal("must source p10k's lean preset from the clone")
	}
	for _, want := range []string{
		"POWERLEVEL9K_LEFT_PROMPT_ELEMENTS=(os_icon dir vcs prompt_char)",
		"(${POWERLEVEL9K_RIGHT_PROMPT_ELEMENTS:#newline} time)",
		"POWERLEVEL9K_MODE=nerdfont-v3",
		"POWERLEVEL9K_PROMPT_ADD_NEWLINE=false",
		"POWERLEVEL9K_TRANSIENT_PROMPT=always",
		"POWERLEVEL9K_INSTANT_PROMPT=quiet",
	} {
		if i := strings.Index(c, want); i < src {
			t.Errorf("missing (after the preset): %s", want)
		}
	}
	if i := strings.Index(c, "POWERLEVEL9K_CONFIG_FILE=${${(%):-%x}:a}"); i < src {
		t.Error("POWERLEVEL9K_CONFIG_FILE must be reset after the preset sets it to itself")
	}
	if !strings.HasSuffix(strings.TrimSpace(c), "p10k reload") {
		t.Error("must end with p10k reload so the overrides take effect")
	}
	script := readEmbedded(t, "yardo.sh")
	if !strings.Contains(script, `[ -e "$home/.p10k.zsh" ] || `) {
		t.Error("install_p10k must keep an existing ~/.p10k.zsh")
	}
}

// The instant prompt runs first, and only for the p10k theme.
func TestZshrcInstantPrompt(t *testing.T) {
	tmpl := readEmbedded(t, "conf/zshrc.tmpl")
	ip := strings.Index(tmpl, "p10k-instant-prompt-")
	comp := strings.Index(tmpl, "source ~/.config/yardo/completions.zsh")
	if ip < 0 || ip > comp {
		t.Fatalf("instant prompt must come before everything else (ip=%d comp=%d)", ip, comp)
	}
	if !strings.Contains(tmpl, "$ZSH_THEME == powerlevel10k/*") {
		t.Error("instant prompt must be guarded on the p10k theme")
	}
}

// Sourced after a preset that defines BATTERY_STAGES as an array (as
// p10k-lean.zsh does), the overrides must not stop with a type error.
func TestP10kConfigSources(t *testing.T) {
	z := needZsh(t)
	home := t.TempDir()
	cfg := filepath.Join(home, ".oh-my-zsh/custom/themes/powerlevel10k/config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	preset := "typeset -g POWERLEVEL9K_RIGHT_PROMPT_ELEMENTS=(status newline)\n" +
		"typeset -g POWERLEVEL9K_BATTERY_STAGES=('a' 'b')\n" +
		"typeset -g POWERLEVEL9K_CONFIG_FILE=${${(%):-%x}:a}\n"
	if err := os.WriteFile(filepath.Join(cfg, "p10k-lean.zsh"), []byte(preset), 0o644); err != nil {
		t.Fatal(err)
	}
	p10k := filepath.Join(home, ".p10k.zsh")
	if err := os.WriteFile(p10k, []byte(readEmbedded(t, "conf/p10k-yardo.zsh")), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(z, "-f", "-c", `source ~/.p10k.zsh && print -r -- "$POWERLEVEL9K_CONFIG_FILE|${POWERLEVEL9K_RIGHT_PROMPT_ELEMENTS[*]}"`)
	cmd.Env = append(os.Environ(), "HOME="+home)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sourcing failed: %v\n%s", err, out)
	}
	want := p10k + "|status time"
	if got := strings.TrimSpace(string(out)); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// gcm, after oh-my-zsh's git plugin defines it, checks out the main
// branch and pulls it.
func TestZshrcGcmPulls(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("no zsh")
	}
	tmpl := readEmbedded(t, "conf/zshrc.tmpl")
	i := strings.Index(tmpl, "# gcm:")
	if i < 0 || i < strings.Index(tmpl, `source "$ZSH/oh-my-zsh.sh"`) {
		t.Fatal("gcm isn't redefined after oh-my-zsh")
	}
	block := tmpl[i : i+strings.Index(tmpl[i:], "\n\n")]
	out, err := exec.Command(zsh, "-fc", fmt.Sprintf("alias gcm='git checkout $(git_main_branch)'\n%s\nalias gcm", block)).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "git checkout $(git_main_branch) && git pull") {
		t.Errorf("%v: %s", err, out)
	}
	// Without the git plugin, no gcm.
	if out, _ := exec.Command(zsh, "-fc", block+"\nalias gcm").CombinedOutput(); strings.Contains(string(out), "git") {
		t.Errorf("gcm without the plugin: %s", out)
	}
}

// helpers.sh loads whole after oh-my-zsh's terraform plugin: a function
// named as one of its aliases (tft is terraform test) is a parse error in
// zsh, and nothing after it would load.
func TestHelpersLoadOverTerraformAliases(t *testing.T) {
	z := needZsh(t)
	f := filepath.Join(t.TempDir(), "helpers.sh")
	if err := os.WriteFile(f, []byte(readEmbedded(t, "conf/helpers.sh")), 0o644); err != nil {
		t.Fatal(err)
	}
	var aliases string
	for _, a := range []string{"tf", "tfa", "tfd", "tfp", "tft", "tfs", "tfw", "tfat", "tfpt", "tftargets", "tfd", "tfatg", "tfptg"} {
		aliases += "alias " + a + "='terraform x'; "
	}
	out, err := exec.Command(z, "-fc", aliases+"source "+f+" && whence -w tftargets tfat tfpt tfatg tfptg tfa tfp tfd openssl_connect").CombinedOutput()
	if err != nil || strings.Count(string(out), ": function") != 9 {
		t.Errorf("helpers.sh over terraform's aliases: %v\n%s", err, out)
	}
}
