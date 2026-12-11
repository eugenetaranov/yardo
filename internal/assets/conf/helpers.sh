# shellcheck shell=bash
# yardo shell helpers for git, Kubernetes, Terraform, AWS and TLS: sourced
# from ~/.zshrc and ~/.bashrc. Written by yardo ("Shell helpers"); a re-run
# overwrites this file, so put your own in ~/.config/yardo/local.sh.
# Each helper needs its tool only when it runs; most pick with fzf.

_yardo_confirm() {
  printf '%s [y/N] ' "$1"
  read -r _yardo_ans
  case $_yardo_ans in [yY]*) unset _yardo_ans; return 0 ;; esac
  unset _yardo_ans
  return 1
}

# --- git ---------------------------------------------------------------

# git-make-branch <ticket-URL-or-ID>: asks for a name, checks out
# <KEY>-<name-with-dashes> (DEVOPS-12 + "Fix login" → DEVOPS-12-fix-login),
# as agents name them (the git-branches skill). A project's prefix goes in
# front: git config yardo.branchPrefix tech/ (or --global) → tech/DEVOPS-12-….
git-make-branch() {
  if [ -z "$1" ]; then
    echo "Usage: git-make-branch <ticket-URL-or-ID>"
    return 1
  fi
  local ticket name
  ticket=$(printf '%s\n' "$1" | grep -oE '[A-Z][A-Z0-9]*-[0-9]+' | head -n1)
  [ -n "$ticket" ] || ticket=$1
  printf 'Branch name: '
  read -r name
  [ -n "$name" ] || { echo "Branch name cannot be empty"; return 1; }
  name=$(printf '%s' "$name" | tr '[:upper:]' '[:lower:]' | tr -cs 'a-z0-9' '-' | sed 's/^-*//; s/-*$//')
  git checkout -b "$(git config --get yardo.branchPrefix)$ticket-$name"
}

# The remote's default branch, checked out and pulled.
default_branch_git() {
  local b
  b=$(git rev-parse --abbrev-ref origin/HEAD 2>/dev/null) || {
    echo "origin/HEAD unknown: git remote set-head origin --auto"
    return 1
  }
  git checkout "${b#origin/}" && git pull
}

