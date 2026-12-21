package main

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

// usage is yardo --help: every command, and the flags that matter.
const usage = `yardo sets up this Linux machine (Ubuntu or Debian) for you and your
coding agents: answer a few choices, and it installs and configures them
with a base of everything else a dev machine needs.

Usage:
  sudo yardo                   the home: how the machine is, what needs doing,
                               Choices, Tools, MCP servers, Settings (the
                               choices on a first run)
  sudo yardo --yes             re-apply everything chosen so far, no questions
  yardo --dry-run              ask, then show what would happen; change nothing
  sudo yardo --profile FILE|URL [--yes]
                               apply a profile (repeatable; later ones win)

Commands:
  status [--json] [--updates]  what's installed, down, partial or waiting for a value
  history [item]               past setups and removals, newest first
  diff                         live changes since each item's last successful setup
  remove ITEM… [--dry-run] [--yes]
                               uninstall tools (say what goes and stays, then ask)
  mcp [edit NAME | sync | update | status | on|off [NAME…]]
                               the MCP servers: the screen; edit one's settings (then
                               it registers); register what changed; move each to
                               its newest image and package (each run does too);
                               how each is; turn servers on or off (none named: all)
  skills [on|off [SKILL…]]     the agent skills and whether each is on; turn some off
                               or on (none named: all of them); off moves a skill
                               out of every agent's reach, on puts it back
  skills add SOURCE… [--yes]   add skills from GitHub (owner/repo[/path][@ref]): each
                               is held, checked and shown before you install it
  skills check|delete SKILL    check a skill yardo didn't install; delete one
  skills restore SKILL         put a checked skill's approved files back
  mcp aws [PROFILE…]           an AWS server for each AWS profile (aws-<profile>),
                               each signing in with its own (a list when none named)
  mcp add [IMAGE|URL|SPEC] [--name N] [--yes]
                               add an MCP server from elsewhere, checked the same way;
                               an image built here is used by its ID (none named:
                               pick one of the images here)
  addons                       what's held for a decision and what was approved
  addons review NAME [--plain] [--notes]
                               its review: on a terminal the Review screen, else
                               printed (exit 2 needs your OK, 3 can't be installed)
  addons install NAME [--ok NAME]
                               install it; --ok, its name, OKs what it says to look at
  addons decline NAME          its held files go
  addons fix NAME FIX          change yardo's held copy (a fix its review names)
  addons rescan NAME [--careful]
                               every check again; --careful, with the larger model
  addons outdated              add-ons from elsewhere with a newer version
  addons update [NAME…] [--yes]
                               check each update like an install, then ask
  addons recheck SERVER [--yes]
                               check a remote server's tools that changed
  export [--name N] [--lock] [FILE]
                               write the saved choices as a profile
  connect                      how to reach this machine from a laptop
  aws profile|sso|whoami …     your AWS profiles and SSO logins, as you (no sudo);
                               the shell's aws-profile, aws-sso and aws-whoami
  git [list|add|edit|key|rm|test] [ACCOUNT] [--yes]
                               your git accounts (GitHub, GitLab, Bitbucket, your
                               own hosts): SSH keys, commit name and email, a test
  inbox serve --dir D --listen A [--keep DAYS]
                               the Inbox's upload server (yardo-inbox@you runs it);
                               files older than DAYS (7) go, checked daily
  gitkey [PROVIDER] [--host H] set up the SSH key for git sent on stdin
  version [up [--check]]       the version; upgrade to the latest release
  forget                       remove the keys, logins and secrets yardo set up

Flags:
  -y, --yes          no questions: re-apply the saved choices (or the profiles')
  -n, --dry-run      show what would happen; change nothing
      --verify       check that the saved items are installed; exit 1 if not
      --list         list the catalog's items (id, tab, label), for profiles
      --profile SRC  apply a profile: a file or an https URL (repeatable)
      --user NAME    the account to set up, created if missing
      --ui board     open on Tools (the tabbed checklist) instead of the home
      --state DIR    state directory (default /var/lib/yardo)
      --log FILE     log of every command and its output (default /var/log/yardo.log)
      --version      print the version

Examples:
  sudo yardo export --name team > team.toml
  sudo yardo --profile team.toml --yes --user ubuntu
  ssh me@vm 'sudo yardo gitkey bitbucket' < ~/.ssh/deploy_key

yardo remembers what you picked in its private database, and
~/yardo.txt lists how each tool was installed and how to manage it.
More: https://github.com/eugenetaranov/yardo
`

