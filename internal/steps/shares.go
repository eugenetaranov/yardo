package steps

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/eugenetaranov/yardo/internal/catalog"
)

// ~/designs on the user's laptop: a Samba share (Finder, Windows) and an
// NFS export (Linux, macOS's mount), for the user only. Both are let in
// only from this machine and the VPNs, whatever the gateway's access: a
// file share never goes on the internet.

const (
	smbConf   = "/etc/samba/smb.conf"
	smbDir    = "/etc/samba/yardo"
	smbGlobal = "/etc/samba/yardo/global.conf"
	// SMBPassword is the user's Samba password (smb://…/designs).
	SMBPassword = "~/.config/yardo/smb-password"
	exportsDir  = "/etc/exports.d"
)

func init() {
	RegisterGo("smb_designs", func(catalog.Step) Step { return smbDesignsStep{} })
	RegisterGo("smb_firewall", func(catalog.Step) Step { return smbFirewallStep{} })
	RegisterGo("nfs_designs", func(catalog.Step) Step { return nfsDesignsStep{} })
	RegisterGo("nfs_firewall", func(catalog.Step) Step { return nfsFirewallStep{} })
}

// smbGlobalText is what yardo sets in smb.conf's [global], by an include
// line: SMB3 only (macOS and Windows 10 speak it), no printers.
const smbGlobalText = `# yardo rewrites this file: settings for the shares it adds, included from
# smb.conf's [global].
server min protocol = SMB3
load printers = no
printing = bsd
printcap name = /dev/null
disable spoolss = yes
`

const smbGlobalLine = "include = " + smbGlobal

func smbShareFile(e *Env) string { return filepath.Join(smbDir, "designs-"+e.User+".conf") }

// smbShareLine includes the share at smb.conf's end: its file starts a
// section of its own, so it can't land in another.
func smbShareLine(e *Env) string { return "include = " + smbShareFile(e) }

// smbShareText is the share: the user's ~/designs, read-write, for them
// only, with files made as them.
func smbShareText(e *Env) []byte {
	return []byte(fmt.Sprintf(`# yardo rewrites this file: %[1]s's ~/designs, for %[1]s only.
[designs]
	path = %[2]s
	valid users = %[1]s
	force user = %[1]s
	force group = %[3]s
	read only = no
	guest ok = no
	browseable = yes
	create mask = 0644
	directory mask = 0755
`, e.User, filepath.Join(e.Home, "designs"), e.Group))
}

// smbConfWith is smb.conf with yardo's two include lines: the settings
// right under [global], the share at the end.
func smbConfWith(cur []byte, share string) []byte {
	lines := strings.Split(string(cur), "\n")
	if !slices.Contains(lines, smbGlobalLine) {
		i := slices.IndexFunc(lines, func(l string) bool { return strings.TrimSpace(l) == "[global]" })
		if i < 0 {
			lines = append([]string{"[global]", smbGlobalLine}, lines...)
		} else {
			lines = slices.Insert(lines, i+1, smbGlobalLine)
		}
	}
	return WithLine([]byte(strings.Join(lines, "\n")), share, "")
}

// othersShare: another user's share or export is in dir, so what they
// all use (the settings, the firewall table) stays.
func othersShare(e *Env, dir, prefix, own string) bool {
	fs, _ := filepath.Glob(e.Path(filepath.Join(dir, prefix+"*")))
	for _, f := range fs {
		if filepath.Base(f) != filepath.Base(own) {
			return true
		}
	}
	return false
}

// --- go:smb_designs ------------------------------------------------------------

type smbDesignsStep struct{}

func (smbDesignsStep) files(e *Env) []wantFile {
	return []wantFile{{smbGlobal, []byte(smbGlobalText), 0o644}, {smbShareFile(e), smbShareText(e), 0o644}}
}