# Pick one of the 20 most recent local branches (not the default one).
recent_branches() {
  local def b
  def=$(git rev-parse --abbrev-ref origin/HEAD 2>/dev/null)
  def=${def#origin/}
  b=$(git for-each-ref --count=20 --sort=-committerdate \
        --format='%(refname:short)' refs/heads/ | grep -vxF "${def:-}" |
      fzf --prompt='Branch: ' --height=15 --reverse \
          --preview='git log --oneline --color=always -15 {}') || return
  git checkout "$b"
}

# Pick any branch, local or remote; a remote one is checked out tracking.
fzf-git-checkout() {
  git rev-parse HEAD >/dev/null 2>&1 || return
  local b
  b=$(git branch -a --format='%(refname:short)' | grep -v '/HEAD$' |
      fzf --prompt='Checkout: ' --height=40% --reverse) || return
  if git show-ref --verify --quiet "refs/heads/$b"; then
    git checkout "$b"
  else
    git checkout --track "$b"
  fi
}

# --- Kubernetes --------------------------------------------------------

if command -v kubectl >/dev/null 2>&1; then
  alias kev='kubectl get events --sort-by=.metadata.creationTimestamp'
  alias kgn='kubectl get nodes --sort-by=.metadata.creationTimestamp'
  alias kdn='kubectl describe node'
  alias kgpres='kubectl get pods -o custom-columns="NAME:.metadata.name,CPU:.spec.containers[*].resources.requests.cpu,MEMORY:.spec.containers[*].resources.requests.memory"'
fi
command -v stern >/dev/null 2>&1 && alias sternf='stern --only-log-lines --no-follow'

# k8s_config_switch: pick a kubeconfig under ~/.kube (each one's contexts
# beside it) and point this shell at it (KUBECONFIG), then, when it has
# more than one, pick its context (kubectl config use-context, saved in
# that file, as kubectx does).
k8s_config_switch() {
  local now f ctx n
  now=${KUBECONFIG:-$HOME/.kube/config}
  f=$(find ~/.kube -maxdepth 3 -type f -not -path '*/cache/*' -not -path '*/http-cache/*' \
        -size -1024k -exec grep -l '^clusters:' {} + 2>/dev/null |
      sed "s|^$HOME/.kube/||" | sort |
      fzf --prompt='kubeconfig > ' --height=40% --reverse \
          --header="now: ${now#"$HOME"/.kube/} · $(kubectl config current-context 2>/dev/null || echo 'no context')" \
          --preview="kubectl config get-contexts --kubeconfig \"$HOME/.kube/{}\" 2>&1" \
          --preview-window=right,60%) || return
  export KUBECONFIG="$HOME/.kube/$f"
  n=$(kubectl config get-contexts -o name 2>/dev/null | wc -l)
  if [ "$n" -gt 1 ]; then
    ctx=$(kubectl config get-contexts -o name |
          fzf --prompt='context > ' --height=40% --reverse \
              --header="now: $(kubectl config current-context 2>/dev/null || echo none)")
    [ -n "$ctx" ] && kubectl config use-context "$ctx" >/dev/null
  fi
  echo "KUBECONFIG=$KUBECONFIG · context: $(kubectl config current-context 2>/dev/null || echo none)"
}

# keit <pod> [shell]: a shell in the pod (bash, else sh).
keit() {
  [ -n "$1" ] || { echo "Usage: keit <pod> [shell]"; return 1; }
  if [ -n "$2" ]; then
    kubectl exec -ti "$1" -- "$2"
  else
    kubectl exec -ti "$1" -- sh -c 'command -v bash >/dev/null && exec bash || exec sh'
  fi
}

# kgpf <words…>: pods whose line has every word.
kgpf() {
  local out w
  out=$(kubectl get pods)
  for w in "$@"; do
    out=$(printf '%s\n' "$out" | grep -i -- "$w")
  done
  printf '%s\n' "$out"
}

# A throwaway debug pod (removed on exit) in the namespace of a pod you pick.
kdebug() {
  local image="${KDEBUG_IMAGE:-nicolaka/netshoot:latest}" ns
  ns=$(kubectl get pods -A --no-headers \
        -o custom-columns='NS:.metadata.namespace,POD:.metadata.name,NODE:.spec.nodeName,STATUS:.status.phase' |
      fzf --prompt='Pod (picks its namespace) > ' \
          --header="context: $(kubectl config current-context) — image: $image" \
          --height=60% --reverse | awk '{print $1}')
  [ -n "$ns" ] || { echo "No pod selected."; return 1; }
  local pod="kdebug-$(whoami)-$RANDOM"
  echo "Launching $image in namespace '$ns' as pod '$pod' (removed on exit)"
  kubectl run "$pod" --rm -it --restart=Never -n "$ns" --image="$image" -- sh
}

# Each node's AMI (EKS).
kgnami() {
  kubectl get nodes -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{.spec.providerID}{"\n"}{end}' |
    while IFS=$'\t' read -r node pid; do
      printf '%s\t%s\n' "$node" "$(aws ec2 describe-instances --instance-ids "${pid##*/}" \
        --query 'Reservations[0].Instances[0].ImageId' --output text)"
    done
}

k8s_list_running_images() {
  kubectl get pods -A -o custom-columns='NAMESPACE:.metadata.namespace,POD:.metadata.name,IMAGE:.spec.containers[*].image,IMAGE_ID:.status.containerStatuses[*].imageID'
}

# Deployments whose pods restarted, most restarts first.
# k8s_pods_restarted_pods_stats [namespace]
k8s_pods_restarted_pods_stats() {
  local scope=-A
  [ -n "$1" ] && scope="--namespace=$1"
  kubectl get pods "$scope" -o json | jq -r '
      [ .items[]
        | { ns: .metadata.namespace,
            rs: (.metadata.ownerReferences[]? | select(.kind=="ReplicaSet") | .name),
            restarts: ([.status.containerStatuses[]?.restartCount] | add // 0) }
        | select(.rs != null)
        | .deploy = (.rs | sub("-[a-f0-9]+$"; "")) ]
      | group_by(.ns + "/" + .deploy)
      | map({key: (.[0].ns + "/" + .[0].deploy), restarts: ([.[].restarts] | add)})
      | map(select(.restarts > 0))
      | sort_by(-.restarts)
      | .[] | [.key, .restarts] | @tsv' | column -t
}

# k8s_node_terminate <node>…: force-drain and delete each node, then
# terminate its EC2 instance. Asks first.
k8s_node_terminate() {
  [ $# -gt 0 ] || { echo "Usage: k8s_node_terminate <node-name>…"; return 1; }
  _yardo_confirm "Drain, delete and terminate $* in $(kubectl config current-context)?" || return 1
  local node id
  for node in "$@"; do
    echo "== $node"
    kubectl get node "$node" >/dev/null 2>&1 || { echo "not in the cluster, skipped"; continue; }
    kubectl get pods -A --field-selector "spec.nodeName=$node" -o json |
      jq -r '.items[] | select(.metadata.deletionTimestamp != null) | "\(.metadata.namespace) \(.metadata.name)"' |
      while read -r ns pod; do
        kubectl delete pod -n "$ns" "$pod" --grace-period=0 --force
      done
    kubectl drain "$node" --ignore-daemonsets --delete-emptydir-data --force \
      --grace-period=0 --disable-eviction --timeout=30s || echo "drain failed or timed out, going on"
    kubectl patch node "$node" -p '{"metadata":{"finalizers":[]}}' --type=merge >/dev/null 2>&1
    kubectl delete node "$node" --force --grace-period=0
    id=$(aws ec2 describe-instances --filters "Name=private-dns-name,Values=$node" \
          --query 'Reservations[].Instances[].InstanceId' --output text 2>/dev/null)
    if [ -z "$id" ] || [ "$id" = None ]; then
      echo "no EC2 instance (already terminated?)"
      continue
    fi
    aws ec2 terminate-instances --instance-ids "$id" >/dev/null &&
      echo "terminated $id" || echo "failed to terminate $id"
  done
}

# k8s_delete_ns <namespace>: a namespace stuck in Terminating, finalizers
# stripped (Rancher's and Fleet's too) and deletion forced. Asks first.
k8s_delete_ns() {
  local ns=$1 r
  [ -n "$ns" ] || { echo "Usage: k8s_delete_ns <namespace>"; return 1; }
  _yardo_confirm "Strip finalizers and force-delete namespace $ns in $(kubectl config current-context)?" || return 1
  for r in bundledeployments.fleet.cattle.io bundles.fleet.cattle.io \
           clusters.provisioning.cattle.io clusters.management.cattle.io \
           projectroletemplatebindings.management.cattle.io \
           clusterroletemplatebindings.management.cattle.io \
           rolebindings roles secrets configmaps serviceaccounts; do
    kubectl get "$r" -n "$ns" -o name 2>/dev/null |
      xargs -r -I {} kubectl patch {} -n "$ns" -p '{"metadata":{"finalizers":[]}}' --type=merge >/dev/null 2>&1
  done
  kubectl get namespace "$ns" -o json | jq 'del(.metadata.finalizers) | .spec.finalizers = []' |
    kubectl replace --raw "/api/v1/namespaces/$ns/finalize" -f - >/dev/null && echo "finalized $ns"
}

# --- Terraform ---------------------------------------------------------

# tfreset [-u|-f] [workspace]: init again, then a workspace (picked).
# Fast by default: the backend and workspace are reset, but the modules and
# providers already in .terraform and the lock file stay, so nothing is
# downloaded again (providers new to this directory come from the plugin
# cache). -u: the newest versions the constraints allow (init -upgrade,
# the lock file updated). -f: from scratch, as before (.terraform and the
# lock file deleted, every module and provider downloaded again).
tfreset() {
  local ws
  case $1 in
    -u) shift; terraform init -upgrade -reconfigure || return ;;
    -f) shift; rm -rf .terraform .terraform.lock.hcl; terraform init -upgrade || return ;;
    *)
      rm -f .terraform/terraform.tfstate .terraform/environment
      terraform init -reconfigure || return
      ;;
  esac
  if [ -n "$1" ]; then
    ws=$1
  else
    ws=$(terraform workspace list | sed 's/[* ]//g' | grep -v '^$')
    if [ "$(printf '%s\n' "$ws" | wc -l)" -gt 1 ]; then
      ws=$(printf '%s\n' "$ws" | fzf --prompt='Workspace: ') || return
    fi
  fi
  terraform workspace select "$ws"
}

# tfreset <Tab>: the workspaces named by the *.tfvars here
# (dev-us-east-1.tfvars → dev-us-east-1); Tab again cycles through them.
if [ -n "$ZSH_VERSION" ]; then
  _tfreset() {
    local f ws=()
    setopt localoptions nullglob
    for f in *.tfvars; do ws+=("${f%.tfvars}"); done
    _arguments '-u[newest versions the constraints allow]' '-f[from scratch]' "1:workspace:(${ws[*]})"
  }
  (( $+functions[compdef] )) && compdef _tfreset tfreset
elif [ -n "$BASH_VERSION" ]; then
  _tfreset() {
    local f ws=()
    for f in *.tfvars; do [ -e "$f" ] && ws+=("${f%.tfvars}"); done
    COMPREPLY=($(compgen -W "-u -f ${ws[*]}" -- "${COMP_WORDS[COMP_CWORD]}"))
  }
  complete -F _tfreset tfreset
fi

# _tf_here EXT: this directory's *.EXT files, links too (no glob: one
# that matches nothing stops a zsh function).
_tf_here() { find . -maxdepth 1 ! -type d -name "*.$1" | sed 's|^\./||' | sort; }

# -target addresses: what this directory's .tf files declare (resource
# "t" "n" → t.n, module "m" → module.m), and what its state holds, cached
# in .terraform/state-list.<workspace>: state list takes long on a large
# state, so the cached list shows at once and is refreshed behind it.
_tf_decl() {
  [ $# -gt 0 ] || return 0
  sed -nE 's/^[[:space:]]*resource[[:space:]]+"([^"]+)"[[:space:]]+"([^"]+)".*/\1.\2/p
           s/^[[:space:]]*module[[:space:]]+"([^"]+)".*/module.\1/p' "$@" 2>/dev/null
}

