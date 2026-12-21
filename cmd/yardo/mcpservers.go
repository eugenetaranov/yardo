package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/eugenetaranov/yardo/internal/answers"
	"github.com/eugenetaranov/yardo/internal/mcp"
	"github.com/eugenetaranov/yardo/internal/steps"
	"github.com/eugenetaranov/yardo/internal/ui"
)

// foundServer is a server in ~/.mcp: entry is how the answers name it
// (jira, opensearch:prod), registered whether the gateway has it now.
type foundServer struct {
	entry      string
	registered bool
	own        bool // its own spec, not the catalog's
	linked     bool // a spec of its own or a link: mcp-sync keeps it on
	readOnly   bool // registered with --read-only
	// What it signs in to AWS with, from its env: AWS_PROFILE, whether it
	// has keys of its own, and (Kubernetes) KUBECONFIG and K8S_CONTEXT.
	awsProfile, kubeconfig, kubeContext string
	ownKeys                             bool
}

// mcpOwner is who owns ~/.mcp: the gateway's service user, or the user
// before there is one.
func mcpOwner(login string) string {
	if goos == "darwin" {
		return login
	}
	if _, err := user.Lookup("mcp-" + login); err == nil {
		return "mcp-" + login
	}
	return login
}

// findMCP lists the servers in login's ~/.mcp, as its owner (a symlink
// planted there then can't show root's files): one line per directory
// with an env, "<name>\t<spec link or own>\t<registered 0|1>\t<read-only
// 0|1>" (read-only: registered with --read-only).
func findMCP(ctx context.Context, login string, specs map[string]*mcp.Spec) []foundServer {
	script := `cd -- "$1" 2>/dev/null || exit 0
for d in */; do
  d=${d%/}; [ -f "$d/env" ] || continue
  t=; if [ -L "$d/spec" ]; then t=$(readlink -- "$d/spec"); elif [ -f "$d/spec" ]; then t=own; fi
  r=0; [ -f "$d/.registered.json" ] && r=1
  ro=0; grep -q '"--read-only"' "$d/.registered.json" 2>/dev/null && ro=1
  v() { sed -n "s/^$1=//p" "$d/env" 2>/dev/null | tail -n 1 | tr -d '\t'; }
  k=0; [ -n "$(v AWS_ACCESS_KEY_ID)" ] && k=1
  printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$d" "$t" "$r" "$ro" "$(v AWS_PROFILE)" "$k" "$(v KUBECONFIG)" "$(v K8S_CONTEXT)"
done`
	out, err := steps.UserCommand(ctx, mcpOwner(login), "sh", "-c", script, "_", filepath.Join(homeOf(login), ".mcp")).Output()
	if err != nil {
		return nil
	}
	return parseFound(string(out), specs)
}

// parseFound reads findMCP's lines. A directory is a catalog server
// (jira), another instance of one (opensearch-prod, its spec a link to
// opensearch.spec; or once dropped, with no link, named <spec>-<label>),
// or a server of its own (its own spec). Anything else isn't a server.
func parseFound(out string, specs map[string]*mcp.Spec) []foundServer {
	var found []foundServer
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "\t")
		if len(f) == 3 {
			f = append(f, "0")
		}
		if len(f) == 4 {
			f = append(f, "", "0", "", "")
		}
		if len(f) != 8 || !mcp.ValidName(f[0]) {
			continue
		}
		name, link, reg := f[0], f[1], f[2] == "1"
		entry := ""
		switch {
		case link == "own":
			entry = name
		case link != "" && strings.HasSuffix(link, ".spec"):
			spec := strings.TrimSuffix(filepath.Base(link), ".spec")
			if label, ok := strings.CutPrefix(name, spec+"-"); ok && specs[spec] != nil && mcp.ValidLabel(label) {
				entry = fmt.Sprintf("%s:%s", spec, label)
			} else if name == spec && specs[spec] != nil {
				entry = name // renamed back from another instance
			}
		case specs[name] != nil:
			entry = name
		default:
			// The longest spec it's another instance of.
			best := ""
			for spec := range specs {
				if label, ok := strings.CutPrefix(name, spec+"-"); ok && mcp.ValidLabel(label) && len(spec) > len(best) {
					best = spec
				}
			}
			if best != "" {
				entry = fmt.Sprintf("%s:%s", best, strings.TrimPrefix(name, best+"-"))
			}
		}
		if entry != "" {
			found = append(found, foundServer{entry: entry, registered: reg, own: link == "own", linked: link != "", readOnly: f[3] == "1",
				awsProfile: f[4], ownKeys: f[5] == "1", kubeconfig: f[6], kubeContext: f[7]})
		}
	}
	return found
}