func (s smbDesignsStep) Plan(e *Env) []Action {
	return []Action{{"dir", DesignsDir}, {"file", smbShareFile(e)}, {"line", fmt.Sprintf("%s: include %s, %s", smbConf, smbGlobal, smbShareFile(e))},
		{"file", SMBPassword}, {"run", "smbpasswd -a " + e.User}, {"unit", "enable-now smbd"}}
}

// smbUser: the user has a Samba password.
func smbUser(ctx context.Context, e *Env) bool {
	out, err := e.Exec.Run(ctx, Cmd{Name: "pdbedit", Args: []string{"-L"}})
	if err != nil {
		return false
	}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, e.User+":") {
			return true
		}
	}
	return false
}

func (s smbDesignsStep) Check(ctx context.Context, e *Env) (bool, error) {
	if !designsThere(e) {
		return false, nil
	}
	for _, w := range s.files(e) {
		if !same(e.Path(w.to), w) {
			return false, nil
		}
	}
	cur, err := os.ReadFile(e.Path(smbConf))
	if err != nil || string(smbConfWith(cur, smbShareLine(e))) != string(cur) {
		return false, nil
	}
	if _, err := os.Stat(e.Path(SMBPassword)); err != nil || !smbUser(ctx, e) {
		return false, nil
	}
	return systemctlStep{catalog.Step{Unit: "smbd"}}.Check(ctx, e)
}

func (smbDesignsStep) Down(ctx context.Context, e *Env) (bool, string) {
	return unitDown(ctx, e, "smbd"), "smbd"
}

func (s smbDesignsStep) Apply(ctx context.Context, e *Env) error {
	if err := ensureDesigns(e); err != nil {
		return err
	}
	changed := false
	for _, w := range s.files(e) {
		if p := e.Path(w.to); !same(p, w) {
			if err := writeFile(p, w.b, w.mode); err != nil {
				return err
			}
			changed = true
		}
	}
	conf := e.Path(smbConf)
	cur, err := os.ReadFile(conf)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if want := smbConfWith(cur, smbShareLine(e)); string(want) != string(cur) {
		if err := writeFile(conf, want, 0o644); err != nil {
			return err
		}
		changed = true
	}
	// The password: made once, kept in a file only the user reads, and
	// given to smbpasswd on its stdin (never on a command line).
	pw := e.Path(SMBPassword)
	b, err := os.ReadFile(pw)
	fresh := err != nil
	if fresh {
		r := make([]byte, 18)
		if _, err := rand.Read(r); err != nil {
			return err
		}
		b = []byte(base64.RawURLEncoding.EncodeToString(r) + "\n")
		if err := mkdirFor(e, pw, catalog.Step{To: SMBPassword}); err != nil {
			return err
		}
		if err := writeFile(pw, b, 0o600); err != nil {
			return err
		}
		if err := e.chown(pw, e.UID, e.GID); err != nil {
			return err
		}
	}
	if fresh || !smbUser(ctx, e) {
		p := strings.TrimSpace(string(b))
		if _, err := e.run(ctx, Cmd{Name: "smbpasswd", Args: []string{"-s", "-a", e.User}, Stdin: []byte(p + "\n" + p + "\n")}); err != nil {
			return err
		}
	}
	if changed {
		if _, err := e.run(ctx, Cmd{Name: "testparm", Args: []string{"-s"}}); err != nil {
			return fmt.Errorf("samba's config: %w", err)
		}
	}
	cmds := [][]string{{"enable", "--now", "smbd"}}
	if changed {
		cmds = append(cmds, []string{"reload", "smbd"})
	}
	for _, args := range cmds {
		if _, err := e.run(ctx, Cmd{Name: "systemctl", Args: args}); err != nil {
			return err
		}
	}
	host, _ := os.Hostname()
	e.note(fmt.Sprintf("~/designs is shared at smb://%s/designs (over a VPN; Finder: Go › Connect to Server), user %s, password: cat %s (here).", host, e.User, SMBPassword))
	return nil
}