_tf_cache() {
  local ws=$TF_WORKSPACE
  [ -n "$ws" ] || ws=$(cat .terraform/environment 2>/dev/null)
  printf '.terraform/state-list.%s' "${ws:-default}"
}

# _tf_refresh CACHE: state list into CACHE, whole or not at all; one
# at a time (a lock left over 30 minutes is a dead one's).
_tf_refresh() {
  find "$1.lock" -maxdepth 0 -mmin +30 -exec rmdir {} \; 2>/dev/null
  mkdir "$1.lock" 2>/dev/null || return 0
  TF_INPUT=0 terraform state list > "$1.tmp" 2>/dev/null && mv "$1.tmp" "$1"
  rm -f "$1.tmp"; rmdir "$1.lock"
}

# _tf_pick [query]: addresses picked with fzf (Tab marks several).
# Ctrl-R reloads the cache, refreshed since. No cache yet: the state's
# addresses stream in, and are cached when they all came.
_tf_pick() {
  local c d picked
  c=$(_tf_cache) d=$(mktemp -d) || return
  _tf_decl $(_tf_here tf) > "$d/decl"
  set -- fzf -m --prompt='Targets: ' --query="$1" --header='Tab: mark · Ctrl-R: reload' \
    --bind "ctrl-r:reload(cat '$d/decl' '$c' 2>/dev/null | awk '!s[\$0]++')"
  if [ ! -d .terraform ]; then
    picked=$("$@" < "$d/decl")
  elif [ -f "$c" ]; then
    picked=$(cat "$d/decl" "$c" | awk '!s[$0]++' | "$@")
    (_tf_refresh "$c" >/dev/null 2>&1 &)
  else
    picked=$({ cat "$d/decl"
               { TF_INPUT=0 terraform state list 2>/dev/null; echo $? > "$d/list"; } |
                 { tee "$c.tmp"; echo $? > "$d/tee"; }
             } | awk '!s[$0]++' | "$@")
    if [ "$(cat "$d/list" "$d/tee" 2>/dev/null)" = "0
0" ]; then mv "$c.tmp" "$c"; else rm -f "$c.tmp"; fi
  fi
  rm -rf "$d"
  [ -n "$picked" ] || return 1
  printf '%s\n' "$picked"
}

# _tf_blocks "FROM-TO ...": the resources and modules (terraform fmt's
# layout: blocks start at column 0) that hold those lines of stdin.
_tf_blocks() {
  awk -v r="$1" '
    /^[a-z]/ { a = ""; n = split($0, f, "\"")
               if ($1 == "resource" && n >= 5) a = f[2] "." f[4]
               else if ($1 == "module" && n >= 3) a = "module." f[2] }
    /^}/ { own[NR] = a; a = ""; next }
    { own[NR] = a }
    END { n = split(r, rs, " ")
          for (i = 1; i <= n; i++) { split(rs[i], x, "-")
            for (l = x[1]; l <= x[2]; l++) if (own[l] != "") print own[l] } }'
}

