#!/usr/bin/env bash
# Read the workflow's length limit and Bash ERE as data, never as commands.
set -euo pipefail
unset CDPATH
cd "$(dirname "$0")/../.."
rule=$(sed -n 's/^ *\[\[ ${#VERSION} -le \([0-9][0-9]*\) && "$VERSION" =~ \(.*\) \]\] || exit 1$/\1 \2/p' .github/workflows/docker-publish.yml)
[[ -n "$rule" && "$rule" != *$'\n'* ]] || { echo '发布版本校验规则应恰好匹配一次' >&2; exit 1; }
limit=${rule%% *}
pattern=${rule#* }
valid_version() {
  [[ ${#1} -le "$limit" && "$1" =~ $pattern ]]
}
printf -v boundary 'v1.2.3-%0121d' 1
for version in v1.2.3 v1.2.3-rc.1 "$boundary"; do
  valid_version "$version" && [[ "${BASH_REMATCH[1]}" == v1.2 ]] || exit 1
done
for version in latest 1.2.3 v1.2 v1.2.3- v1.2.3/other "${boundary}0"; do
  if valid_version "$version"; then
    echo "错误接受版本 $version" >&2
    exit 1
  fi
done
echo '发布版本格式和长度样例通过'
