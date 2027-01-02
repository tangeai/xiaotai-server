# 用 Docker Compose 运行小钛

准备 Docker Engine、Compose v2 和 Python 3。先克隆完整仓库，建议检出与镜像相同的发布标签。以下以 `v1.10.1` 为例。

```sh
git clone https://github.com/tangeai/xiaotai-server.git
cd xiaotai-server
git checkout v1.10.1
```

保留仓库目录结构。Compose 从 `deploy/docker` 挂载 [`../../thing-connect/deploy/emqx/acl.conf`](../../thing-connect/deploy/emqx/acl.conf)，初始化脚本读取 [templates/](templates/) 和 [emqx/](emqx/) 中的模板。默认仅在本机 `127.0.0.1:8080` 提供 HTTP。初装前检查端口和 `172.29.80.0/24` 网段，如有冲突见[常见问题](#常见问题)。

## 初装

1. 选择镜像。已发布版本可从 GHCR 拉取，生产环境请固定到已验证的版本标签或摘要。

   ```sh
   export APP_IMAGE=ghcr.io/tangeai/xiaotai-server:v1.10.1
   docker pull "$APP_IMAGE"
   ```

   本地构建可在仓库根目录执行以下命令。

   ```sh
   export APP_IMAGE=thingconnect:dev
   docker buildx build --load -t "$APP_IMAGE" .
   deploy/docker/smoke.sh "$APP_IMAGE"
   ```

2. 生成部署配置。后续命令在同一终端的 `deploy/docker` 目录执行。

   ```sh
   cd deploy/docker
   ./init-configs.sh          # 核心模式。直接安装全量模式时使用 ./init-configs.sh --full
   docker compose config -q
   ```

   用本地编辑器设置 `.env` 中的 `ADMIN_INIT_EMAIL`，保管随机生成的 `ADMIN_INIT_PASSWORD`。建议追加 `APP_IMAGE=ghcr.io/tangeai/xiaotai-server:v1.10.1`（按实际镜像填写），避免新终端回退到 `latest`。[Shell 环境变量优先于 .env](https://docs.docker.com/compose/how-tos/environment-variables/variable-interpolation/)，升级时同步更新或取消旧的导出值。避免把 `docker compose config` 的展开结果写入日志。生成器保留密钥和自定义项，按模式管理默认互访地址。其他模板变动需人工同步。

   部署用户独占 `.env` 和 `configs/` 目录，容器通过只读挂载读取各自的文件。将两者加密备份，与数据库备份分开保管。恢复时保留原 `.env` 的 `AES_KEY` 和 `configs/admin-server.yaml` 中匹配的 `security.config_encryption_key` 及 `security.config_encryption_key_id`。

   该密钥保护管理员 TOTP 和 3 项只写凭据，另有 12 项动态凭据在 MySQL 中以明文 JSON 保存。按[部署安全基线](../../SECURITY.md#deployment-baseline)保护数据卷和备份。详见 [Admin 凭据清单](../../thing-connect/admin/admin-server/README.md#动态凭据存储与查看权限)和[密钥恢复说明](../../thing-connect/admin/admin-server/README.md#加密密钥与恢复)。

   `.env` 每行写一个 `名称=值`，支持空白行和整行 `#` 注释。名称由字母、数字、下划线组成，不能以数字开头或重复。生成器管理的凭据和邮箱只接受 ASCII 字母、数字和 `@._+/=-`，不要添加引号、内部空格或行尾注释。保留生成的强密码和 AES 密钥，避免在 Shell 中覆盖 `USER_LINKS_MODE`。

3. 迁移并创建首个管理员。MySQL 首次初始化会创建独立的迁移账号和只具备 DML 权限的应用账号。迁移任务等待 MySQL 可用，重复运行会检查当前版本。`init-admin` 属于 `init` 配置组，和 Admin 一样等待迁移成功且 Redis 健康。已有管理员的数据库跳过 `init-admin`。

   ```sh
   docker compose run --rm migrate
   docker compose --profile init run --rm init-admin
   docker compose up -d --wait
   ```

   打开 [管理后台](http://127.0.0.1:8080/admin/)，按提示修改密码并绑定 TOTP。命令行初始化直接使用挂载的配置，跳过 Web 安装向导。访问 [登录页](http://127.0.0.1:8080/login) 和 [官网](http://127.0.0.1:8080/)。核心模式启动 Admin、Device、User、MySQL、Redis、EMQX 和 Nginx。迁移容器正常退出码为 0。

4. 全量模式还启动 VoIP、AI、Call、Recognition、Push。可以在核心模式运行时直接扩容，也可以在步骤 3 完成初始化后直接使用下面的全量启动命令。

   ```sh
   ./init-configs.sh --full
   docker compose --profile full up -d --wait
   docker compose --profile full ps -a
   ```

   `--full` 在 User 中配置 VoIP、AI、Call 的解绑清理地址。Recognition 启用时通过 `http://push-server:9007` 发送识别告警。切换模式会改变 User 的 Compose 标签，`up` 会重建该容器并读取新配置。只执行 `restart` 无法应用新的挂载。

   切回核心模式前先确认待处理解绑任务已完成，再依次执行 `docker compose --profile full down`、`./init-configs.sh`、`docker compose up -d --wait`。核心模式移除生成器写入的三个默认清理地址。自定义地址保留，请确认它们在当前模式中可达。保留卷，避免使用 `down -v`。

## 常见问题

以下路径均相对于 `deploy/docker`。

- **8080 被占用**。生成配置后，在 `.env` 设置 `HTTP_PORT=18080`，检查 Shell 中是否有同名覆盖值。重新执行对应模式的 `up -d --wait`，用 `http://127.0.0.1:18080/admin/` 访问。
- **网段冲突**。选择空闲的私有网段，将 `docker-compose.yml` 的 `networks.default.ipam.config[0].subnet` 和 `templates/admin.yaml.example`、`templates/business.yaml.example` 的 `server.trusted_proxies` 中的 `172.29.80.0/24` 同步替换为新网段。已有配置不会被模板覆盖，须同步修改 `configs/admin-migrate.yaml` 和所有 `configs/*-server.yaml`，编辑后恢复文件权限 `0444`。若已创建网络，先在维护窗口执行 `docker compose --profile full down`，再按原模式启动以重建网络和容器。
- **启动失败**。用 `docker compose ps -a` 查看退出码和健康状态，用 `docker compose logs --tail=100 migrate admin-server nginx` 定位失败环节。全量模式在 `compose` 后加 `--profile full`，按需替换服务名。检查 `run --rm` 任务时查看命令当时的输出。
- **停机或升级**。保留命名卷，避免执行 `docker compose down -v`，该命令会删除数据库等持久数据。

## 网关就绪与运行中断连

- 核心模式只检查网关到 User 的登录页和核心依赖。未启动的可选服务可能在 Nginx 日志中出现 `could not be resolved`，对应接口不可用。网关通过 Docker DNS 定期重新解析。
- 全量启动请等 `up -d --wait` 成功。五个可选服务分别检查本机 `/health/ready`，再通过 Nginx 无令牌访问本服务的受保护接口。探针预期收到 HTTP 401，502 会阻止就绪。日志中周期性的探针 401 属于正常现象。若等待失败，用 `docker compose --profile full ps` 和 `docker compose --profile full logs nginx` 对照容器健康状态和解析错误。
- 就绪检查反映采样时的连通性。运行中重启服务、容器换 IP 或 DNS 中断时，已建立的请求可能中断，地址刷新前可能短暂返回 502。恢复后确认容器健康且网关重新连通，避免自动重放可能已提交的写请求。

### 本地容器回归

在 `deploy/docker` 下运行 `APP_IMAGE=thingconnect:dev ./gateway-test.sh`。需要 Bash 4+、支持 `!override` 的 Compose v2，以及已在本机准备好的应用镜像和 Compose 依赖镜像。使用独立 Compose 项目、临时配置、内部网络和新卷，不映射宿主端口。默认测试网段为 `172.29.93.0/24`，冲突时设置 `TEST_SUBNET`。脚本检查两轮核心扩容、已解析服务停启、五个可选容器换 IP 和空库全量启动，退出时删除测试项目和临时卷。

## 配置和验收

微信[绑定引导码](../../thing-connect/deployment.md#绑定引导码)的校验文件放在 `deploy/docker/nginx/wechat-verify/bind/qr/`，[设备分享码](../../thing-connect/deployment.md#设备二维码分享)的校验文件放在 `deploy/docker/nginx/wechat-verify/device-share/qr/`。Compose 将 `./nginx/wechat-verify` 只读挂载到 `/etc/nginx/wechat-verify`，未配置时可留空。请勿放入 `site-data` 的 `/data/www`，官网发布会替换整个目录。

- 业务服务的健康检查访问各自的 `/health/ready`。Device 还运行仓库的只读探针 `local-presence-ready`，等待 Redis 中的心跳确认离线设备可判定后才启动网关。用 `docker compose logs migrate device-server` 检查迁移结果和 Broker 在线核对。核对失败时检查 Admin 发布的 `device-server/mqtt.broker_api`、EMQX API 密钥及 `http://emqx:18083` 的容器内连通性。空库启动使用本地 MQTT 账号，JWT 使用业务共享密钥，设备的 `device_id` 必须匹配 MQTT 用户名。
- TiRTC 使用本地占位配置，仅用于启动验证。实际使用或上公网前，在 Admin 发布真实的 `common/tirtc` 替换占位配置，并重启相应服务。按[部署指南](../../thing-connect/deployment.md)配置邮件、验证码、微信、AI 等依赖。健康检查通过并不代表外部业务可用。已发布的动态配置优先于 YAML，迁移已有数据库时先核对 MQTT 地址、账号和密钥。
- 对外接入前配置 HTTPS、启用 Admin 的 `cookie_secure`，按实际代理链调整转发头和可信网段，并为设备单独配置受保护的 MQTT TLS 入口和服务发现地址。不要向公网开放管理接口、数据库、Redis、EMQX Dashboard 或内部服务端口。
- 官网由 Admin 在 `site-data:/data` 下发布，通过原子重命名切换 `www`。Nginx 只读挂载同一个父卷，未发布时首页由 User 响应。禁止单独挂载 `/data/www`。板卡图片由 Admin 从 `/data/var/board-images` 提供，任务文件保存在 `admin-jobs` 卷。
- Admin 模板使用 `external_data.directory: /data/external`。在 `deploy/docker/external-data/ipdb/` 放置私有库，在 `geo/` 放置获准公开的 `china.json` 和可选 `meta.json`。允许 UID 10001 读取，取消 Compose 中 `./external-data:/data/external:ro` 的注释后重建 Admin。保留旧配置时，显式 `ip_location.directory: /data/ipdb` 优先，须同时保留对应挂载。不要将外部数据写入镜像。
- MySQL 默认 UTC 与应用北京时间可配合使用。仅全新空库可按需设置 `--default-time-zone=+08:00`。禁止对已有 UTC 数据卷直接切换时区，否则历史注册和绑定时间会产生 8 小时断层。

## 升级

> [!WARNING]
> 启用 `call-server` 时，在支持与不支持房间固定校验要求的版本之间升级或回退必须按[设备互呼隔离切换](../../thing-connect/deployment.md#call-cutover)执行。先在所有入口阻止新呼叫，由原组排空并核实零在途，摘流后停完全部原实例，禁止新旧混跑。包括其他主机和 Compose 项目，逐一核对 `docker compose --profile full ps -a`、容器重启策略（模板为 `unless-stopped`）和实际镜像。维护规则须在容器重建后仍生效。只允许目标组通过受控验收后接流。回退时由新版排空，旧版不能持续固定校验要求。
>
> 仅 Call 窗口不要执行下列整站命令。排空摘流后可在各项目执行 `docker compose --profile full stop call-server`，确认原组全部停止且不会重启，再以固定目标镜像执行 `docker compose --profile full up -d --no-deps call-server`。确认依赖已就绪，按手册逐实例核验。无法证明隔离时停止切换。

强制解绑滚动升级时先升级 `user-server`，再升级 `admin-server`。仅在无需迁移且其他服务兼容时滚动切换。

1. 备份配置，暂停强制解绑，保留旧 Admin 提供启动配置。将 `APP_IMAGE` 指向目标镜像，执行 `docker compose up -d --no-deps --wait user-server`。
2. 确认用户服务就绪后，按当前模式执行 `./init-configs.sh` 或 `./init-configs.sh --full`。若初始化调整了 User 配置，用 `docker compose up -d --no-deps --force-recreate --wait user-server` 重新挂载。
3. 执行 `docker compose up -d --no-deps --wait admin-server`。旧 Admin 不接受 `user_internal_url`，不要用新版配置重启旧 Admin。

整站停机升级时 Compose 按依赖先启动 Admin 以提供启动配置，所有服务就绪并完成[解绑清理核验](../../thing-connect/deployment.md#unbind-cleanup)后再开放强制解绑。

备份数据库、持久卷和配置，核对迁移与运行配置指向同一实例和库。更新仓库模板及 `APP_IMAGE` 后，在维护窗口执行以下步骤。核心模式升级也会运行完整 core 和 admin 迁移，不能按启用的服务裁剪 schema。

```sh
docker compose --profile full pull
docker compose --profile full down
./init-configs.sh   # 保持全量部署时用 ./init-configs.sh --full
docker compose run --rm migrate
docker compose up -d --wait   # 全量部署用 docker compose --profile full up -d --wait
```

升级已有配置时保留原 `.env` 与 `configs/`，上述步骤会为 Admin 补齐缺失的 `user_internal_url: http://user-server:9002` 并保留自定义值，补齐缺失的 Recognition 推送地址，并按模式调整 User 的默认地址。已有自定义 `push`、`ai`、`voip`、`call` 段由部署者维护，请确认各段的 `server_url`。更新配置后需重建相关容器，先 `down` 后 `up` 可确保重新挂载。

迁移失败时先停止升级并检查日志。出现 `migration_result=change_possible` 或 `changed` 时，禁止直接切回旧镜像。需要回退时同时恢复匹配的数据库、配置和卷。已有 MySQL 卷不会重新执行初始化 SQL，恢复外部数据库时须预先配置两个账号的权限。不要重复运行 `init-admin`。

## 镜像发布

PR 仅构建和检查 amd64 镜像。手动工作流和标签构建先执行 amd64 冒烟检查，成功后进入多架构构建。手动工作流默认只构建，发布任务支持 linux/amd64 和 linux/arm64。正式版本标签生成完整版本、主次版本、短提交和 latest 标签，预发布版本仅生成完整版本和短提交标签。

使用本项目镜像的部署者无需更改包可见性。公开的 GHCR 镜像允许匿名拉取。

Fork 自行发布时，先将工作流中的 `env.IMAGE` 改为自己的 GHCR 地址，部署时同步设置 `APP_IMAGE`。新包首次发布默认私有。仅在需要匿名分发且组织策略允许时，由拥有该包管理权限的管理员核对可公开内容，在 GitHub 的对应包页面依次选择 **Package settings → Danger Zone → Change visibility → Public** 并确认。**公开后无法改回私有**，详见 [GitHub 包访问控制与可见性](https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility)。