// mcpSyncAs runs mcp-sync args as ~/.mcp's owner, on the user's gateway.
func (k *asker) mcpSyncAs(ctx context.Context, args ...string) error {
	if k.mcpSync != nil {
		return k.mcpSync(args...)
	}
	a := *k.a
	if a.MCPPort == 0 && k.port != nil {
		a.MCPPort = k.port()
	}
	c := mcpSyncCmd(ctx, k.share, &a, args...)
	out, err := c.CombinedOutput()
	s := strings.TrimSpace(string(out))
	if err != nil && s != "" {
		lines := strings.Split(s, "\n")
		return fmt.Errorf("%s", strings.TrimPrefix(lines[len(lines)-1], "mcp-sync: "))
	}
	if s != "" {
		fmt.Fprintln(k.out, s)
	}
	return err
}

// retiredMCP are catalog servers their makers retired (yardo ships them
// no more: steps.RetiredSpecs), and what replaces each: one set up before
// says so on the menu, to delete.
var retiredMCP = map[string]string{"aws-api": "aws", "kubernetes": "k8s"}

// mcpRows are the menu's MCP servers: yardo's (entries), then the others
// found in ~/.mcp, each with its state. inputs are the MCP servers' empty
// values ("~/.mcp/<name>/env: KEY"); checked: the gateway's state is known.
// st is mcp-sync status's say, when it could (it wins over the rest).
func mcpRows(entries []string, found []foundServer, inputs []string, specs map[string]*mcp.Spec, checked bool, st map[string]syncState) []ui.MCPServer {
	byEntry := map[string]foundServer{}
	for _, f := range found {
		byEntry[f.entry] = f
	}
	missing := map[string][]string{}
	for _, in := range inputs {
		path, key, ok := strings.Cut(in, ": ")
		if rest, isMCP := strings.CutPrefix(path, "~/.mcp/"); ok && isMCP {
			n := strings.SplitN(rest, "/", 2)[0]
			missing[n] = append(missing[n], key)
		}
	}
	row := func(entry string, yardo bool) (ui.MCPServer, bool) {
		spec, name, err := mcp.Instance(entry)
		if err != nil {
			return ui.MCPServer{}, false
		}
		f, there := byEntry[entry]
		r := ui.MCPServer{Entry: entry, Name: name, Spec: spec, Yardo: yardo, Keys: missing[name]}
		if f.own {
			r.Spec = "" // its own, even named after a catalog one
		} else if s := specs[spec]; s != nil {
			r.About = s.Description
		}
		if spec == "aws" && !f.own && f.registered {
			r.Note = awsMode(f.readOnly)
		}
		switch {
		case specs[spec] == nil && !f.own && !yardo:
			return ui.MCPServer{}, false // found, with nothing to run it by
		case specs[spec] == nil && !f.own:
			r.State = "nospec"
		case !yardo && f.registered && f.linked:
			r.State = "byhand"
		case !yardo:
			r.State = "unlisted"
		case len(r.Keys) > 0:
			r.State = "secret"
		case !there:
			r.State = "new" // not set up yet: the next run makes it
		case !checked:
			r.State = "unchecked"
		case f.registered:
			r.State = "ok"
		default:
			r.State = "failed"
		}
		if s, ok := st[name]; ok && yardo {
			switch s.state {
			case "ok":
				r.State = "ok"
			case "waiting":
				r.State, r.Keys = "secret", strings.Fields(s.detail)
			case "failed":
				r.State, r.Detail = "failed", awsHint(spec, s.detail)
			case "refused":
				r.State, r.Detail = "refused", s.detail
			case "changed", "unregistered":
				r.State = "pending"
			case "noenv":
				r.State = "new"
			case "off":
				r.State, r.Off, r.Keys, r.Detail = "off", s.detail, nil, ""
			}
		}
		return r, true
	}
	var out []ui.MCPServer
	for _, e := range entries {
		if r, ok := row(e, true); ok {
			if instead := retiredMCP[entrySpec(r)]; instead != "" {
				r.State, r.Instead = "retired", instead
			}
			out = append(out, r)
		}
	}
	for _, f := range found {
		if !slices.Contains(entries, f.entry) && !slices.ContainsFunc(out, func(r ui.MCPServer) bool { return r.Entry == f.entry }) {
			if r, ok := row(f.entry, false); ok {
				out = append(out, r)
			}
		}
	}
	return out
}

