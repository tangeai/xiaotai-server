#!/usr/bin/env bash

set -Eeuo pipefail

TEST_ROOT="$(mktemp -d)"
trap 'rm -rf -- "$TEST_ROOT"' EXIT

DEPLOY_ROOT="$TEST_ROOT/deploy"
REPO_PATH="$TEST_ROOT/repository"
BUILD_DIR="$REPO_PATH/thing-connect"
SOURCE_SCRIPTS="$(cd "$(dirname "$0")" && pwd)"
unset SETUP_BIND
source "$SOURCE_SCRIPTS/install.sh"
source "$SOURCE_SCRIPTS/service-catalog.sh"
load_service_catalog "$SOURCE_SCRIPTS/../internal/installer/service_catalog.tsv"

assert_eq() {
    local want="$1" got="$2" message="$3"
    if [ "$got" != "$want" ]; then
        echo "FAIL: $message: got '$got', want '$want'" >&2
        exit 1
    fi
}

make_release_fixture() {
    local service
    mkdir -p "$BUILD_DIR/bin" "$BUILD_DIR/bin/static" \
        "$BUILD_DIR/admin/admin-web/dist"
    for service in "${ALL_SERVICES[@]}"; do
        printf '#!/usr/bin/env bash\n' >"$BUILD_DIR/bin/$service"
        chmod +x "$BUILD_DIR/bin/$service"
    done
    printf 'user\n' >"$BUILD_DIR/bin/static/index.html"
    printf 'admin\n' >"$BUILD_DIR/admin/admin-web/dist/index.html"
}

test_install_root_permissions() (
    umask 077
    DEPLOY_ROOT="$TEST_ROOT/install-parent/site"
    prepare_deploy_root
    assert_eq 711 "$(stat -c %a "$TEST_ROOT/install-parent")" "new parent is traversable"
    assert_eq 711 "$(stat -c %a "$DEPLOY_ROOT")" "new root is traversable"
    assert_eq 700 "$(stat -c %a "$DEPLOY_ROOT/logs")" "logs keep the caller umask"
    chmod 0750 "$DEPLOY_ROOT"
    prepare_deploy_root
    assert_eq 750 "$(stat -c %a "$DEPLOY_ROOT")" "existing root mode is preserved"
)

test_install_help_is_single_purpose() {
    local output
    output="$(usage)"
    [[ "$output" == *"用于首次安装及未完成安装的恢复"* ]]
    [[ "$output" == *"deploy-prod.sh"* ]]
    [[ "$output" != *"日常更新："* ]]
}

test_service_catalog_addition_updates_install_inventory() (
    local catalog="$TEST_ROOT/extended-service-catalog.tsv"
    cp "$SOURCE_SCRIPTS/../internal/installer/service_catalog.tsv" "$catalog"
    printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\n' \
        metrics-server 9010 business false false - 指标服务 >>"$catalog"

    load_service_catalog "$catalog"

    [ "${ALL_SERVICES[-1]}" = "metrics-server" ]
    [ "${OPTIONAL_SERVICES[-1]}" = "metrics-server" ]
    [ "${SERVICE_PORT[metrics-server]}" = "9010" ]
    [ "${SERVICE_DISPLAY_NAME[metrics-server]}" = "指标服务" ]
)

test_installed_deployment_is_never_reopened() (
    DEPLOY_ROOT="$TEST_ROOT/already-installed"
    mkdir -p "$DEPLOY_ROOT/var/installer"
    : >"$DEPLOY_ROOT/var/installer/installed.json"
    if validate_empty_deployment >/dev/null 2>&1; then
        echo "FAIL: installed deployment was accepted as empty" >&2
        exit 1
    fi
)

test_broken_installed_marker_fails_closed() (
    DEPLOY_ROOT="$TEST_ROOT/broken-installed-marker"
    mkdir -p "$DEPLOY_ROOT/var/installer"
    ln -s missing-installed-state "$DEPLOY_ROOT/var/installer/installed.json"
    if validate_empty_deployment >/dev/null 2>&1; then
        echo "FAIL: broken installed marker reopened first-run setup" >&2
        exit 1
    fi
)