# _tf_modsrc: "<name> <source>" for each module here with a local source
# (./ or ../).
_tf_modsrc() {
  awk '/^module[[:space:]]+"/ { split($0, f, "\""); m = f[2] }
       m != "" && /^[[:space:]]*source[[:space:]]*=[[:space:]]*"\.\.?\// { split($0, f, "\""); print m, f[2]; m = "" }
       /^}/ { m = "" }' /dev/null $(_tf_here tf)
}

# _tf_links: "<file> <target>" for each .tf here that is a link to a file
# elsewhere in the repository (target: from its top), whose changes git
# records there. All resolved at once (readlink -f): one by one, a
# directory of a hundred links took half a second.
_tf_links() {
  local root
  root=$(git rev-parse --show-toplevel) && root=$(cd "$root" && pwd -P) || return
  set -- $(find . -maxdepth 1 -type l -name '*.tf' | sed 's|^\./||' | sort)
  [ $# -gt 0 ] || return 0
  readlink -f -- "$@" 2>/dev/null | awk -v r="$root/" -v names="$*" '
    BEGIN { split(names, f, " ") }
    index($0, r) == 1 { print f[NR], substr($0, length(r) + 1) }'
}

# _tf_file_changes BASE TIP PATH FILE: the blocks with a changed line in
# PATH (from the repository's top), as they were and as they are (FILE,
# here, when TIP is the working tree).
_tf_file_changes() {
  local o= n= a b c d
  # @@ -old[,count] +new[,count] @@: a count of 0 is a removal (new) or
  # an insertion (old) at that line.
  while read -r a b c d; do
    [ -n "$d" ] || continue
    [ "$b" -gt 0 ] && o="$o $a-$((a + b - 1))"
    [ "$d" -gt 0 ] && n="$n $c-$((c + d - 1))" || n="$n $c-$c"
  done <<EOF
$(git diff -U0 "$1" ${2:+"$2"} -- ":/$3" | sed -nE 's/^@@ -([0-9]+)(,([0-9]+))? \+([0-9]+)(,([0-9]+))? @@.*/\1,\3,\4,\6/p' | awk -F, '{ print $1, ($2 == "" ? 1 : $2), $3, ($4 == "" ? 1 : $4) }')
EOF
  [ -n "$o$n" ] || return 0
  git show "$1:$3" 2>/dev/null | _tf_blocks "$o"
  if [ -n "$2" ]; then git show "$2:$3" 2>/dev/null | _tf_blocks "$n"
  elif [ -f "$4" ]; then _tf_blocks "$n" < "$4"; fi
}

# _tf_refs: the resources and modules here whose blocks name a file on
# stdin (a path from here: config.yaml, templates/user_data.tpl), or a
# local or data source that does (file("${path.module}/config.yaml") in
# locals, local.cfg in a resource). A file none names: said on stderr.
_tf_refs() {
  awk '
    function has(s, t,   i, b, a) {
      while ((i = index(s, t)) > 0) {
        b = substr(s, i - 1, 1); a = substr(s, i + length(t), 1)
        if (b !~ /[A-Za-z0-9_.]/ && a !~ /[A-Za-z0-9_]/) return 1
        s = substr(s, i + length(t))
      }
      return 0
    }
    NR == FNR { if (NF) { tok[$0]; path[$0] }; next }
    /^[a-z]/ { n = split($0, f, "\""); o = ""; k = ""
               if ($1 == "resource" && n >= 5) o = f[2] "." f[4]
               else if ($1 == "module" && n >= 3) o = "module." f[2]
               else if ($1 == "data" && n >= 5) k = "data." f[2] "." f[4]
               else if ($1 == "locals") k = "locals"; lk = "" }
    /^}/ { o = ""; k = ""; next }
    k == "locals" && /^  [A-Za-z_][A-Za-z0-9_-]*[[:space:]]*=/ { split($0, f, /[[:space:]=]+/); lk = "local." f[2] }
    { L++; line[L] = $0
      who[L] = o != "" ? "o" o : k == "locals" ? (lk != "" ? "t" lk : "") : k != "" ? "t" k : ""
      if (k != "locals") lk = "" }
    END {
      do { more = 0
        for (l = 1; l <= L; l++) {
          if (who[l] == "") continue
          for (t in tok) if (has(line[l], t)) {
            used[t]; w = substr(who[l], 2)
            if (who[l] ~ /^o/) { if (!(w in out)) { out[w]; print w } }
            else if (!(w in tok)) nt[w]
          }
        }
        for (w in nt) { tok[w]; more = 1; delete nt[w] }
      } while (more)
      for (p in path) if (!(p in used)) print p ": changed, but no block here names it" > "/dev/stderr"
    }' - /dev/null $(_tf_here tf)
}