// entrySpec is r's spec, even when it's gone from the catalog.
func entrySpec(r ui.MCPServer) string {
	s, _, _ := mcp.Instance(r.Entry)
	return s
}

// mcpOutcome is what an MCP server action leaves: apply the MCP servers
// again (edit: the env files to open in the editor after), or stay on the
// menu with toast.
type mcpOutcome struct {
	apply bool
	edit  []string
	toast string
	sync  string // register now (mcp-sync), and say how name went
}

// mcpDo does act to an MCP server, changing the answers' servers; on an
// error they're as they were.
func (k *asker) mcpDo(ctx context.Context, act ui.MCPAct, specs map[string]*mcp.Spec) (mcpOutcome, error) {
	if act.Do == "elsewhere" || act.Do == "review" {
		r, err := k.addons(ctx)
		if err != nil {
			return mcpOutcome{}, err
		}
		r.out = os.Stdout                                           // the report, above the prompts
		r.sync = func(context.Context, string) string { return "" } // the menu registers it
		before := len(k.a.MCPServers)
		toast, err := r.menuDo(ctx, "mcp", act)
		if err != nil {
			return mcpOutcome{}, err
		}
		if len(k.a.MCPServers) > before {
			return mcpOutcome{sync: k.a.MCPServers[len(k.a.MCPServers)-1]}, nil
		}
		return mcpOutcome{toast: toast}, nil
	}
	if act.Do == "off" || act.Do == "on" {
		return k.mcpSwitch(ctx, act)
	}
	if act.Do == "restart" {
		return k.mcpRestart(ctx, act)
	}
	if act.Do == "cleanup" {
		n, err := k.cleanOrphans(ctx)
		if err != nil {
			return mcpOutcome{}, fmt.Errorf("couldn't clean up: %w", err)
		}
		return mcpOutcome{toast: orphansSay(n)}, nil
	}
	spec, name, err := mcp.Instance(act.Entry)
	if err != nil {
		return mcpOutcome{}, err
	}
	before := slices.Clone(k.a.MCPServers)
	adopt := func() {
		if !slices.Contains(k.a.MCPServers, act.Entry) {
			k.a.MCPServers = append(k.a.MCPServers, act.Entry)
		}
	}
	switch act.Do {
	case "add":
		adopt()
		out := mcpOutcome{apply: true}
		if s := specs[spec]; s != nil && len(s.Keys)+len(s.Optional) > 0 {
			out.edit = []string{name} // once the run has made its env
		}
		return out, nil
	case "adopt":
		adopt()
		return mcpOutcome{apply: true}, nil
	case "edit", "editfile":
		yardo := slices.Contains(k.a.MCPServers, act.Entry)
		adopt()
		if yardo && act.Do == "edit" {
			// An AWS profile or a Kubernetes context, picked, or the
			// form, instead of the file.
			env, _, ok, err := k.configure(ctx, specs[spec], spec, name)
			if errors.Is(err, ui.ErrQuit) {
				return mcpOutcome{toast: name + ": nothing changed."}, nil
			}
			if err != nil {
				k.a.MCPServers = before
				return mcpOutcome{}, err
			}
			if ok {
				if len(env) > 0 {
					if err := k.setEnv(ctx, name, env); err != nil {
						return mcpOutcome{}, err
					}
				}
				return mcpOutcome{sync: name}, nil
			}
		}
		edited, err := k.editNow(ctx, name)
		if err != nil {
			k.a.MCPServers = before
			return mcpOutcome{}, err
		}
		if edited && yardo {
			return mcpOutcome{sync: name}, nil // registered now, said on the menu
		}
		out := mcpOutcome{apply: true}
		if !edited {
			out.edit = []string{name} // no env yet: the run makes it from the spec
		}
		return out, nil
	case "retry":
		return mcpOutcome{sync: name}, nil
	case "rename":
		_, to, err := mcp.Instance(act.To)
		if err != nil {
			return mcpOutcome{}, err
		}
		if err := k.mcpSyncAs(ctx, "rename", name, to); err != nil {
			return mcpOutcome{}, fmt.Errorf("couldn't rename %s: %w", name, err)
		}
		i := slices.Index(k.a.MCPServers, act.Entry)
		if i < 0 {
			// Not yardo's: renamed, and as it was (off stays off).
			return mcpOutcome{toast: fmt.Sprintf("%s is %s now.", name, to)}, nil
		}
		k.a.MCPServers[i] = act.To
		return mcpOutcome{apply: true}, nil
	case "delete":
		if err := k.mcpSyncAs(ctx, "remove", name); err != nil {
			return mcpOutcome{}, fmt.Errorf("couldn't delete %s: %w", name, err)
		}
		k.a.MCPServers = slices.DeleteFunc(k.a.MCPServers, func(e string) bool { return e == act.Entry })
		mcpForget(k.a.User, act.Entry)
		return mcpOutcome{toast: name + " deleted."}, nil
	}
	return mcpOutcome{}, fmt.Errorf("nothing to do for %q", act.Do)
}

