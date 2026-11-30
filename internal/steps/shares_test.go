package steps

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

// shareExec answers as a machine with Samba and NFS installed: smbd and
// nfs-server run once started, pdbedit lists the user once smbpasswd has
// added them, exportfs lists ~/designs once exported.
func shareExec() *fakeExec {
	started, added, exported := false, false, false
	x := &fakeExec{}
	x.reply = func(c Cmd) ([]byte, error) {
		switch {
		case c.Name == "systemctl" && c.Args[0] == "enable":
			started = true
		case c.Name == "systemctl" && (c.Args[0] == "is-enabled" || c.Args[0] == "is-active") && !started:
			return nil, errors.New("inactive")
		case c.Name == "smbpasswd" && c.Args[1] == "-a":
			added = true
		case c.Name == "pdbedit" && added:
			return []byte("ada:1000:\n"), nil
		case c.Name == "exportfs" && c.Args[0] == "-ra":
			exported = true
		case c.Name == "exportfs" && exported:
			return []byte("/home/ada/designs  *(sync,wdelay,hide,no_subtree_check,anonuid=1000,anongid=1000,sec=sys,rw,secure,root_squash,all_squash)\n"), nil
		}
		return nil, nil
	}
	return x
}

func shareEnv(t *testing.T, x *fakeExec) *Env {
	e := testEnv(t, x)
	e.Group, e.UID, e.GID = "ada", 1000, 1000
	put(t, e.Path(smbConf), "[global]\n   workgroup = WORKGROUP\n\n[printers]\n   comment = All Printers\n")
	return e
}

func TestSMBDesigns(t *testing.T) {
	x := shareExec()
	e := shareEnv(t, x)
	st := step(t, catalog.Step{Type: "go:smb_designs"})
	if check(t, e, st) {
		t.Fatal("Check = true before anything is written")
	}
	apply(t, e, st)
	if got := read(t, e.Path("/etc/samba/yardo/designs-ada.conf")); got != `# yardo rewrites this file: ada's ~/designs, for ada only.
[designs]
	path = /home/ada/designs
	valid users = ada
	force user = ada
	force group = ada
	read only = no
	guest ok = no
	browseable = yes
	create mask = 0644
	directory mask = 0755
` {
		t.Errorf("share:\n%s", got)
	}
	if got := read(t, e.Path(smbGlobal)); !strings.Contains(got, "\nserver min protocol = SMB3\nload printers = no\n") {
		t.Errorf("global:\n%s", got)
	}
	// The settings under [global], before the distro's own; the share at
	// the end, after [printers].
	if got := read(t, e.Path(smbConf)); got != "[global]\ninclude = /etc/samba/yardo/global.conf\n   workgroup = WORKGROUP\n\n[printers]\n   comment = All Printers\n\ninclude = /etc/samba/yardo/designs-ada.conf\n" {
		t.Errorf("smb.conf:\n%s", got)
	}
	pw := read(t, e.Path(SMBPassword))
	if fi, err := os.Stat(e.Path(SMBPassword)); err != nil || fi.Mode().Perm() != 0o600 || len(strings.TrimSpace(pw)) < 20 {
		t.Errorf("password %q: %v", pw, err)
	}
	var set Cmd
	for _, c := range x.ran {
		if c.Name == "smbpasswd" {
			set = c
		}
	}
	if p := strings.TrimSpace(pw); string(set.Stdin) != p+"\n"+p+"\n" || strings.Contains(set.String(), p) {
		t.Errorf("smbpasswd: %s, stdin %q", set, set.Stdin)
	}
	if _, err := os.Stat(e.Path("~/designs/README.txt")); err != nil {
		t.Error("no ~/designs")
	}
	if got := strings.Join(x.commands(), "; "); !strings.Contains(got, "systemctl reload smbd") {
		t.Errorf("ran %s", got)
	}
	if !check(t, e, st) {
		t.Fatal("Check = false once applied")
	}
	// Again: nothing new, the password kept.
	x.ran = nil
	apply(t, e, st)
	if got := strings.Join(x.commands(), "; "); strings.Contains(got, "smbpasswd") || strings.Contains(got, "reload") {
		t.Errorf("applied again: %s", got)
	}
	if read(t, e.Path(SMBPassword)) != pw {
		t.Error("password changed")
	}

	p := &RemovePlan{}
	if err := st.(Undoer).PlanUndo(context.Background(), e, p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"/etc/samba/yardo/designs-ada.conf", smbGlobal, SMBPassword} {
		if exists(e.Path(f)) {
			t.Errorf("%s stayed", f)
		}
	}
	if got := read(t, e.Path(smbConf)); got != "[global]\n   workgroup = WORKGROUP\n\n[printers]\n   comment = All Printers\n" {
		t.Errorf("smb.conf after:\n%s", got)
	}
	if !exists(e.Path("~/designs/README.txt")) {
		t.Error("~/designs went")
	}
}

func TestNFSDesigns(t *testing.T) {
	x := shareExec()
	e := shareEnv(t, x)
	st := step(t, catalog.Step{Type: "go:nfs_designs"})
	if check(t, e, st) {
		t.Fatal("Check = true before anything is written")
	}
	apply(t, e, st)
	if got := read(t, e.Path("/etc/exports.d/yardo-designs-ada.exports")); got != "# yardo rewrites this file: ada's ~/designs, as them.\n/home/ada/designs *(rw,sync,no_subtree_check,all_squash,anonuid=1000,anongid=1000)\n" {
		t.Errorf("exports:\n%s", got)
	}
	if !check(t, e, st) {
		t.Fatal("Check = false once applied")
	}
	p := &RemovePlan{}
	if err := st.(Undoer).PlanUndo(context.Background(), e, p); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if exists(e.Path("/etc/exports.d/yardo-designs-ada.exports")) || !exists(e.Path("~/designs/README.txt")) {
		t.Error("removing: the export stayed, or ~/designs went")
	}
	if got := strings.Join(x.commands(), "; "); !strings.HasSuffix(got, "exportfs -ra") {
		t.Errorf("ran %s", got)
	}
}

func TestShareTables(t *testing.T) {
	smb := string(smbTable().text())
	for _, want := range []string{"table inet yardo_smb {", "\t\tiifname \"lo\" accept\n\t\tiifname { \"tailscale0\", ", "\t\ttcp dport 445 drop\n", "\t\ttcp dport 139 drop\n", "\t\tudp dport { 137, 138 } drop\n"} {
		if !strings.Contains(smb, want) {
			t.Errorf("smb table has no %q:\n%s", want, smb)
		}
	}
	nfs := string(nfsTable().text())
	for _, want := range []string{"table inet yardo_nfs {", "\t\ttcp dport 2049 drop\n", "\t\ttcp dport 111 drop\n", "\t\tudp dport { 2049, 111 } drop\n"} {
		if !strings.Contains(nfs, want) {
			t.Errorf("nfs table has no %q:\n%s", want, nfs)
		}
	}
	// Removed with the last share only.
	e := shareEnv(t, shareExec())
	put(t, e.Path("/etc/samba/yardo/designs-bob.conf"), "")
	p := &RemovePlan{}
	if err := (smbFirewallStep{}).PlanUndo(context.Background(), e, p); err != nil || len(p.Off) != 0 {
		t.Errorf("took off %v with bob's share there: %v", p.Off, err)
	}
	if err := (nfsFirewallStep{}).PlanUndo(context.Background(), e, p); err != nil || len(p.Off) != 1 {
		t.Errorf("nfs: took off %v: %v", p.Off, err)
	}
}
