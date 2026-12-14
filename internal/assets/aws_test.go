package assets

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// aws.sh's commands, in zsh and bash, with a yardo that records what it
// was asked and picks "prod" for aws-profile: the shell then has it, the
// old name too, and completion names the profiles.
func TestAWSShell(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	home := filepath.Join(dir, "home")
	for _, d := range []string{bin, filepath.Join(home, ".aws")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".aws", "config"), []byte("[default]\nregion = x\n[profile prod]\nregion = y\n[sso-session acme]\nsso_start_url = u\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "log")
	yardo := `#!/bin/sh
echo "$*" >> ` + log + `
case "$*" in
  "aws profile --out "*|"aws profile use "*) out=; while [ $# -gt 0 ]; do [ "$1" = --out ] && out=$2; shift; done; echo prod > "$out" ;;
  "aws sso warn") echo "AWS SSO: acme ran out: aws-sso login acme" ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "yardo"), []byte(yardo), 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "aws.sh")
	if err := os.WriteFile(src, []byte(readEmbedded(t, "conf/aws.sh")), 0o644); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + home}
	shells := map[string][]string{}
	if z, err := exec.LookPath("zsh"); err == nil {
		shells["zsh"] = []string{z, "-f", "-c"}
	}
	if b, err := exec.LookPath("bash"); err == nil {
		shells["bash"] = []string{b, "--norc", "-c"}
	}
	if len(shells) == 0 {
		t.Skip("no zsh or bash")
	}
	for name, sh := range shells {
		_ = os.Remove(log)
		script := ". " + src + `
aws-profile
echo "now=$AWS_PROFILE"
aws_profile prod >/dev/null
aws-profile add sso
aws-sso status
aws-whoami prod
_yardo_aws_profiles | tr '\n' ' '; echo
_yardo_aws_logins
`
		c := exec.Command(sh[0], append(sh[1:], script)...)
		c.Env = env
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		for _, want := range []string{"AWS_PROFILE=prod\nnow=prod\n", "default prod \nacme\n"} {
			if !strings.Contains(string(out), want) {
				t.Errorf("%s: no %q in:\n%s", name, want, out)
			}
		}
		b, _ := os.ReadFile(log)
		got := strings.Split(strings.TrimSpace(string(b)), "\n")
		var use []string
		for _, l := range got {
			if f := strings.Fields(l); len(f) > 3 && f[len(f)-2] == "--out" {
				l = strings.Join(f[:len(f)-1], " ") + " F"
			}
			use = append(use, l)
		}
		want := "aws profile --out F|aws profile use prod --out F|aws profile add sso|aws sso status|aws whoami prod"
		if strings.Join(use, "|") != want {
			t.Errorf("%s: yardo ran\n%s\nwant\n%s", name, strings.Join(use, "|"), want)
		}
	}
}

// A new interactive shell prints the login warning once; a script's
// doesn't.
func TestAWSShellWarns(t *testing.T) {
	z, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "yardo"), []byte("#!/bin/sh\n[ \"$*\" = 'aws sso warn' ] && echo 'AWS SSO: acme ran out'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "aws.sh")
	if err := os.WriteFile(src, []byte(readEmbedded(t, "conf/aws.sh")), 0o644); err != nil {
		t.Fatal(err)
	}
	for args, want := range map[string]bool{"-f -i -c": true, "-f -c": false} {
		c := exec.Command(z, append(strings.Fields(args), ". "+src)...)
		c.Env = []string{"PATH=" + dir + ":/usr/bin:/bin", "HOME=" + dir}
		out, _ := c.CombinedOutput()
		if got := strings.Contains(string(out), "AWS SSO: acme ran out"); got != want {
			t.Errorf("zsh %s: warned %v:\n%s", args, got, out)
		}
	}
}

// With compinit loaded (oh-my-zsh's, before the drop-ins), the three
// commands complete.
func TestAWSShellCompletion(t *testing.T) {
	z, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "aws.sh")
	if err := os.WriteFile(src, []byte(readEmbedded(t, "conf/aws.sh")), 0o644); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(z, "-f", "-c", "autoload -Uz compinit; compinit -u -d "+filepath.Join(dir, "zcd")+"; . "+src+"; print -r -- $_comps[aws-profile] $_comps[aws-sso] $_comps[aws-whoami]")
	c.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir}
	out, err := c.CombinedOutput()
	if got := strings.TrimSpace(string(out)); err != nil || got != "_yardo_aws_profile _yardo_aws_sso _yardo_aws_whoami" {
		t.Errorf("completions %q: %v", got, err)
	}
}