// mcpSwitch turns a server (act.Entry; "": all of them) off or on, now:
// mcp-sync keeps the choice and tells the gateway. Nothing to apply.
func (k *asker) mcpSwitch(ctx context.Context, act ui.MCPAct) (mcpOutcome, error) {
	args, who := []string{act.Do}, "all servers"
	if act.Entry != "" {
		_, name, err := mcp.Instance(act.Entry)
		if err != nil {
			return mcpOutcome{}, err
		}
		args, who = append(args, name), name
	}
	var out bytes.Buffer
	k2 := *k
	k2.out = &out
	if err := k2.mcpSyncAs(ctx, args...); err != nil {
		return mcpOutcome{}, fmt.Errorf("couldn't turn %s %s: %w", who, act.Do, err)
	}
	return mcpOutcome{toast: switchSays(who, act.Do, strings.Contains(out.String(), "once the gateway runs"))}, nil
}

// mcpRestart starts a server (act.Entry; "": all of them) afresh, now:
// mcp-sync deregisters it, removes its Docker containers (all: every
// server's, those the gateway lost included) and registers it again.
func (k *asker) mcpRestart(ctx context.Context, act ui.MCPAct) (mcpOutcome, error) {
	args, who := []string{"restart"}, "all servers"
	if act.Entry != "" {
		_, name, err := mcp.Instance(act.Entry)
		if err != nil {
			return mcpOutcome{}, err
		}
		args, who = append(args, name), name
	}
	var out bytes.Buffer
	k2 := *k
	k2.out = &out
	if err := k2.mcpSyncAs(ctx, args...); err != nil {
		return mcpOutcome{}, fmt.Errorf("couldn't restart %s: %w", who, err)
	}
	removed := "no container"
	switch n := strings.Count(out.String(), ": removed container "); {
	case n == 1:
		removed = "1 container"
	case n > 1:
		removed = fmt.Sprintf("%d containers", n)
	}
	return mcpOutcome{toast: fmt.Sprintf("✓ %s restarted, %s removed: new agent sessions start it afresh.", who, removed)}, nil
}

