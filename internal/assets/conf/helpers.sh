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

# -target addresses: what this directory's .tf files declare (resource
# "t" "n" → t.n, module "m" → module.m), and what its state holds, cached
# in .terraform/state-list.<workspace>: state list takes long on a large
# state, so the cached list shows at once and is refreshed behind it.
_tf_decl() {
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
  _tf_decl ./*.tf > "$d/decl"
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

# tft [query] | tft -f <file.tf ...>: -target=… flags, for any command:
# picked (fzf, the query typed), or everything the files declare.
#   tfa $(tft auth service)
tft() {
  local a
  if [ "$1" = -f ]; then
    shift
    a=$(_tf_decl "$@")
    [ -n "$a" ] || { echo "tft: no resource or module in $*" >&2; return 1; }
  else
    a=$(_tf_pick "$*") || return
  fi
  printf '%s\n' "$a" | sed 's/^/-target=/' | paste -sd' ' -
}

# tfat|tfpt <file.tf ...> [args]: apply (plan) everything the files declare,
# the other args first (-var-file=dev.tfvars). The command it runs goes
# into history, to run again or edit.
_tf_files() {
  local a t sub=$1 files=() args=() tg=()
  shift
  for a; do case $a in *.tf) files+=("$a") ;; *) args+=("$a") ;; esac; done
  [ ${#files[@]} -gt 0 ] || { echo "Usage: tf${sub%"${sub#?}"}t <file.tf ...> [args]"; return 2; }
  for a in "${files[@]}"; do [ -f "$a" ] || { echo "$a: no such file" >&2; return 1; }; done
  while IFS= read -r t; do [ -n "$t" ] && tg+=("-target=$t"); done <<EOF
$(_tf_decl "${files[@]}")
EOF
  [ ${#tg[@]} -gt 0 ] || { echo "no resource or module in ${files[*]}" >&2; return 1; }
  set -- terraform "$sub" "${args[@]}" "${tg[@]}"
  t=$(printf '%q ' "$@")
  if [ -n "$ZSH_VERSION" ]; then print -rs -- "${t% }"; else history -s -- "${t% }"; fi
  printf 'Targets:\n'; printf '  %s\n' "${tg[@]#-target=}"
  "$@"
}
tfat() { _tf_files apply "$@"; }
tfpt() { _tf_files plan "$@"; }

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