test_active_bundle_is_sent_to_recovery_instead_of_reinstall() (
    DEPLOY_ROOT="$TEST_ROOT/active-bundle"
    mkdir -p "$DEPLOY_ROOT/config-releases/revision"
    ln -s config-releases/revision "$DEPLOY_ROOT/config-current"
    local output
    if output="$(validate_empty_deployment 2>&1)"; then
        echo "FAIL: active bundle was accepted as a fresh deployment" >&2
        exit 1
    fi
    [[ "$output" == *"启动 Admin 让安装器自动恢复"* ]]
)

test_orphan_config_revision_is_never_overwritten() (
    DEPLOY_ROOT="$TEST_ROOT/orphan-config-revision"
    mkdir -p "$DEPLOY_ROOT/config-releases/revision-1"
    printf 'keep\n' >"$DEPLOY_ROOT/config-releases/revision-1/operator-config"
    if validate_empty_deployment >/dev/null 2>&1; then
        echo "FAIL: orphan config revision was accepted as empty" >&2
        exit 1
    fi
    grep -qx keep "$DEPLOY_ROOT/config-releases/revision-1/operator-config"
)

test_partial_installer_state_is_never_overwritten() (
    DEPLOY_ROOT="$TEST_ROOT/partial-installer-state"
    mkdir -p "$DEPLOY_ROOT/var/installer"
    printf 'keep\n' >"$DEPLOY_ROOT/var/installer/state.json"
    if validate_empty_deployment >/dev/null 2>&1; then
        echo "FAIL: partial installer state was accepted as empty" >&2
        exit 1
    fi
    grep -qx keep "$DEPLOY_ROOT/var/installer/state.json"
)

test_first_publish_never_creates_example_configs() (
    DEPLOY_ROOT="$TEST_ROOT/published"
    BUILD_DIR="$TEST_ROOT/release-fixture"
    mkdir -p "$BUILD_DIR/scripts"
    cp "$SOURCE_SCRIPTS/ip-databases.sh" "$BUILD_DIR/scripts/"
    make_release_fixture
    publish_release
    local service
    for service in "${ALL_SERVICES[@]}"; do
        [ -x "$DEPLOY_ROOT/$service/$service" ]
        [ ! -e "$DEPLOY_ROOT/$service/config.yaml" ]
    done
    grep -qx 'user' "$DEPLOY_ROOT/user-server/static/index.html"
    [[ ! -e "$DEPLOY_ROOT/ai-server/static" ]]
    grep -qx 'admin' "$DEPLOY_ROOT/admin-server/static/index.html"
)

test_source_is_cloned_by_installer() (
    local origin="$TEST_ROOT/source-origin"
    DEPLOY_ROOT="$TEST_ROOT/source-clone-deploy"
    REPO_PATH="$DEPLOY_ROOT/xiaotai-server"
    BUILD_DIR="$REPO_PATH/thing-connect"
    mkdir -p "$origin/thing-connect"
    git -C "$origin" init -q -b main
    printf 'module example.invalid/fixture\n\ngo 1.21\n' >"$origin/thing-connect/go.mod"
    printf '#!/usr/bin/env bash\nexit 0\n' >"$origin/thing-connect/build.sh"
    chmod +x "$origin/thing-connect/build.sh"
    git -C "$origin" add thing-connect
    git -C "$origin" -c user.name=installer-test -c user.email=installer@example.invalid \
        commit -q -m fixture
    REPO_URL="$origin"
    RELEASE_TAG=
    git -C "$origin" switch -qc staging
    git -C "$origin" -c user.name=test -c user.email=test@example.invalid commit -q --allow-empty -m staging
    pull_source >/dev/null
    assert_eq "$(git -C "$origin" rev-parse main)" "$(git -C "$REPO_PATH" rev-parse HEAD)" "ignore mirror default branch"

    git -C "$REPO_PATH" switch -q staging
    pull_source >/dev/null
    assert_eq main "$(git -C "$REPO_PATH" branch --show-current)" "resume on main"
    assert_eq "$(git -C "$origin" rev-parse staging)" "$(git -C "$REPO_PATH" rev-parse staging)" "preserve feature branch"
    git -C "$REPO_PATH" branch --set-upstream-to=origin/staging main
    if pull_source >/dev/null 2>&1; then echo "FAIL: accepted main tracking staging"; exit 1; fi
    git -C "$REPO_PATH" branch --set-upstream-to=origin/main main
    git -C "$REPO_PATH" -c user.name=test -c user.email=test@example.invalid commit -q --allow-empty -m local
    local ahead
    ahead="$(git -C "$REPO_PATH" rev-parse HEAD)"
    if pull_source >/dev/null 2>&1; then echo "FAIL: accepted unpublished main"; exit 1; fi
    assert_eq "$ahead" "$(git -C "$REPO_PATH" rev-parse HEAD)" "preserve local main commit"
    [ -d "$REPO_PATH/.git" ]
    [ -x "$BUILD_DIR/build.sh" ]
    [ -z "$(git -C "$REPO_PATH" status --porcelain)" ]
)