// PlanUndo stops sharing: the share, its include line and the user's
// Samba password go; ~/designs and what's in it stay. The settings go
// with the last share.
func (smbDesignsStep) PlanUndo(_ context.Context, e *Env, p *RemovePlan) error {
	if !exists(e.Path(smbShareFile(e))) && !exists(e.Path(SMBPassword)) {
		return nil
	}
	p.off("the designs share", func(ctx context.Context) error {
		_, _ = e.run(ctx, Cmd{Name: "smbpasswd", Args: []string{"-x", e.User}})
		edit := rewrite(e.Path(smbConf), WithoutLine)
		if err := edit(smbShareLine(e)); err != nil {
			return err
		}
		fs := []string{smbShareFile(e), SMBPassword}
		if !othersShare(e, smbDir, "designs-", smbShareFile(e)) {
			if err := edit(smbGlobalLine); err != nil {
				return err
			}
			fs = append(fs, smbGlobal)
		}
		for _, f := range fs {
			if err := rmIfThere(e.Path(f)); err != nil {
				return err
			}
		}
		_ = os.Remove(e.Path(smbDir)) // yardo's folder, once empty
		_, _ = e.run(ctx, Cmd{Name: "systemctl", Args: []string{"try-reload-or-restart", "smbd"}})
		return nil
	})
	return nil
}

// --- go:nfs_designs ------------------------------------------------------------

func nfsExportsFile(e *Env) string {
	return filepath.Join(exportsDir, "yardo-designs-"+e.User+".exports")
}

// nfsExportsText exports the user's ~/designs read-write to any client
// (the firewall keeps it to the VPNs), every one of them squashed to the
// user, so files land as theirs.
func nfsExportsText(e *Env) []byte {
	return []byte(fmt.Sprintf("# yardo rewrites this file: %s's ~/designs, as them.\n%s *(rw,sync,no_subtree_check,all_squash,anonuid=%d,anongid=%d)\n",
		e.User, filepath.Join(e.Home, "designs"), e.UID, e.GID))
}

type nfsDesignsStep struct{}

func (nfsDesignsStep) Plan(e *Env) []Action {
	return []Action{{"dir", DesignsDir}, {"file", nfsExportsFile(e)}, {"unit", "enable-now nfs-server"}, {"run", "exportfs -ra"}}
}

func (nfsDesignsStep) Check(ctx context.Context, e *Env) (bool, error) {
	if !designsThere(e) || !same(e.Path(nfsExportsFile(e)), wantFile{b: nfsExportsText(e), mode: 0o644}) {
		return false, nil
	}
	if ok, _ := (systemctlStep{catalog.Step{Unit: "nfs-server"}}).Check(ctx, e); !ok {
		return false, nil
	}
	out, err := e.Exec.Run(ctx, Cmd{Name: "exportfs", Args: []string{"-s"}})
	return err == nil && strings.Contains(string(out), filepath.Join(e.Home, "designs")+" "), nil
}

func (nfsDesignsStep) Down(ctx context.Context, e *Env) (bool, string) {
	return unitDown(ctx, e, "nfs-server"), "nfs-server"
}

func (nfsDesignsStep) Apply(ctx context.Context, e *Env) error {
	if err := ensureDesigns(e); err != nil {
		return err
	}
	if p := e.Path(nfsExportsFile(e)); !same(p, wantFile{b: nfsExportsText(e), mode: 0o644}) {
		if err := writeFile(p, nfsExportsText(e), 0o644); err != nil {
			return err
		}
	}
	for _, c := range []Cmd{{Name: "systemctl", Args: []string{"enable", "--now", "nfs-server"}}, {Name: "exportfs", Args: []string{"-ra"}}} {
		if _, err := e.run(ctx, c); err != nil {
			return err
		}
	}
	host, _ := os.Hostname()
	dir := filepath.Join(e.Home, "designs")
	e.note(fmt.Sprintf("~/designs is exported over NFS (over a VPN): on a Mac  sudo mount -t nfs -o vers=4,resvport %[1]s:%[2]s ~/designs, on Linux  sudo mount -t nfs4 %[1]s:%[2]s /mnt/designs.", host, dir))
	return nil
}

