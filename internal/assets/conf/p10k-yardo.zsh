# Powerlevel10k config written by yardo ("Powerlevel10k zsh prompt"):
# p10k's lean preset, then a one-line style with the OS icon, the time and
# Nerd Font icons, in this machine's accent colour. yardo rewrites this
# file while its first line is this one (when you change the accent); run
# `p10k configure` to make your own, which replaces it, and yardo leaves
# yours alone.

source ~/.oh-my-zsh/custom/themes/powerlevel10k/config/p10k-lean.zsh

() {
  emulate -L zsh
  typeset -g POWERLEVEL9K_LEFT_PROMPT_ELEMENTS=(os_icon dir vcs prompt_char)
  # Lean's right side on the same line, plus the time.
  typeset -g POWERLEVEL9K_RIGHT_PROMPT_ELEMENTS=(${POWERLEVEL9K_RIGHT_PROMPT_ELEMENTS:#newline} time)
  # The AWS profile's SSO login, when it runs out soon or has, after aws.
  local i=${POWERLEVEL9K_RIGHT_PROMPT_ELEMENTS[(Ie)aws]}
  (( i )) && POWERLEVEL9K_RIGHT_PROMPT_ELEMENTS[i+1,0]=(aws_sso)
  typeset -g POWERLEVEL9K_MODE=nerdfont-v3
  typeset -g POWERLEVEL9K_PROMPT_ADD_NEWLINE=false
  typeset -g POWERLEVEL9K_RULER_FOREGROUND=242
  typeset -g POWERLEVEL9K_MULTILINE_FIRST_PROMPT_GAP_FOREGROUND=242
  typeset -g POWERLEVEL9K_VCS_BRANCH_ICON='\uF126 '
  unset POWERLEVEL9K_BATTERY_STAGES # an array in the preset, a string here
  typeset -g POWERLEVEL9K_BATTERY_STAGES='\UF008E\UF007A\UF007B\UF007C\UF007D\UF007E\UF007F\UF0080\UF0081\UF0082\UF0079'
  typeset -g POWERLEVEL9K_TRANSIENT_PROMPT=always
  typeset -g POWERLEVEL9K_INSTANT_PROMPT=quiet
  # The accent colour: the OS icon, the directory, the prompt character.
  typeset -g POWERLEVEL9K_OS_ICON_FOREGROUND='{{ .accent }}'
  typeset -g POWERLEVEL9K_DIR_FOREGROUND='{{ .accent }}'
  typeset -g POWERLEVEL9K_DIR_ANCHOR_FOREGROUND='{{ .accent }}'
  typeset -g POWERLEVEL9K_PROMPT_CHAR_OK_{VIINS,VICMD,VIVIS,VIOWR}_FOREGROUND='{{ .accent }}'
}

# aws_sso: the shell's AWS profile's SSO login, when it runs out within
# the hour or has (yardo reads the AWS CLI's cache; no network).
prompt_aws_sso() {
  [[ -n $AWS_PROFILE ]] && (( $+commands[yardo] )) || return
  local s
  s=$(yardo aws sso warn --prompt --profile "$AWS_PROFILE" 2>/dev/null)
  [[ -n $s ]] && p10k segment -f yellow -t "$s"
}

# The preset points `p10k configure` at itself; point it back here.
typeset -g POWERLEVEL9K_CONFIG_FILE=${${(%):-%x}:a}

(( ! $+functions[p10k] )) || p10k reload