test_release_tag_installs_exact_tag() (
    local origin="$TEST_ROOT/tag-origin" tagged
    DEPLOY_ROOT="$TEST_ROOT/tag-clone-deploy"
    REPO_PATH="$DEPLOY_ROOT/xiaotai-server"
    BUILD_DIR="$REPO_PATH/thing-connect"
    mkdir -p "$origin/thing-connect"
    git -C "$origin" init -q -b main
    printf 'module example.invalid/fixture\n\ngo 1.21\n' >"$origin/thing-connect/go.mod"
    printf '#!/usr/bin/env bash\nexit 0\n' >"$origin/thing-connect/build.sh"
    chmod +x "$origin/thing-connect/build.sh"
    git -C "$origin" add thing-connect
    git -C "$origin" -c user.name=installer-test -c user.email=installer@example.invalid \
        commit -q -m tagged
    git -C "$origin" tag v9.9.9
    tagged="$(git -C "$origin" rev-parse HEAD)"
    git -C "$origin" -c user.name=installer-test -c user.email=installer@example.invalid \
        commit -q --allow-empty -m later
    REPO_URL="$origin"
    RELEASE_TAG=v9.9.9

    pull_source >/dev/null

    assert_eq "$tagged" "$(git -C "$REPO_PATH" rev-parse HEAD)" "installer must check out RELEASE_TAG"
    # Re-running with the same tag reuses the clean checkout.
    pull_source >/dev/null
    assert_eq "$tagged" "$(git -C "$REPO_PATH" rev-parse HEAD)" "installer resume must keep RELEASE_TAG"

    RELEASE_TAG=
    pull_source >/dev/null
    assert_eq main "$(git -C "$REPO_PATH" branch --show-current)" "resume default install after tag checkout"
    assert_eq "$(git -C "$origin" rev-parse main)" "$(git -C "$REPO_PATH" rev-parse HEAD)" "resume at origin/main"

    RELEASE_TAG=missing-tag
    if pull_source >/dev/null 2>&1; then
        echo "FAIL: missing RELEASE_TAG was accepted" >&2
        exit 1
    fi
    RELEASE_TAG='bad..tag'
    if validate_options >/dev/null 2>&1; then
        echo "FAIL: invalid RELEASE_TAG passed option validation" >&2
        exit 1
    fi
)

test_non_git_source_is_never_overwritten() (
    DEPLOY_ROOT="$TEST_ROOT/non-git-deploy"
    REPO_PATH="$DEPLOY_ROOT/xiaotai-server"
    BUILD_DIR="$REPO_PATH/thing-connect"
    mkdir -p "$REPO_PATH"
    printf 'keep\n' >"$REPO_PATH/operator-file"

    if pull_source >/dev/null 2>&1; then
        echo "FAIL: non-Git source path was accepted" >&2
        exit 1
    fi
    grep -qx keep "$REPO_PATH/operator-file"
)

test_dirty_source_is_never_updated() (
    DEPLOY_ROOT="$TEST_ROOT/source-clone-deploy"
    REPO_PATH="$DEPLOY_ROOT/xiaotai-server"
    BUILD_DIR="$REPO_PATH/thing-connect"
    printf '\noperator change\n' >>"$BUILD_DIR/go.mod"

    if pull_source >/dev/null 2>&1; then
        echo "FAIL: dirty Git source was updated" >&2
        exit 1
    fi
    grep -qx 'operator change' "$BUILD_DIR/go.mod"
)