# _tf_changed BASE [TIP]: what changed from BASE to TIP (none: the working
# tree, uncommitted and new files included): the blocks with a changed line
# in this directory's .tf files (those linked to a file elsewhere: in it),
# as they were (one removed is destroyed only when targeted) and as they
# are; those that name a changed file here of another kind (yaml, tpl,
# json, …: _tf_refs); and module.<name> for each module whose source has a
# file changed. Only the files git names are read. _tf_git passes the
# links in _tf_lk.
_tf_changed() {
  local base=$1 tip=$2 root pre changed new m src abs other
  root=$(git rev-parse --show-toplevel) && root=$(cd "$root" && pwd -P) && pre=$(git rev-parse --show-prefix) || return
  changed=$(git diff --name-only "$base" ${tip:+"$tip"})
  [ -n "$tip" ] || new=$(git ls-files -o --exclude-standard --full-name -- :/)
  { printf '%s\n' "$changed" | sed 's/^/C /'
    printf '%s\n' "${_tf_lk-$(_tf_links)}" | sed 's/^/L /'
  } | awk -v p="$pre" '
      $1 == "C" { c[$2]; r = substr($2, length(p) + 1)
                  if (index($2, p) == 1 && r !~ /\// && r ~ /\.tf$/) print r, $2; next }
      $1 == "L" && ($3 in c) { print $2, $3 }' |
    while read -r m src; do _tf_file_changes "$base" "$tip" "$src" "$m"; done
  printf '%s\n' "$new" | awk -v p="$pre" 'index($0, p) == 1 { r = substr($0, length(p) + 1); if (r !~ /\// && r ~ /\.tf$/) print r }' |
    while IFS= read -r m; do _tf_decl "$m"; done
  # Other files here, at any depth, but for the .tfvars (all of it changes)
  # and those in a module's source here (that module is targeted below).
  other=$(printf '%s\n' "$changed" "$new" |
    awk -v p="$pre" -v mods="$(_tf_modsrc | awk '$2 ~ /^\.\// { print substr($2, 3) }')" '
      BEGIN { n = split(mods, md, "\n") }
      NF && index($0, p) == 1 { r = substr($0, length(p) + 1)
        if (r ~ /\.(tf|tfvars)$/ || r ~ /(^|\/)\.terraform/ || r ~ /^\.|\/\./) next
        for (i = 1; i <= n; i++) if (md[i] != "" && index(r, md[i] "/") == 1) next
        if (!s[r]++) print r }')
  [ -z "$other" ] || printf '%s\n' "$other" | _tf_refs
  _tf_modsrc | while read -r m src; do
    abs=$(cd "$src" 2>/dev/null && pwd -P) || continue
    case $abs in "$root"/*) ;; *) continue ;; esac
    printf '%s\n' "$changed" "$new" | awk -v p="${abs#"$root"/}/" 'index($0, p) == 1 { f = 1 } END { exit !f }' &&
      echo "module.$m"
  done
}

# _tf_commits: the changes picked (fzf, Tab marks several) from the last
# 10 commits that touched this directory, the files its .tf links point
# to, or its modules' sources, the uncommitted ones first: "<id> <what>"
# ("uncommitted" for those). Only one: that one.
_tf_commits() {
  local l
  set -- . $({ _tf_modsrc | awk '{ print $2 }'; printf '%s\n' "${_tf_lk-$(_tf_links)}" | awk 'NF { print ":/" $2 }'; } | sort -u)
  l=$([ -z "$(git status --porcelain -- "$@")" ] || echo "uncommitted  your changes, not committed yet"
      git log -10 --format='%h  %ad  %<(16,trunc)%an  %s' --date=short -- "$@")
  [ -n "$l" ] || { echo "no commit changed this directory" >&2; return 1; }
  [ "$(printf '%s\n' "$l" | wc -l)" -eq 1 ] ||
    l=$(printf '%s\n' "$l" | fzf -m --prompt='Changes: ' --header='Enter: pick · Tab: mark several' \
          --preview 'git show --stat --format="%h %an, %ad%n%s%n" --date=short {1} -- . 2>/dev/null || git diff HEAD --stat -- .') ||
    return 1
  printf '%s\n' "$l"
}

# _tf_git: on a branch, _tf_changed since it left the default branch
# (origin/HEAD, else main or master), uncommitted included; on the default
# branch, or with nothing here changed on the branch, the changes picked
# (_tf_commits). Says which on stderr.
_tf_git() {
  local def b cur base a p c what _tf_lk
  git rev-parse --git-dir >/dev/null 2>&1 || { echo "not in a git repository" >&2; return 1; }
  _tf_lk=$(_tf_links)
  def=$(git rev-parse -q --verify --abbrev-ref origin/HEAD 2>/dev/null)
  if [ -z "$def" ]; then
    for b in origin/main origin/master main master; do
      git rev-parse -q --verify "$b" >/dev/null && { def=$b; break; }
    done
  fi
  cur=$(git symbolic-ref -q --short HEAD)
  if [ -n "$def" ] && [ "$cur" != "${def#origin/}" ] && base=$(git merge-base "$def" HEAD 2>/dev/null); then
    a=$(_tf_changed "$base" | awk 'NF && !s[$0]++')
    if [ -n "$a" ]; then
      echo "From the changes since $def (uncommitted included)" >&2
      printf '%s\n' "$a"
      return 0
    fi
    echo "Nothing here changed since $def: pick the changes" >&2
  fi
  p=$(_tf_commits) || return
  a=$(printf '%s\n' "$p" | while read -r c what; do
        if [ "$c" = uncommitted ]; then _tf_changed HEAD
        else
          base=$(git rev-parse -q --verify "$c^") || base=$(git hash-object -t tree /dev/null)
          _tf_changed "$base" "$c"
        fi
      done | awk 'NF && !s[$0]++')
  what=$(printf '%s\n' "$p" | sed 's/^uncommitted .*/the uncommitted changes/; s/   */  /g' | paste -sd';' - | sed 's/;/; /g')
  [ -n "$a" ] || { echo "no resource or module changed in $what" >&2; return 1; }
  echo "From $what" >&2
  printf '%s\n' "$a"
}

# tftargets [query] | -f <file.tf ...> | -g: -target=… flags, for any
# command (tft is oh-my-zsh's terraform test): picked (fzf, the query
# typed), everything the files declare, or what git says changed
# (_tf_git).
#   tfa $(tftargets auth service)
unalias tftargets tfat tfpt tfatg tfptg 2>/dev/null
tftargets() {
  local a
  if [ "$1" = -f ]; then
    shift
    a=$(_tf_decl "$@")
    [ -n "$a" ] || { echo "tftargets: no resource or module in $*" >&2; return 1; }
  elif [ "$1" = -g ]; then
    a=$(_tf_git) || return
  else
    a=$(_tf_pick "$*") || return
  fi
  printf '%s\n' "$a" | sed 's/^/-target=/' | paste -sd' ' -
}

# tfat|tfpt <file.tf ...> [args]: apply (plan) everything the files
# declare; tfatg|tfptg [args]: what git says changed (_tf_git). The other
# args go first (-var-file=dev.tfvars); the command it runs goes into
# history, to run again or edit.
_tf_files() {
  local a t sub=$1 git=$2 files=() args=() tg=() list
  shift 2
  for a; do case $a in *.tf) files+=("$a") ;; *) args+=("$a") ;; esac; done
  if [ -n "$git" ]; then
    list=$(_tf_git) || return
  else
    [ ${#files[@]} -gt 0 ] || { echo "Usage: tf${sub%"${sub#?}"}t <file.tf ...> [args]"; return 2; }
    for a in "${files[@]}"; do [ -f "$a" ] || { echo "$a: no such file" >&2; return 1; }; done
    list=$(_tf_decl "${files[@]}")
    [ -n "$list" ] || { echo "no resource or module in ${files[*]}" >&2; return 1; }
  fi
  while IFS= read -r t; do [ -n "$t" ] && tg+=("-target=$t"); done <<EOF
$list
EOF
  t=$(_tf_vars "${args[@]}") || return
  set -- terraform "$sub" ${t:+"$t"} "${args[@]}" "${tg[@]}"
  _tf_history "$@"
  [ -z "$t" ] || echo "$t"
  printf 'Targets:\n'; printf '  %s\n' "${tg[@]#-target=}"
  "$@"
}
tfat() { _tf_files apply "" "$@"; }
tfpt() { _tf_files plan "" "$@"; }
tfatg() { _tf_files apply g "$@"; }
tfptg() { _tf_files plan g "$@"; }

# _tf_vars [args]: -var-file=<the .tfvars here>, when args have none: the
# one there is, or one picked (fzf, the workspace's first: dev.tfvars for
# dev). None with a -var-file given, a plan file to apply (tfa tfplan), or
# no .tfvars; terraform.tfvars and *.auto.tfvars load by themselves.
_tf_vars() {
  local a ws f files=
  for a; do case $a in -var-file|-var-file=*|[!-]*) return 0 ;; esac; done
  files=$(_tf_here tfvars | grep -vx -e terraform.tfvars -e '.*\.auto\.tfvars')
  [ -n "$files" ] || return 0
  if [ "$(printf '%s\n' "$files" | wc -l)" -gt 1 ]; then
    ws=$TF_WORKSPACE
    [ -n "$ws" ] || ws=$(cat .terraform/environment 2>/dev/null)
    ws=${ws:-default}
    files=$({ printf '%s\n' "$files" | grep -x "$ws.tfvars"; printf '%s\n' "$files" | grep -vx "$ws.tfvars"; } |
      fzf --prompt='Var file: ' --header="workspace: $ws") || return 1
  fi
  echo "-var-file=$files"
}

# _tf_history CMD...: CMD into the shell's history, as it would be typed.
_tf_history() {
  local t
  t=$(printf '%q ' "$@")
  if [ -n "$ZSH_VERSION" ]; then print -rs -- "${t% }"; else history -s -- "${t% }"; fi
}

# tfa, tfp, tfd: terraform apply, plan, destroy (oh-my-zsh's aliases, as
# functions), with the .tfvars here when no -var-file is given (_tf_vars);
# what ran, with it, goes into history.
_tf_run() {
  local sub=$1 vf
  shift
  vf=$(_tf_vars "$@") || return
  set -- terraform "$sub" ${vf:+"$vf"} "$@"
  [ -z "$vf" ] || { echo "$vf" >&2; _tf_history "$@"; }
  "$@"
}
unalias tfa tfp tfd 2>/dev/null
tfa() { _tf_run apply "$@"; }
tfp() { _tf_run plan "$@"; }
tfd() { _tf_run destroy "$@"; }

# zsh: Tab completes tfa, tfp, tfd, tfat, tfpt, tfatg and tfptg as the
# terraform command they run (-var-file=, -target=, …), as it did when
# they were oh-my-zsh's aliases.
if [ -n "$ZSH_VERSION" ]; then
  _tf_comp() {
    local sub
    case $words[1] in
      tfa|tfat|tfatg) sub=apply ;;
      tfp|tfpt|tfptg) sub=plan ;;
      *) sub=destroy ;;
    esac
    words=(terraform $sub "${(@)words[2,-1]}")
    (( CURRENT++ ))
    _normal
  }
  (( $+functions[compdef] )) && compdef _tf_comp tfa tfp tfd tfat tfpt tfatg tfptg