// mcpSwitcher applies the servers turned off and on on the menu, in the
// background: mcp-sync, then the servers' rows as they are now (only
// theirs: nothing else is checked again). One that fails stops the rest;
// the rows say how far it got.
func (o *options) mcpSwitcher(ctx context.Context, a *answers.Answers) ui.Switcher {
	return func(acts []ui.MCPAct) ([]ui.MCPServer, bool, string, error) {
		k := &asker{a: a, share: o.share(), out: io.Discard}
		var says []string
		var err error
		for _, act := range acts {
			var out mcpOutcome
			if out, err = k.mcpSwitch(ctx, act); err != nil {
				break
			}
			says = append(says, out.toast)
		}
		specs := o.mcpSpecs(ctx)
		sync, _ := o.mcpStatus(ctx, a)
		found := findMCP(ctx, a.User, specs)
		rows := mcpRows(a.MCPServers, found, nil, specs, true, sync)
		withLogins(rows, mcpLogins(ctx, a.User, found))
		return rows, sync["*"].state == "off", appliedSays(acts, says), err
	}
}

// appliedSays is what applying acts did, says each one's: one says it
// all; more are named in a line.
func appliedSays(acts []ui.MCPAct, says []string) string {
	if len(says) == 1 {
		return says[0]
	}
	var what []string
	later := false
	for n, act := range acts[:len(says)] {
		who := "all servers"
		if act.Entry != "" {
			_, who, _ = mcp.Instance(act.Entry)
		}
		what = append(what, fmt.Sprintf("%s %s", who, act.Do))
		later = later || strings.Contains(says[n], "once the gateway runs")
	}
	s := "✓ Applied: " + strings.Join(what, ", ")
	if later {
		return s + " (once the gateway runs: Fix it from Home)."
	}
	return s + ". New agent sessions see the change."
}

// switchSays is what turning who (a server, or "all servers") off or on
// did; later: the gateway didn't answer, so it's once it runs.
func switchSays(who, do string, later bool) string {
	s := fmt.Sprintf("✓ %s %s", who, do)
	switch {
	case later:
		return s + ": once the gateway runs (Fix it from Home)."
	case who == "all servers" && do == "off":
		return s + ": new agent sessions see no MCP tools."
	case who == "all servers":
		return s + ": each as you left it."
	case do == "off":
		return s + ": new agent sessions won't see its tools."
	}
	return fmt.Sprintf("%s: new agent sessions see its tools as %s__<tool>.", s, who)
}

// setEnv sets keys in server name's env.
func (k *asker) setEnv(ctx context.Context, name string, kv [][2]string) error {
	if k.mcpEnv != nil {
		return k.mcpEnv(name, kv)
	}
	return setMCPEnv(ctx, k.a.User, name, kv)
}

// editNow opens name's env in the editor, if there's one yet (else the
// run makes it from the spec, and it opens then: false).
func (k *asker) editNow(ctx context.Context, name string) (bool, error) {
	if k.edit != nil {
		return k.edit(name)
	}
	env := filepath.Join(homeOf(k.a.User), ".mcp", name, "env")
	if steps.UserCommand(ctx, mcpOwner(k.a.User), "test", "-f", env).Run() != nil {
		return false, nil
	}
	return true, editMCP(ctx, k.a.User, name)
}

// syncState is a server's state as mcp-sync status says it: ok, waiting
// (detail: the keys), changed, unregistered, failed (detail: why),
// nospec, noenv, off (detail: own or all). "*" is off when all are.
type syncState struct{ state, detail string }

