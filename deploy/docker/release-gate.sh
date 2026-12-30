#!/usr/bin/env bash
# evaluate DIR reads saved REST responses only. verify-github collects them with GET.
set -euo pipefail
unset CDPATH

deny() {
  echo "拒绝发布：$1" >&2
  exit 1
}

[[ ${IMAGE:-} == ghcr.io/tangeai/xiaotai-server ]] || deny '镜像名不匹配'
[[ ${TARGET_SHA:-} =~ ^[0-9a-f]{40}$ ]] || deny '提交 SHA 无效'
[[ ${VERSION:-} =~ ^v[0-9A-Za-z.-]+$ ]] || deny '版本无效'

case ${1:-} in
  evaluate)
    dir=${2:?需要离线数据目录}
    ;;
  verify-github)
    [[ ${GITHUB_REPOSITORY:-} == tangeai/xiaotai-server && -n ${GH_TOKEN:-} ]] || deny '仓库或凭证缺失'
    dir=$(mktemp -d)
    trap 'rm -rf "$dir"' EXIT
    ;;
  *) deny '用法：release-gate.sh evaluate DIR | verify-github' ;;
esac
mode=$1

# A missing file, HTTP error, empty body or multiple documents must fail closed.
response() {
  local file="$dir/$1.json"
  if [[ $mode == verify-github ]]; then
    gh api --method GET "repos/$GITHUB_REPOSITORY/$2" > "$file" || deny "读取 $1 失败"
  fi
  jq -es 'select(length == 1) | .[0] | select(type == "object")' "$file" || deny "$1 数据无效"
}

release=$(response release "releases/tags/$VERSION")
jq -e --arg version "$VERSION" '.draft == false and .tag_name == $version and
  (.published_at | fromdateiso8601 > 0)' <<< "$release" >/dev/null || deny '缺少同版本已发布的 Release'

# target_commitish may be a branch. Follow the actual Git object chain.
ref=$(response ref "git/ref/tags/$VERSION")
jq -e --arg ref "refs/tags/$VERSION" '.ref == $ref' <<< "$ref" >/dev/null || deny '标签引用不匹配'
for depth in {0..5}; do
  sha=$(jq -er '.object.sha | select(type == "string" and length == 40)' <<< "$ref")
  [[ $sha =~ ^[0-9a-f]{40}$ ]] || deny '标签对象 SHA 无效'
  kind=$(jq -er '.object.type | select(. == "commit" or . == "tag")' <<< "$ref")
  if [[ $kind == commit ]]; then
    break
  fi
  [[ $kind == tag && $depth -lt 5 ]] || deny '标签类型无效或超过五层'
  ref=$(response "tag-$sha" "git/tags/$sha")
  jq -e --arg sha "$sha" '.sha == $sha' <<< "$ref" >/dev/null || deny '附注标签对象不匹配'
done
[[ $sha == "$TARGET_SHA" ]] || deny '标签与构建提交不一致'

# A concurrent tag run may be queued or running. Only completed runs decide.
runs=$(response runs "actions/workflows/ci.yaml/runs?head_sha=$TARGET_SHA&per_page=100")
run=$(jq -er --arg sha "$TARGET_SHA" '
  def positive: type == "number" and . > 0 and . == floor;
  select((.workflow_runs | type == "array") and .total_count == (.workflow_runs | length))
  | .workflow_runs
  | select(length == (unique_by(.run_number) | length) and length == (unique_by(.id) | length))
  | select(all(.[]; .head_sha == $sha and .path == ".github/workflows/ci.yaml"
      and (.id | positive) and (.run_number | positive)
      and has("conclusion") and ((.status == "completed" and (.conclusion | type == "string"))
        or ((.status | IN("queued", "in_progress", "waiting", "requested", "pending"))
          and .conclusion == null))))
  | map(select(.status == "completed")) | max_by(.run_number)
  | select(.conclusion == "success") | .id
' <<< "$runs") || deny '同提交 CI 资料不全或最近完成的运行未通过'

jobs=$(response jobs "actions/runs/$run/jobs?per_page=100")
jq -e --argjson run "$run" --arg sha "$TARGET_SHA" '
  def passed($name): [.jobs[] | select(.name == $name)] |
    length == 1 and .[0].status == "completed" and .[0].conclusion == "success";
  (.jobs | type == "array") and .total_count == (.jobs | length)
  and all(.jobs[]; .run_id == $run and .head_sha == $sha)
  and passed("test") and passed("mini-program")
' <<< "$jobs" >/dev/null || deny 'CI 必检任务缺失或未通过'
echo "允许发布 $IMAGE:$VERSION ($TARGET_SHA, CI $run)"