// subUsage is each command's --help.
var subUsage = map[string]string{
	"diff": `Usage: sudo yardo [--user NAME] diff

Compare live checks and installed versions with the last successful setup.
Exit zero even with differences, nonzero on command errors.`,
	"history": `Usage: sudo yardo [--user NAME] history [item]

List setup and removal results, newest first. An item ID filters the list.`,
	"status": `Usage: sudo yardo status [--json] [--updates]

Checks every item you picked, changing nothing: down, partial, missing,
drifted, values to fill in, then ok. Without sudo it shows the last
check's copy (~/.cache/yardo/status.json).

  --json     print JSON (schema 1) for scripts
  --updates  also check for newer versions (apt and mise; slow)
`,
	"remove": `Usage: sudo yardo remove ITEM… [--dry-run] [--yes]

Uninstalls the tools, by name or id (aws, netbird; yardo --list lists
them), and an extra mise tool by its name, with the installed tools that
need them. For each it says what its removal does, what stays and why
(used by another tool, edited by hand), and what goes with it; then asks.
Your own data (~/.aws, ~/.ssh, …) stays. On Tools, untick it (space) and
press a, or press d.

  --dry-run  say what it would do, with everything that goes; change nothing
  --yes      don't ask

Exits 2, uninstalling nothing, when a tool isn't installed or yardo can't
uninstall it (it says why); 1 when an uninstall failed (the others run).
`,
	"export": `Usage: sudo yardo export [--name NAME] [--lock] [FILE]

Writes the saved choices as a profile (TOML; never secrets), to FILE or
stdout. Apply it elsewhere with: sudo yardo --profile FILE --yes

  --name NAME  name the profile: applying a changed one then drops the
               picks it no longer lists (an unnamed profile only adds)
  --lock       add a [lock] table with the installed mise and apt versions
`,
	"aws": `Usage: yardo aws [COMMAND] (no sudo: your own ~/.aws)

Run yardo aws to manage profiles. Enter opens actions for the selected profile.

In the shell: aws-profile, aws-sso and aws-whoami run these. Given too
little, a command asks for the rest (a list: up/down, / filters); without
a terminal it says what's missing.

  profile                    list profiles. Enter selects one for aws-profile
                             n new, e edit, d delete, l login, w identity, x on/off
  profile use NAME           print NAME (aws-profile NAME switches your shell)
  profile manage NAME        open actions for one profile
  profile login NAME         log in using this profile's SSO session
  profile identity NAME      check the account and role
  profile disable NAME [--yes]
  profile enable NAME [--yes]
                             comment out or restore the local AWS profile and
                             credentials. Existing sessions remain active.
                             Use -- before names that start with a dash.
  profile add [sso|keys|role] [NAME]
                             add a profile: SSO (accounts and roles a login can
                             see, one profile each, <account>-<role>), an IAM
                             user's keys, or a role assumed from another profile;
                             a name that's taken is never overwritten
  profile edit NAME [region|output|name] [VALUE]
  profile rm NAME [--yes]    change or delete a profile; ~/.aws's files are first
                             copied beside them (.bak-<time>)
  sso login [LOGIN|PROFILE]  log in (a device code: open the link it prints in
                             your browser, on your laptop)
  sso status                 each SSO login, its profiles, and when it runs out
  sso warn                   one line when a login runs out within the hour or has
  whoami [NAME]              who NAME (else this shell's profile) signs in as
`,
	"connect": `Usage: sudo yardo connect [--script]

Prints how to reach this machine from a laptop: Docker over SSH, the MCP
gateway's URL and token, or an SSH tunnel to it. In sudo yardo, Local
settings has the same lines (c copies them), and Network starts, stops,
sets up and removes the machine's networks.

  --script  print a shell script for the laptop that adds the ssh Host
            block, the Docker context and (with claude there) the MCP
            gateway, each once. It holds no token: it reads it over ssh.
            On the laptop:
              ssh me@vm sudo yardo connect --script > yardo-vm.sh
              sh yardo-vm.sh
`,
	"gitkey": `Usage: ssh me@vm 'sudo yardo gitkey [github|gitlab|bitbucket] [--host HOST] [--replace]' < KEYFILE

Sets up the SSH private key on stdin for git. GitHub's, GitLab's and
Bitbucket's goes to ~/.ssh/identities/<provider>; another host's to
~/.ssh/yardo_git_key. ~/.ssh/config.d/yardo-git points the host at it.

  PROVIDER     github (the default), gitlab or bitbucket
  --host HOST  github.com, bitbucket.org, your GitLab or another
               (repeatable)
  --replace    a key in ~/.ssh/identities is never replaced unless asked:
               this moves it aside (<provider>.old-<date>) first
`,
	"git": `Usage: sudo yardo git [list|add|edit|key|rm|test] [ACCOUNT] [--yes]

Your git accounts, as the menu's Git tab has them: GitHub, GitLab
(gitlab.com or yours), Bitbucket, and hosts of your own (Custom: host,
port, SSH user), one account each. ACCOUNT is github, gitlab, bitbucket
or a custom host's name; left out, a list asks which.

  list (default)  each account: its host, key (type, fingerprint), the
                  commit name and email it uses, and its last test
  add             a new account: its key (made, one of yours, pasted, or
                  none: a forwarded agent), its commit name and email
                  (another account's, the global ones, or typed); shows
                  the public key and where to add it, then tests it
  edit            its commit name and email; GitLab's host; a custom
                  host's address
  key             a new key (one yardo made is moved aside, not deleted)
  rm              delete it: its SSH settings and commit identity; its
                  key stays unless you say so (moved aside, not deleted);
                  --yes asks nothing and keeps the key
  test            ssh -T to each (or ACCOUNT): exit 1 unless all sign in

Each account's commit name and email apply to repositories whose remote
is on its host (git 2.36 or newer), over the global ones.
`,
	"version": `Usage: yardo version [up [--check] [--yes] [--version vX.Y.Z]]

Prints the version. "up" (or "update", "upgrade") upgrades to the latest
release, checked against its checksums.txt (as root; a Homebrew install
upgrades through brew).

  --check    only say whether a newer release is out
  --yes      upgrade without asking
  --version  install this release instead of the latest
`,
}