// mcpSyncCmd is this version's mcp-sync (unpacked at start) with args,
// as login's ~/.mcp owner on its gateway: the installed one until a run
// has put this version's catalog in place, as the specs it reads are the
// installed ones (a newer script with older specs ran servers with limits
// the specs don't say they can't have).
func mcpSyncCmd(ctx context.Context, share string, a *answers.Answers, args ...string) *exec.Cmd {
	sync := filepath.Join(share, "mcp-sync")
	if _, err := os.Stat(sync); share == "" || err != nil || !catalogCurrent(share) {
		sync = steps.MCPSync(goos, homeOf(a.User))
	}
	port := a.MCPPort
	if port == 0 {
		port = answers.FirstMCPPort
	}
	return steps.UserCommand(ctx, mcpOwner(a.User), append([]string{"env",
		"MCP_DIR=" + filepath.Join(homeOf(a.User), ".mcp"), fmt.Sprintf("MCPJUNGLE_REGISTRY=http://127.0.0.1:%d", port),
		"MCP_SYNC_QUIET=1", sync}, args...)...)
}

// catalogCurrent is steps.MCPCatalogCurrent; tests set it.
var catalogCurrent = func(share string) bool {
	return steps.MCPCatalogCurrent("", share, goos, homeOf(steps.Me()))
}

// mcpStatus is each server's state (mcp-sync status), and whether the
// gateway can't be reached; nil when mcp-sync can't say.
func (o *options) mcpStatus(ctx context.Context, a *answers.Answers) (map[string]syncState, bool) {
	out, err := mcpSyncCmd(ctx, o.share(), a, "status").Output()
	if err != nil {
		return nil, false
	}
	return parseStatus(string(out))
}

func parseStatus(out string) (map[string]syncState, bool) {
	st := map[string]syncState{}
	down := false
	for _, l := range strings.Split(out, "\n") {
		f := strings.SplitN(l, "\t", 3)
		if len(f) < 2 {
			continue
		}
		if f[0] == "-" && f[1] == "down" {
			down = true
			continue
		}
		s := syncState{state: f[1]}
		if len(f) == 3 {
			s.detail = f[2]
		}
		st[f[0]] = s
	}
	return st, down
}

// mcpSource is where a server runs from: its image or URL, and for an
// image pulled here, its version (the image's label, else its id) and
// when it was built.
type mcpSource struct {
	from, version, id string
	built             time.Time
	here              bool // the image is pulled here
}

// mcpSources is where each server named runs from (mcp-sync source); nil
// when mcp-sync can't say.
func (o *options) mcpSources(ctx context.Context, a *answers.Answers, names []string) map[string]mcpSource {
	out, err := mcpSyncCmd(ctx, o.share(), a, append([]string{"source"}, names...)...).Output()
	if err != nil {
		return nil
	}
	return parseSources(string(out))
}

func parseSources(out string) map[string]mcpSource {
	src := map[string]mcpSource{}
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 2 || f[1] == "" {
			continue
		}
		s := mcpSource{from: f[1]}
		if len(f) == 5 {
			s.here, s.version, s.id = true, f[2], strings.TrimPrefix(f[3], "sha256:")
			s.id = s.id[:min(7, len(s.id))]
			s.built, _ = time.Parse(time.RFC3339Nano, f[4])
		}
		src[f[0]] = s
	}
	return src
}

// cached says which of a server's image is pulled here: its version (the
// package's, else the image's) and digest, and when it was built; "" for
// a URL, "not pulled yet" for an image that isn't.
func (s mcpSource) cached() string {
	if !s.here {
		if strings.Contains(s.from, "://") {
			return ""
		}
		return "not pulled yet"
	}
	// The digest is a hash, plain beside a version: sha256: only alone.
	v := "sha256:" + s.id
	if s.version != "" {
		v = fmt.Sprintf("%s · %s", s.version, s.id)
	}
	if !s.built.IsZero() {
		v += ", built " + s.built.Format("2006-01-02")
	}
	return "cached: " + v
}

// says is a server's source in a line: from where, and what's cached.
func (s mcpSource) says() string {
	if c := s.cached(); c != "" {
		return fmt.Sprintf("%s (%s)", s.from, c)
	}
	return s.from
}