fi

# zsh: Tab on a -target word of a Terraform command line (tfa -target,
# terraform plan -target=auth) picks addresses with fzf, the word after
# -target= the query; the word becomes -target=… for each. Tab anywhere
# else does what it did.
if [ -n "$ZSH_VERSION" ] && [[ -o interactive ]]; then
  _tf_target() {
    local w=${LBUFFER##* } q picked a out=
    case "$w:${${(z)BUFFER}[1]}" in
      -target:terraform|-target:tofu|-target:tf*|-target=*:terraform|-target=*:tofu|-target=*:tf*) ;;
      *) zle "$_tf_tab"; return ;;
    esac
    q=${w#-target}; q=${q#=}
    picked=$(_tf_pick "$q")
    zle reset-prompt
    [ -n "$picked" ] || return 0
    while IFS= read -r a; do out+="-target=${(q)a} "; done <<< "$picked"
    LBUFFER=${LBUFFER%"$w"}$out
  }
  a=$(bindkey '^I'); a=${a##* }
  [ "$a" = _tf_target ] || _tf_tab=${a:-expand-or-complete}
  unset a
  zle -N _tf_target
  bindkey '^I' _tf_target
fi

alias tf-format='terraform fmt -recursive'

# tflint with the terraform ruleset's style rules only.
tfl() {
  tflint \
    --only=terraform_deprecated_interpolation \
    --only=terraform_deprecated_index \
    --only=terraform_comment_syntax \
    --only=terraform_documented_outputs \
    --only=terraform_documented_variables \
    --only=terraform_typed_variables \
    --only=terraform_naming_convention \
    --only=terraform_required_version \
    --only=terraform_required_providers \
    --only=terraform_workspace_remote \
    --only=terraform_unused_declarations "$@"
}

# --- AWS ---------------------------------------------------------------

aws-list-rds() {
  aws rds describe-db-clusters --query 'DBClusters[*].[DBClusterIdentifier,Endpoint]' --output text |
    column -t | fzf --prompt='RDS > '
}

# Pick an EC2 instance: prints its id, name and addresses.
aws-ec2-list() {
  aws ec2 describe-instances --output text \
    --query 'Reservations[].Instances[].[InstanceId, Tags[?Key==`Name`].Value | [0], State.Name, PrivateIpAddress, PublicIpAddress]' |
    column -t | fzf --header='id  name  state  private  public' --prompt='Instance: '
}

# ec2ctl <start|stop|status|restart> <instance-id>; restart is a stop and
# a start (a new host), waiting for each.
ec2ctl() {
  local action=$1 id=$2
  if [ -z "$action" ] || [ -z "$id" ]; then
    echo "Usage: ec2ctl <start|stop|status|restart> <instance-id>"
    return 1
  fi
  case $action in
    start) aws --no-cli-pager ec2 start-instances --instance-ids "$id" >/dev/null ;;
    stop) aws --no-cli-pager ec2 stop-instances --instance-ids "$id" >/dev/null ;;
    status)
      aws ec2 describe-instances --instance-ids "$id" \
        --query 'Reservations[].Instances[].State.Name' --output text ;;
    restart|reboot)
      echo "Stopping…"
      aws --no-cli-pager ec2 stop-instances --instance-ids "$id" >/dev/null &&
        aws ec2 wait instance-stopped --instance-ids "$id" || return
      echo "Starting…"
      aws --no-cli-pager ec2 start-instances --instance-ids "$id" >/dev/null &&
        aws ec2 wait instance-running --instance-ids "$id" && echo "Running." ;;
    *)
      echo "Usage: ec2ctl <start|stop|status|restart> <instance-id>"
      return 1 ;;
  esac
}

# --- TLS ---------------------------------------------------------------

# openssl_info_text <cert.pem>: the certificate, decoded.
openssl_info_text() { openssl x509 -text -noout -in "$1"; }

# openssl_connect <host> [port]: the chain the server sends (SNI on).
openssl_connect() {
  openssl s_client -showcerts -servername "$1" -connect "$1:${2:-443}" </dev/null
}