// PlanUndo stops exporting ~/designs; the folder and what's in it stay.
func (nfsDesignsStep) PlanUndo(_ context.Context, e *Env, p *RemovePlan) error {
	if !exists(e.Path(nfsExportsFile(e))) {
		return nil
	}
	p.off("the NFS export of "+DesignsDir, func(ctx context.Context) error {
		if err := rmIfThere(e.Path(nfsExportsFile(e))); err != nil {
			return err
		}
		_, _ = e.run(ctx, Cmd{Name: "exportfs", Args: []string{"-ra"}})
		return nil
	})
	return nil
}

// --- go:smb_firewall, go:nfs_firewall: VPN only ------------------------------

// shareTable lets the ports in only from this machine and the VPN
// interfaces, always. A tcp port's drop is a line of its own, as the
// dashboard reads them.
func shareTable(name string, tcp, udp []int) fwTable {
	var b strings.Builder
	fmt.Fprintf(&b, "\tchain input {\n\t\ttype filter hook input priority filter - 1; policy accept;\n\t\tiifname \"lo\" accept\n\t\tiifname %s accept\n", nftSet(VPNInterfaces))
	for _, p := range tcp {
		fmt.Fprintf(&b, "\t\ttcp dport %d drop\n", p)
	}
	u := make([]string, len(udp))
	for i, p := range udp {
		u[i] = fmt.Sprint(p)
	}
	fmt.Fprintf(&b, "\t\tudp dport { %s } drop\n\t}\n", strings.Join(u, ", "))
	return fwTable{name: name, chains: b.String()}
}

// smbTable: SMB (445), and NetBIOS (139; 137, 138 for nmbd, which the
// package starts too).
func smbTable() fwTable { return shareTable("yardo_smb", []int{445, 139}, []int{137, 138}) }

// nfsTable: NFS (2049) and rpcbind (111), which NFSv3 clients ask first.
func nfsTable() fwTable { return shareTable("yardo_nfs", []int{2049, 111}, []int{2049, 111}) }

type smbFirewallStep struct{}

func (smbFirewallStep) Plan(*Env) []Action {
	return []Action{{"run", fmt.Sprintf("nft: SMB (445, 139) only from this machine and %s (%s)", strings.Join(VPNInterfaces, ", "), smbTable().file())}}
}

func (smbFirewallStep) Check(ctx context.Context, e *Env) (bool, error) {
	return smbTable().Check(ctx, e), nil
}

func (smbFirewallStep) Apply(ctx context.Context, e *Env) error { return smbTable().Apply(ctx, e) }

// PlanUndo takes the table away with the last share.
func (smbFirewallStep) PlanUndo(_ context.Context, e *Env, p *RemovePlan) error {
	if othersShare(e, smbDir, "designs-", smbShareFile(e)) {
		return nil
	}
	p.off("the firewall table yardo_smb", func(ctx context.Context) error {
		return fwTable{name: "yardo_smb"}.Apply(ctx, e)
	})
	return nil
}

type nfsFirewallStep struct{}

func (nfsFirewallStep) Plan(*Env) []Action {
	return []Action{{"run", fmt.Sprintf("nft: NFS (2049, 111) only from this machine and %s (%s)", strings.Join(VPNInterfaces, ", "), nfsTable().file())}}
}

func (nfsFirewallStep) Check(ctx context.Context, e *Env) (bool, error) {
	return nfsTable().Check(ctx, e), nil
}

func (nfsFirewallStep) Apply(ctx context.Context, e *Env) error { return nfsTable().Apply(ctx, e) }

// PlanUndo takes the table away with the last export.
func (nfsFirewallStep) PlanUndo(_ context.Context, e *Env, p *RemovePlan) error {
	if othersShare(e, exportsDir, "yardo-designs-", nfsExportsFile(e)) {
		return nil
	}
	p.off("the firewall table yardo_nfs", func(ctx context.Context) error {
		return fwTable{name: "yardo_nfs"}.Apply(ctx, e)
	})
	return nil
}