// mcpSyncNow registers yardo's servers (those changed or not registered
// yet) now, as the mcp_sync step does; mcp-sync's lines go to w.
func (o *options) mcpSyncNow(ctx context.Context, a *answers.Answers, w io.Writer) error {
	c := mcpSyncCmd(ctx, o.share(), a, mcpNames(a.MCPServers)...)
	c.Stdout, c.Stderr = w, w
	return c.Run()
}

// mcpSays is what a server's state reads as, in a line: what happened
// after it was synced.
func mcpSays(name, spec string, s syncState, ok bool) string {
	switch {
	case !ok:
		return name + ": yardo can't tell how it is (" + addonCLI() + " mcp status)."
	case s.state == "ok":
		return fmt.Sprintf("✓ %s: registered; agents see its tools as %s__<tool>. Its token or login is checked on its first call.", name, name)
	case s.state == "waiting":
		return fmt.Sprintf("○ %s: not registered until %s is filled in ("+addonCLI()+" mcp edit %s).", name, s.detail, name)
	case s.state == "failed":
		return fmt.Sprintf("✗ %s didn't register: %s", name, awsHint(spec, s.detail))
	case s.state == "refused" && s.detail == "unapproved":
		return fmt.Sprintf("✗ %s wasn't registered: its spec changed since you approved it (check it again: "+addonCLI()+" mcp add).", name)
	case s.state == "refused":
		return fmt.Sprintf("✗ %s wasn't registered: its spec's Docker options include %s, which lets a container act as root on this machine.", name, s.detail)
	case s.state == "nospec":
		return fmt.Sprintf("✗ %s: no longer in the catalog.", name)
	case s.state == "off" && s.detail == "tools-changed":
		return fmt.Sprintf("▲ %s: off, its tools changed since you approved it ("+addonCLI()+" addons recheck %s).", name, name)
	case s.state == "off":
		return fmt.Sprintf("○ %s: off; agents don't see its tools ("+addonCLI()+" mcp on %s).", name, name)
	}
	return fmt.Sprintf("✗ %s: not registered yet ("+addonCLI()+" mcp sync).", name)
}

