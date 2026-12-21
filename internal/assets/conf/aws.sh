# yardo: AWS profiles and SSO logins, installed with the AWS tools item.
# Sourced from ~/.zshrc and ~/.bashrc. `yardo aws` does the work, as you
# (yardo aws --help); these put it in your shell. oh-my-zsh's aws_profiles
# (which lists them, and which asp and its completion use) is left alone.

# aws-profile: your profiles, to switch this shell to one (enter), add (n),
# edit (e), delete (d), log in (l) or see who it is (w). aws-profile NAME
# switches straight to NAME; aws-profile add|edit|rm … change them.
aws-profile() {
  case "${1:-}" in
    add|edit|manage|disable|enable|rm|delete|remove|-h|--help|help)
      command yardo aws profile "$@"
      return
      ;;
  esac
  local f p
  f=$(mktemp) || return
  if [ "$#" -gt 0 ]; then set -- use "$@"; fi
  command yardo aws profile "$@" --out "$f" || { rm -f "$f"; return 1; }
  p=$(cat "$f")
  rm -f "$f"
  [ -n "$p" ] || return 0
  if type asp >/dev/null 2>&1; then
    asp "$p" || return
  else
    export AWS_PROFILE="$p" AWS_DEFAULT_PROFILE="$p"
  fi
  echo "AWS_PROFILE=$AWS_PROFILE"
}

# aws-sso: log in to an SSO login (aws-sso login [LOGIN]: a link to open
# on your laptop), and when each runs out (aws-sso status).
aws-sso() { command yardo aws sso "$@"; }

# aws-whoami: who this shell's profile (or NAME) signs in as.
aws-whoami() { command yardo aws whoami "$@"; }

# The name before these: it works one release more.
aws_profile() { aws-profile "$@"; }

# _yardo_aws_profiles: the profile names, read here (no yardo run).
_yardo_aws_profiles() {
  cat ~/.aws/config ~/.aws/credentials 2>/dev/null |
    sed -n 's/^\[\(profile \)\{0,1\}\([^]]*\)\].*/\2/p' | grep -v '^sso-session ' | sort -u
}

# _yardo_aws_logins: the SSO logins' names.
_yardo_aws_logins() {
  sed -n 's/^\[sso-session  *\([^]]*\)\].*/\1/p' ~/.aws/config 2>/dev/null
}

if [ -n "${ZSH_VERSION:-}" ]; then
  _yardo_aws_profile() {
    local -a subs profiles
    subs=(add:'add a profile' manage:'manage a profile' edit:'change a profile' disable:'disable a local profile' enable:'restore a disabled profile' rm:'delete a profile')
    profiles=(${(f)"$(_yardo_aws_profiles)"})
    case $CURRENT in
      2) _describe 'command' subs; compadd -a profiles ;;
      3) case $words[2] in
           add) compadd sso keys role ;;
           edit|manage|disable|rm) compadd -a profiles ;;
         esac ;;
      4) [[ $words[2] == edit ]] && compadd region output name ;;
    esac
  }
  _yardo_aws_sso() {
    case $CURRENT in
      2) compadd login status ;;
      3) [[ $words[2] == login ]] && compadd ${(f)"$(_yardo_aws_logins)"} ${(f)"$(_yardo_aws_profiles)"} ;;
    esac
  }
  _yardo_aws_whoami() { compadd ${(f)"$(_yardo_aws_profiles)"}; }
  if (( $+functions[compdef] )); then
    compdef _yardo_aws_profile aws-profile
    compdef _yardo_aws_sso aws-sso
    compdef _yardo_aws_whoami aws-whoami
  fi
  # Each new interactive shell: one line when an SSO login runs out
  # within the hour, or has (read from the CLI's cache; no network).
  [[ -o interactive ]] && (( $+commands[yardo] )) && yardo aws sso warn 2>/dev/null
elif [ -n "${BASH_VERSION:-}" ]; then
  _yardo_aws_profile() {
    local cur=${COMP_WORDS[COMP_CWORD]}
    case $COMP_CWORD in
      1) COMPREPLY=($(compgen -W "add manage edit disable enable rm $(_yardo_aws_profiles)" -- "$cur")) ;;
      2) case ${COMP_WORDS[1]} in
           add) COMPREPLY=($(compgen -W "sso keys role" -- "$cur")) ;;
           edit|manage|disable|rm) COMPREPLY=($(compgen -W "$(_yardo_aws_profiles)" -- "$cur")) ;;
         esac ;;
      3) [ "${COMP_WORDS[1]}" = edit ] && COMPREPLY=($(compgen -W "region output name" -- "$cur")) ;;
    esac
  }
  _yardo_aws_sso() {
    local cur=${COMP_WORDS[COMP_CWORD]}
    case $COMP_CWORD in
      1) COMPREPLY=($(compgen -W "login status" -- "$cur")) ;;
      2) [ "${COMP_WORDS[1]}" = login ] && COMPREPLY=($(compgen -W "$(_yardo_aws_logins) $(_yardo_aws_profiles)" -- "$cur")) ;;
    esac
  }
  _yardo_aws_whoami() { COMPREPLY=($(compgen -W "$(_yardo_aws_profiles)" -- "${COMP_WORDS[COMP_CWORD]}")); }
  complete -F _yardo_aws_profile aws-profile
  complete -F _yardo_aws_sso aws-sso
  complete -F _yardo_aws_whoami aws-whoami
  case $- in *i*) command -v yardo >/dev/null 2>&1 && yardo aws sso warn 2>/dev/null ;; esac
fi