// wantsHelp says whether args ask for yardo's help (forget's is the
// bash part's).
func wantsHelp(args []string) bool {
	if len(args) > 0 && args[0] == "help" {
		return true
	}
	for _, a := range args {
		switch a {
		case "--", "forget":
			return false
		case "-h", "--help", "-help":
			return true
		}
	}
	return false
}

// printHelp writes the help for the command in args, or yardo's own.
func printHelp(w io.Writer, args []string) {
	for _, a := range args {
		if u, ok := subUsage[a]; ok {
			fmt.Fprint(w, forSystem(u))
			return
		}
		if !slices.Contains([]string{"-h", "--help", "-help", "help"}, a) && a != "" && a[0] != '-' {
			break // an argument we don't know: yardo's own help
		}
	}
	fmt.Fprint(w, forSystem(usage))
}

// forSystem is help text as it is on this system: on a Mac, yardo runs as
// the user (no sudo) and keeps its state and log in the home.
func forSystem(s string) string {
	if goos != "darwin" {
		return s
	}
	// A usage line's command loses "sudo ": its gap to the column keeps
	// the width.
	s = sudoColumn.ReplaceAllString(s, "${1}yardo$2$3     ")
	return strings.NewReplacer("this Linux machine (Ubuntu or Debian)", "this Mac",
		"sudo yardo", "yardo", "(default /var/lib/yardo)", "(default "+defaultState+")",
		"(default /var/log/yardo.log)", "(default "+defaultLog+")").Replace(s)
}

var sudoColumn = regexp.MustCompile(`(?m)^( +)sudo yardo([^\n]*?\S)?( {2,})`)