// mcpPending says whether any server would register if synced now: its
// settings changed, or it never registered (one that failed is tried
// again only once its settings change).
func mcpPending(st map[string]syncState) []string {
	var out []string
	for n, s := range st {
		if s.state == "changed" || s.state == "unregistered" {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// switchArgs reads `yardo mcp on|off|restart [server ...]` (args from on|off|restart):
// mcp-sync's args, and the servers to say the state of after (none
// named: all of them).
func switchArgs(args, servers []string) (sync, names []string, err error) {
	for _, n := range args[1:] {
		if !slices.Contains(servers, n) {
			return nil, nil, fmt.Errorf("no MCP server %q: "+addonCLI()+" mcp %s [server ...]; the servers: %s", n, args[0], strings.Join(servers, ", "))
		}
	}
	if len(args) == 1 {
		return args, servers, nil
	}
	return args, args[1:], nil
}

// mcpCmd runs `yardo mcp edit <name>`, `sync`, `status`, `on|off|restart` and `cleanup` (the bare
// `yardo mcp` opens the menu on its MCP servers).
func (o *options) mcpCmd(ctx context.Context, stdout io.Writer, st *answers.Store, args []string) error {
	u, err := o.addonUser(st)
	if err != nil {
		return err
	}
	a, _, err := st.Load(u)
	if err != nil {
		return err
	}
	a.User = u
	show := func(names []string) (map[string]syncState, bool) {
		s, down := o.mcpStatus(ctx, a)
		if down {
			fmt.Fprintln(stdout, "✗ The MCP gateway isn't answering: "+addonCLI()+", then Fix it.")
		}
		src := o.mcpSources(ctx, a, names)
		out := map[string]string{}
		for _, l := range mcpLogins(ctx, a.User, findMCP(ctx, a.User, o.mcpSpecs(ctx))) {
			out[l.name] = l.out
		}
		for _, n := range names {
			v, ok := s[n]
			if cmd := out[n]; cmd != "" && ok && (v.state == "ok" || v.state == "failed") {
				fmt.Fprintf(stdout, "▲ %s: %s\n", n, loginOutSays(cmd, ""))
				continue
			}
			fmt.Fprintln(stdout, mcpSays(n, mcpSpecOf(a.MCPServers, n), v, ok))
			if f, ok := src[n]; ok {
				fmt.Fprintln(stdout, "    from "+f.says())
			}
		}
		return s, down
	}
	switch args[0] {
	case "edit":
		file := len(args) == 3 && args[2] == "--file"
		if len(args) != 2 && !file || !slices.Contains(mcpNames(a.MCPServers), args[1]) {
			return fmt.Errorf("usage: "+addonCLI()+" mcp edit <server> [--file]; the servers: %s", strings.Join(mcpNames(a.MCPServers), ", "))
		}
		k := &asker{a: a, out: stdout}
		var env [][2]string
		var says string
		var ok bool
		if !file {
			spec := mcpSpecOf(a.MCPServers, args[1])
			if env, says, ok, err = k.configure(ctx, o.mcpSpecs(ctx)[spec], spec, args[1]); err != nil {
				return err
			}
		}
		if ok {
			if len(env) > 0 {
				if err := k.setEnv(ctx, args[1], env); err != nil {
					return err
				}
			}
			fmt.Fprintln(stdout, says)
		} else if err := editMCP(ctx, a.User, args[1]); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Registering %s…\n", args[1])
		syncErr := o.mcpSyncNow(ctx, a, io.Discard)
		states, down := show([]string{args[1]})
		return editSyncError(args[1], states, down, syncErr)
	case "sync", "update":
		var err error
		if args[0] == "update" {
			// Each server's image and package resolved to what's newest
			// first, as each yardo run does.
			c := mcpSyncCmd(ctx, o.share(), a, append([]string{"update"}, mcpNames(a.MCPServers)...)...)
			c.Stdout, c.Stderr = stdout, stdout
			err = c.Run()
		} else {
			err = o.mcpSyncNow(ctx, a, stdout)
		}
		show(mcpNames(a.MCPServers))
		if err != nil {
			return errors.New("some MCP servers didn't register (above)")
		}
	case "status":
		if s, _ := o.mcpStatus(ctx, a); s["*"].state == "off" {
			fmt.Fprintln(stdout, "○ All servers are off ("+addonCLI()+" mcp on).")
		}
		show(mcpNames(a.MCPServers))
		if n := len(mcpOrphans(ctx, a.User)); n > 0 {
			fmt.Fprintf(stdout, "▲ %s the gateway lost: "+addonCLI()+" mcp cleanup removes them.\n", orphanCount(n))
		}
	case "cleanup":
		n, err := cleanOrphans(ctx, a.User)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, orphansSay(n))
	case "on", "off", "restart":
		sync, names, err := switchArgs(args, mcpNames(a.MCPServers))
		if err != nil {
			return err
		}
		k := &asker{a: a, share: o.share(), out: stdout}
		if err := k.mcpSyncAs(ctx, sync...); err != nil {
			return err
		}
		show(names)
	default:
		return fmt.Errorf("unknown: yardo mcp %s (yardo mcp, mcp edit <server>, mcp sync, mcp update, mcp status, mcp on|off|restart [server ...], mcp cleanup)", args[0])
	}
	return nil
}

// Sync runs for every configured server. Prefer the edited server's
// verified state when another server caused a nonzero exit.
func editSyncError(name string, states map[string]syncState, down bool, syncErr error) error {
	state := states[name].state
	if !down && (state == "ok" || state == "off") {
		return nil
	}
	if syncErr != nil {
		return fmt.Errorf("%s settings saved, but MCP sync failed: %w", name, syncErr)
	}
	return fmt.Errorf("%s settings saved, but registration was not verified", name)
}
