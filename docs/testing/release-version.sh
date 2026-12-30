#!/usr/bin/env bash
# Exercise the workflow's Bash ERE as data. Never execute workflow commands.
set -euo pipefail
cd "$(dirname "$0")/../.."
pattern=$(sed -n 's/.*"$VERSION" =~ \(.*\) \]\] || exit 1$/\1/p' .github/workflows/docker-publish.yml)
[[ -n "$pattern" ]] || { echo '无法定位版本校验表达式' >&2; exit 1; }
for version in v1.2.3 v1.2.3-rc.1; do
  [[ "$version" =~ $pattern && "${BASH_REMATCH[1]}" == v1.2 ]] || exit 1
done
for version in latest 1.2.3 v1.2 v1.2.3- v1.2.3/other; do
  if [[ "$version" =~ $pattern ]]; then
    echo "错误接受版本 $version" >&2
    exit 1
  fi
done
echo '发布版本格式样例通过'
