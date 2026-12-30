#!/usr/bin/env bash
# TC-SRV-REL-002: workflow wiring and offline GitHub REST fixtures.
set -euo pipefail
unset CDPATH
cd "$(dirname "$0")/../.."

ruby -ryaml <<'RUBY'
workflow = YAML.safe_load(File.read('.github/workflows/docker-publish.yml'))
events = workflow['on'] || workflow.fetch(true) # YAML 1.1 parses "on" as true
abort '发布触发条件错误' unless events.keys.sort == %w[release workflow_dispatch] &&
  events.dig('release', 'types') == ['published'] &&
  events.dig('workflow_dispatch', 'inputs', 'push', 'default') == false
abort '镜像名错误' unless workflow.dig('env', 'IMAGE') == 'ghcr.io/tangeai/xiaotai-server'
release = workflow.fetch('jobs').fetch('release')
abort 'CI 读取权限缺失' unless release.dig('permissions', 'actions') == 'read'
abort '推送条件错误' unless release.dig('env', 'SHOULD_PUSH') == "${{ github.event_name == 'release' || inputs.push }}"
steps = release.fetch('steps')
gate = steps.index { |s| s['run'] == 'deploy/docker/release-gate.sh verify-github' }
login = steps.index { |s| s['uses'].to_s.start_with?('docker/login-action@') }
build = steps.index { |s| s['uses'].to_s.start_with?('docker/build-push-action@') }
abort '门禁须先于登录和推送' unless gate && login && build && gate < login && login < build
condition = "env.SHOULD_PUSH == 'true'"
abort '门禁和推送条件不一致' unless steps[gate]['if'] == condition &&
  !steps[gate]['continue-on-error'] && steps[login]['if'] == condition &&
  steps[build].dig('with', 'push') == "${{ env.SHOULD_PUSH == 'true' }}" &&
  steps[build].dig('with', 'tags') == '${{ steps.meta.outputs.tags }}' &&
  steps.any? { |s| s['id'] == 'meta' && s.dig('with', 'images') == '${{ env.IMAGE }}' }
RUBY

dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
export VERSION=v1.2.3 IMAGE=ghcr.io/tangeai/xiaotai-server
export TARGET_SHA=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
other=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
gate=deploy/docker/release-gate.sh
reject() {
  if "$gate" evaluate "$dir" >"$dir/result" 2>&1; then
    echo "错误放行：$1" >&2
    exit 1
  fi
  echo "拒绝符合预期：$1"
}
change() {
  jq "$2" "$dir/$1.json" > "$dir/tmp"
  mv "$dir/tmp" "$dir/$1.json"
}
cat > "$dir/ref.json" <<JSON
{"ref":"refs/tags/$VERSION","object":{"type":"commit","sha":"$TARGET_SHA"}}
JSON
cat > "$dir/runs.json" <<JSON
{"total_count":1,"workflow_runs":[{"id":7,"run_number":7,"head_sha":"$TARGET_SHA","path":".github/workflows/ci.yaml","status":"completed","conclusion":"success"}]}
JSON
cat > "$dir/jobs.json" <<JSON
{"total_count":2,"jobs":[
  {"run_id":7,"head_sha":"$TARGET_SHA","name":"test","status":"completed","conclusion":"success"},
  {"run_id":7,"head_sha":"$TARGET_SHA","name":"mini-program","status":"completed","conclusion":"success"}]}
JSON

echo '{"message":"Not Found"}' > "$dir/release.json"
reject 仅有标签
echo '{"tag_name":"v1.2.3","draft":true,"published_at":"2026-01-01T00:00:00Z"}' > "$dir/release.json"
reject 草稿
change release '.draft=false | .tag_name="v1.2.4"'
reject 版本不匹配
change release '.tag_name="v1.2.3"'
"$gate" evaluate "$dir"

change ref ".object.sha=\"$other\""
reject 轻量标签指向其他提交
change ref '.object.type="tag"'
reject 缺失附注对象
echo "{\"sha\":\"$other\",\"object\":{\"type\":\"tag\",\"sha\":\"$other\"}}" > "$dir/tag-$other.json"
reject 附注标签循环
change "tag-$other" '.object.type="commit"'
reject 附注标签指向其他提交
change "tag-$other" ".object.sha=\"$TARGET_SHA\""
"$gate" evaluate "$dir"

# Five tag objects may lead to a commit. A sixth must never be followed.
next=$TARGET_SHA
kind=commit
for depth in {1..6}; do
  printf -v sha '%040d' "$depth"
  echo "{\"sha\":\"$sha\",\"object\":{\"type\":\"$kind\",\"sha\":\"$next\"}}" > "$dir/tag-$sha.json"
  next=$sha
  kind=tag
  if [[ $depth == 5 ]]; then
    change ref ".object.sha=\"$sha\""
    "$gate" evaluate "$dir"
  fi
done
change ref ".object.sha=\"$sha\""
reject 超过五层附注标签
change ref ".object.sha=\"$other\""

change runs '.workflow_runs[0].path=".github/workflows/other.yaml"'
reject 其他工作流
change runs ".workflow_runs[0] |= (.path=\".github/workflows/ci.yaml\" | .head_sha=\"$other\")"
reject 其他提交
change runs ".workflow_runs[0].head_sha=\"$TARGET_SHA\""
change runs '.workflow_runs[0].conclusion="failure"'
reject CI失败
change runs '.workflow_runs[0] |= (.status="in_progress" | .conclusion=null)'
reject 只有运行中CI
change runs '.workflow_runs[0].status="queued"'
reject 仅有queued
change runs '.total_count=2 | .workflow_runs += [(.workflow_runs[0] | .id=8 | .run_number=8 | .status="completed" | .conclusion="failure")] | .workflow_runs[0] |= (.status="completed" | .conclusion="success")'
reject 更新的CI失败
change runs '.workflow_runs[1].status="queued"'
reject queued包含非空结论
change runs '.workflow_runs[1] |= (.status="unknown" | .conclusion=null)'
reject 未知CI状态
for state in queued in_progress waiting requested pending; do
  change runs ".workflow_runs[1].status=\"$state\""
  "$gate" evaluate "$dir"
  echo "已有成功记录且更新的运行处于 ${state}，放行符合预期"
done
change runs '.total_count=3'
reject CI数据截断
change runs '.total_count=2'
change jobs '.jobs[0].conclusion="failure"'
reject 聚合检查失败
change jobs '.jobs[0].conclusion="success" | .jobs[1].name="other"'
reject 缺少小程序检查
change jobs '.jobs[1].name="mini-program" | .jobs[1].run_id=8'
reject 检查来自其他运行
change jobs '.jobs[1].run_id=7'
IMAGE=ghcr.io/other/xiaotai-server reject 镜像名错误
"$gate" evaluate "$dir"
echo 'TC-SRV-REL-002 离线发布门禁通过'