test_operational_scripts_are_published_atomically() (
    local source_scripts
    source_scripts="$(cd "$(dirname "$0")" && pwd)"
    DEPLOY_ROOT="$TEST_ROOT/published-entries"
    BUILD_DIR="$TEST_ROOT/entry-build"
    LOCAL_CONTROLLER="$DEPLOY_ROOT/service-local.sh"
    mkdir -p "$DEPLOY_ROOT" "$BUILD_DIR/scripts"
    cp "$source_scripts/install.sh" "$BUILD_DIR/scripts/install.sh"
    cp "$source_scripts/deploy-prod.sh" "$BUILD_DIR/scripts/deploy-prod.sh"
    cp "$source_scripts/service-local.sh" "$BUILD_DIR/scripts/service-local.sh"
    cp "$source_scripts/service-catalog.sh" "$BUILD_DIR/scripts/service-catalog.sh"
    mkdir -p "$BUILD_DIR/internal/installer"
    cp "$source_scripts/../internal/installer/service_catalog.tsv" "$BUILD_DIR/internal/installer/service_catalog.tsv"

    publish_install_script
    publish_deploy_script
    publish_service_catalog
    publish_local_controller

    [ -x "$DEPLOY_ROOT/install.sh" ]
    [ -x "$DEPLOY_ROOT/deploy-prod.sh" ]
    [ -x "$DEPLOY_ROOT/service-local.sh" ]
    [ -f "$DEPLOY_ROOT/service-catalog.sh" ]
    [ -f "$DEPLOY_ROOT/service-catalog.tsv" ]
    bash -n "$DEPLOY_ROOT/install.sh"
    bash -n "$DEPLOY_ROOT/deploy-prod.sh"
    bash -n "$DEPLOY_ROOT/service-local.sh"
)

test_failed_setup_start_stops_admin_runner() (
    local capture="$TEST_ROOT/setup-failure.capture"
    LOCAL_CONTROLLER="$TEST_ROOT/fake-local-controller"
    export LOCAL_CAPTURE="$capture"
    printf '%s\n' \
        '#!/usr/bin/env bash' \
        'printf "%s\n" "$*" >>"$LOCAL_CAPTURE"' \
        'if [ "$1" = status ]; then printf "thing-connect:admin-server STOPPED\n"; fi' \
        >"$LOCAL_CONTROLLER"
    chmod +x "$LOCAL_CONTROLLER"
    wait_for_admin() { return 1; }

    if start_setup_server >/dev/null 2>&1; then
        echo "FAIL: failed setup liveness was treated as success" >&2
        exit 1
    fi
    tail -1 "$capture" | grep -qx 'stop thing-connect:admin-server'
)

test_install_flow_stays_short_and_publishes_daily_entry() (
    # This orchestration fixture never starts a server; do not probe the real Admin port.
    SETUP_PORT=0
    local capture="$TEST_ROOT/install-flow.capture"
    require_commands() { printf 'commands\n' >>"$capture"; }
    validate_empty_deployment() { printf 'empty\n' >>"$capture"; }
    pull_source() { printf 'pull\n' >>"$capture"; }
    load_install_catalog() { printf 'catalog\n' >>"$capture"; }
    prepare_runtime_account() { printf 'account\n' >>"$capture"; }
    build_release() { printf 'build\n' >>"$capture"; }
    publish_release() { printf 'publish\n' >>"$capture"; }
    publish_deploy_script() { printf 'deploy-entry\n' >>"$capture"; }
    publish_install_script() { printf 'install-entry\n' >>"$capture"; }
    publish_service_catalog() { printf 'catalog-entry\n' >>"$capture"; }
    publish_local_controller() { printf 'local-entry\n' >>"$capture"; }
    prepare_setup() { printf 'token\n'; printf 'prepare\n' >>"$capture"; }
    start_setup_server() { printf 'start-setup\n' >>"$capture"; }

    run_install >/dev/null

    assert_eq $'commands\nempty\npull\ncatalog\nempty\naccount\nbuild\npublish\ndeploy-entry\ninstall-entry\ncatalog-entry\nlocal-entry\nprepare\nstart-setup' \
        "$(<"$capture")" "first install flow"
)

test_old_toolchain_rejected() (
    go() { echo 'go1.18.0'; }
    node() { echo '12.0.0'; }
    npm() { echo '6.0.0'; }
    if require_commands >"$TEST_ROOT/tools.log" 2>&1; then
        echo "FAIL: outdated toolchain was accepted" >&2
        exit 1
    fi
    grep -q 'Go' "$TEST_ROOT/tools.log"
    grep -q 'Node' "$TEST_ROOT/tools.log"
    grep -q 'npm' "$TEST_ROOT/tools.log"
)

test_resume_does_not_pull_build_or_overwrite() (
    DEPLOY_ROOT="$TEST_ROOT/resume"
    LOCAL_CONTROLLER="$DEPLOY_ROOT/service-local.sh"
    mkdir -p "$DEPLOY_ROOT/var/installer" "$DEPLOY_ROOT/admin-server"
    printf 'saved-state' >"$DEPLOY_ROOT/var/installer/state.json"
    touch "$DEPLOY_ROOT/var/installer/first-run.allowed"
    printf '#!/bin/sh\nexit 0\n' >"$DEPLOY_ROOT/admin-server/admin-server"
    chmod +x "$DEPLOY_ROOT/admin-server/admin-server"
    cp "$DEPLOY_ROOT/admin-server/admin-server" "$LOCAL_CONTROLLER"
    require_commands() { return 91; }
    pull_source() { return 92; }
    build_release() { return 93; }
    prepare_setup() { echo 'token-fixture'; }
    start_setup_server() { echo 'resumed' >"$TEST_ROOT/resumed"; }
    run_install >"$TEST_ROOT/resume.log" 2>&1
    [ -f "$TEST_ROOT/resumed" ]
    assert_eq saved-state "$(<"$DEPLOY_ROOT/var/installer/state.json")" "resume must keep installer state"
)

test_setup_bind() (
    assert_eq 127.0.0.1 "$SETUP_BIND" "default setup bind"
    [[ "$(setup_hint)" == *"ssh -N -L 9000:127.0.0.1:9000"* ]]
    SETUP_BIND=0.0.0.0
    source "$SOURCE_SCRIPTS/install.sh"
    [[ "$(setup_hint)" == *"0.0.0.0:9000"* ]]
    assert_eq 127.0.0.1 "$HEALTH_HOST" "wildcard health probe"
    SETUP_BIND=192.0.2.1
    source "$SOURCE_SCRIPTS/install.sh"
    assert_eq "$SETUP_BIND" "$HEALTH_HOST" "specific bind health probe"
    assert_eq 8 "$(grep -c '^user=thingconnect$' "$SOURCE_SCRIPTS/../deploy/supervisor/thing-connect.supervisor.conf")" "Supervisor runtime users"
)

test_account_tool_preflight() (
    command() {
        case "$2" in python3|useradd|runuser) return 1 ;; esac
        builtin command "$@"
    }
    if require_commands >"$TEST_ROOT/missing-tools" 2>&1; then return 1; fi
    for tool in python3 useradd runuser; do
        grep -q "缺少首次安装命令: $tool" "$TEST_ROOT/missing-tools"
    done
)

test_account_tool_preflight
test_setup_bind
test_install_root_permissions
test_install_help_is_single_purpose
test_service_catalog_addition_updates_install_inventory
test_installed_deployment_is_never_reopened
test_broken_installed_marker_fails_closed
test_active_bundle_is_sent_to_recovery_instead_of_reinstall
test_orphan_config_revision_is_never_overwritten
test_partial_installer_state_is_never_overwritten
test_first_publish_never_creates_example_configs
test_source_is_cloned_by_installer
test_release_tag_installs_exact_tag
test_non_git_source_is_never_overwritten
test_dirty_source_is_never_updated
test_operational_scripts_are_published_atomically
test_failed_setup_start_stops_admin_runner
test_install_flow_stays_short_and_publishes_daily_entry
test_old_toolchain_rejected
test_resume_does_not_pull_build_or_overwrite
echo "PASS: install.sh"
