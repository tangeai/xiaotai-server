# ThingConnect 安装指南

> **上线前必须确认 `user-server/captcha.enabled=true`，且所选服务商的场景 ID、公开参数和密钥有效，否则注册和找回密码的邮箱发码均返回 HTTP 503。** 先在 Admin 发布人机验证，再启用 SMTP。短信要求网易易盾。首次读取失败、配置缺失或无效时邮箱密码登录也返回 503，只有明确发布 `enabled=false` 才允许邮箱免人机验证登录。

周期轮询或收到 Pub/Sub 通知后读取 Admin 配置时，若连接失败、超时或返回 HTTP 5xx，User 仅在当前有有效且启用的验证器时保留它并告警，登录和发码仍强制校验。此前明确关闭或已失效时，刷新故障使邮箱密码登录和发码均返回 503。收到缺失、无法解析或非法的快照时立即停用旧验证器，直至读取到合法配置，同一版本也可恢复。

适用于 Ubuntu 22.04/24.04，涵盖首次安装、服务验收、业务配置、进程托管、HTTPS、安全收尾和版本更新。默认安装目录为 `/opt/thing-connect`。

| 要做什么 | 从哪里开始 |
|---|---|
| 快速体验或容器自建 | [Docker Compose 部署指南](../deploy/docker/README.md) |
| 在新服务器安装 | [部署顺序](#部署顺序)，从准备数据库到检查服务就绪 |
| 更新已有生产环境 | [版本更新与数据库升级](#production-update)，先核对发布目录、数据库迁移和备份要求 |
| 继续一次中断的安装或更新 | [按停止位置恢复](#deployment-recovery)，根据提示或退出码选择下一步 |
| 发布设备固件 | [固件升级服务](#固件升级服务)，配置下载方式、核对设备兼容性并灰度验收 |
| 在 Linux 或 WSL 联调 | [本地开发联调部署](deployment-local.md) |

命令中的占位值：

| 写法 | 含义 |
|---|---|
| 浏览器 URL 中的 `127.0.0.1` | 安装服务器本机；从其他电脑访问时替换为服务器实际 IP |
| 命令中的其他 `127.0.0.1` | 同机依赖，按实际部署调整 |
| `thing.example.com`、示例账号和密码 | 必须替换 |

> [!IMPORTANT]
> 任何一步失败都先处理错误，不要跳过检查继续安装。

## 部署总览

### 整体架构

```mermaid
flowchart TB
    Operator["管理员浏览器"] -->|"安装与管理 :9000"| Services
    Client["用户 H5 / IoT HTTP"] -->|"业务接口 :9001～:9007"| Services
    Device["IoT MQTT 设备"] <-->|"MQTT 3.1.1"| MQTT

    subgraph Host["ThingConnect 应用服务器"]
        direction LR
        Services["服务进程<br/>Admin 先运行 / 业务服务后启动"]
        Config["config-current/&lt;service&gt;/config.yaml<br/>各服务启动配置"]
        Services <-->|"安装器写入 / 服务启动读取"| Config
    end

    subgraph Dependencies["需要准备的基础设施"]
        direction LR
        MySQL[("MySQL 8.0+<br/>持久化数据")]
        Redis[("Redis 7+<br/>缓存与状态")]
        MQTT[("MQTT Broker<br/>设备长连接")]
    end

    Services --> MySQL
    Services --> Redis
    Services <-->|"MQTT 3.1.1 · Device / User / VoIP / Call / Recognition"| MQTT
```

| 组件 | 用途 | 注意事项 |
|---|---|---|
| MySQL | 用户、设备、业务数据、动态配置和安装状态 | 迁移账号负责建库、建表和升级；所有服务共用运行账号，生产建议使用独立的 DML 账号 |
| Redis | 会话、验证码、限频、在线状态和短期协调数据 | Admin 与已启用业务服务连接同一个 Redis 实例和 DB |
| MQTT Broker | 设备长连接和实时指令 | Device、User、VoIP、Call、Recognition 各用一套账号；Admin、AI、Push 不连接 Broker |
| `config-current/<service>/config.yaml` | 进程启动所需的基础配置和共享密钥 | 由安装器生成，不要手工拆分或复制 revision |
| Admin | 首次安装、动态配置和服务状态 | 首次安装只启动 Admin；Admin 不执行主机命令或进程控制 |

配置来源：

- **启动配置**：安装器生成的 `config.yaml`。
- **动态配置**：MQTT、TiRTC 和普通业务配置通过 Admin 发布并存入 MySQL。业务服务启动时读取阻断配置，运行期间按注册表的 reload 策略应用更新。
- **启动业务服务**：管理员完成必填配置后，登录服务器执行 Admin 页面给出的 `service-local.sh` 命令。

Admin 初装需要 Linux 应用服务器、MySQL 8.0+、Redis 7+，以及首个管理员的邮箱和密码。MQTT Broker 是 Device 和 User 启动及设备接入的必需依赖，也供启用的 VoIP、Call、Recognition 使用。MQTT、TiRTC、SMTP、人机验证、微信、AI 资源、Nginx、HTTPS 证书和生产进程托管都在 Admin 安装完成后配置。

### 部署顺序

| 顺序 | 操作 | 完成标志 |
|---|---|---|
| 1 | 按[安装前准备](#2-安装前准备)准备工具链、MySQL、Redis 和数据库账号 | 依赖版本符合要求，数据库与 Redis 连接检查通过 |
| 2 | 按 [3.1](#31-下载并运行安装脚本) 运行 `install.sh`；Ubuntu 可加 `--install-deps` 准备工具链 | 终端输出安装地址和一次性令牌 |
| 3 | 通过本机或 SSH 隧道打开 `http://127.0.0.1:9000/admin/`，按 [3.2](#32-完成-web-安装) 检查连接并确认安装 | 安装成功，可以进入 Admin 登录页 |
| 4 | 登录 Admin、绑定 TOTP，按 [4.1](#41-在-admin-发布启动必需配置) 发布 `common/tirtc` 及 Device、User 的 MQTT 配置 | 基础用户服务的必填配置已发布 |
| 5 | 按 [4.2](#42-在服务器预检并启动业务服务) 启用需要的可选服务，再执行 `service-local.sh start-all` | Admin、Device、User 及选中的可选服务启动成功 |
| 6 | 检查已启用服务的 `/health/ready`，再完成进程托管、HTTPS 和公网代理 | 健康接口成功，对外入口可访问 |
| 7 | 后续版本按[更新流程](#production-update)执行 `deploy-prod.sh update` | 更新成功；不需要重新运行安装向导 |

- 完成 Web 安装只代表数据库和 Admin 就绪，业务服务还需配置和启动。
- 只用基础用户服务时，第 5 步无需启用可选服务。使用 AI、VoIP、Call、Recognition 或 Push 时，先发布该业务的必需配置，再启用。

## 1. 服务与端口

| 服务 | 默认端口 | 类型 | 连接 MQTT | 用途 |
|---|---:|---|---|---|
| `admin-server` | 9000 | 必装 | 否 | 管理后台、配置中心和首次安装 |
| `device-server` | 9001 | 必需 | 是 | 设备接入、在线状态、OTA |
| `user-server` | 9002 | 必需 | 是 | 用户接口，同时提供用户 H5 |
| `voip-server` | 9003 | 可选 | 是 | VoIP 与微信通话 |
| `ai-server` | 9004 | 可选 | 否 | AI 角色与对话 |
| `call-server` | 9005 | 可选 | 是 | 设备通话与多人对讲 |
| `recognition-server` | 9006 | 可选 | 是 | AI 识别；受理识别任务还需配置千问 Key |
| `push-server` | 9007 | 可选 | 否 | 小程序设备提醒；微信投递需配置长期订阅模板和凭证 |

各服务启动前需要发布的配置见 [4.1](#41-在-admin-发布启动必需配置)。

- 首次安装构建清单中的全部服务，并为 Admin 与七个业务服务生成基础配置。
- 安装结束时只有 Admin 运行；安装器和 Admin 都不会自动启动业务服务。`start-all` 只启动启用清单中的服务。
- 应用端口使用上表默认值。安装页面只填写 MySQL、Redis 及访问地址，首次安装不重排端口。
- 业务服务必须在 Admin 就绪且启动前检查通过后启动。

### 服务清单与新增服务

服务清单以 [`internal/installer/service_catalog.tsv`](internal/installer/service_catalog.tsv) 为准。构建脚本、首次安装、本地进程控制、日常发布和安装页面都读取这份清单；安装时，清单和加载器也会发布到部署根目录。

二次开发增加业务服务时，不能只增加一条清单记录，需要同时提供：

| 项目 | 要求 |
|---|---|
| 服务清单 | 登记名称、HTTP 端口、必装或可选、MQTT 依赖、静态资源目录和显示名称 |
| 构建入口 | 同名 Go 构建入口 |
| 基础配置 | 可生成、可校验 |
| 动态配置 | 有跨服务配置或动态配置时，实现对应 adapter 并登记 Admin 动态配置注册表 |
| 服务器预检 | 启动前检查必填配置和依赖 |
| 进程托管 | 托管配置和 readiness 检查 |
| 表结构 | 增加有序、可重入的迁移，并更新 `scripts/schema.sql` |

## 2. 安装前准备

### 2.1 安装构建工具

`install.sh` 在服务器上拉取源码并构建二进制、用户 H5 和 Admin Web，服务器需要访问 Git 仓库、Go Module 源和 npm Registry。安装基础工具：

```bash
(
  set -Eeuo pipefail
  sudo apt-get update
  sudo apt-get install -y \
    ca-certificates curl default-mysql-client git \
    redis-tools snapd util-linux
  sudo systemctl enable --now snapd.socket
  sudo snap install go --classic
  sudo snap install node --classic --channel=24/stable
)
```

使用企业软件源或已有工具链时可跳过 `snap install`。构建需要 Go 1.21+、Node.js 20.19+ 或 22.12+、npm 10+。开发与全量测试推荐使用 Node.js 22.12+。验证：

```bash
(
  set -Eeuo pipefail
  go version
  node --version
  npm --version
  GO_VERSION="$(go env GOVERSION)"
  awk -v version="${GO_VERSION#go}" '
    BEGIN {
      split(version, part, ".")
      exit !(part[1] > 1 || (part[1] == 1 && part[2] >= 21))
    }
  ' || {
    echo "Go 版本不满足 1.21+: $GO_VERSION" >&2
    exit 1
  }
  node -e '
    const [major, minor] = process.versions.node.split(".").map(Number);
    if (!((major === 20 && minor >= 19) ||
          (major === 22 && minor >= 12) || major > 22)) {
      console.error(`Node.js 版本不满足要求: ${process.versions.node}`);
      process.exit(1);
    }
  '
  NPM_MAJOR="$(npm --version | cut -d. -f1)"
  [ "$NPM_MAJOR" -ge 10 ] || {
    echo "npm 版本不满足 10+: $(npm --version)" >&2
    exit 1
  }
  command -v \
    cp curl flock git go mv mysql mysqldump \
    node npm redis-cli setsid
)
```

### 2.2 准备依赖和网络

MySQL 和 Redis 可以与应用同机或独立部署。上述工具命令和 `--install-deps` 只准备工具链及数据库客户端，不安装 MySQL/Redis 服务，也不创建账号；先由运维准备好可连接的实例。

| 准备项 | 内容 |
|---|---|
| MySQL 8.0+ | 地址、端口、目标数据库名，迁移账号和运行账号凭据（允许同一账号），见 [2.3](#23-准备-mysql-账号) |
| Redis 7+ | 地址、端口、密码和 DB 编号，选型见 [2.4](#24-验证-redis) |
| 应用服务器 | 服务器 IP；生产反向代理还需提前确定最终域名和 HTTPS 方案 |
| 首个管理员 | 邮箱和密码。密码至少 8 位，须包含英文大写字母、小写字母和数字；允许中文和特殊字符 |

网络开放范围：

| 端口或入口 | 开放范围 |
|---|---|
| TCP 9000 | 安装页默认只监听回环地址，使用 SSH 隧道无需开放此端口 |
| TCP 9000～9007 | 安装完成后按已启用服务允许受信网络访问。直连端口会暴露该进程的全部路由，只适合可信网络或验收 |
| 公网入口 | 使用 [Nginx 单一入口](#44-可选配置-nginx-单一入口)，禁止代理 `/v1/internal/*` 及各业务服务的 `/internal/*` |
| MySQL、Redis | 不对公网开放 |
| MQTT 设备接入端口 | 仅在公网设备确需连接时开放，且须启用 TLS、强认证和 Topic ACL |
| Broker 管理端口 | 不得开放公网 |

### 2.3 准备 MySQL 账号

| 账号 | 用途 | 权限 |
|---|---|---|
| 迁移账号 | 创建目标数据库、建表、执行版本化迁移 | 库级 `CREATE, ALTER, INDEX, REFERENCES` 及 DML |
| 运行账号 | 所有已启用服务共用 | DML；生产建议只授予 DML |

两组凭据在安装页面分别填写，允许同一账号，生产建议分开。安装器不创建 MySQL 用户、不执行 `GRANT`，迁移账号不需要 `GRANT OPTION`。

1. 以 DBA 账号登录：

   ```bash
   export MYSQL_HOST=127.0.0.1
   export MYSQL_PORT=3306
   mysql -h "$MYSQL_HOST" -P "$MYSQL_PORT" -u root -p
   ```

2. 在 MySQL 客户端中创建账号并授权。先替换两个密码；`thing_connect` 必须与安装页面填写的数据库名一致；生产环境把 `%` 改成应用服务器来源地址：

   ```sql
   CREATE USER IF NOT EXISTS 'thingconnect_migrator'@'%';
   ALTER USER 'thingconnect_migrator'@'%'
     IDENTIFIED BY 'replace-with-migration-password';

   CREATE USER IF NOT EXISTS 'thingconnect_runtime'@'%';
   ALTER USER 'thingconnect_runtime'@'%'
     IDENTIFIED BY 'replace-with-runtime-password';

   GRANT CREATE, ALTER, INDEX, REFERENCES, SELECT, INSERT, UPDATE, DELETE
   ON thing_connect.* TO 'thingconnect_migrator'@'%';

   GRANT SELECT, INSERT, UPDATE, DELETE
   ON thing_connect.* TO 'thingconnect_runtime'@'%';

   EXIT;
   ```

   迁移账号的库级 `CREATE` 权限允许安装器创建不存在的库。数据库必须由 DBA 创建时，在授权前执行：

   ```sql
   CREATE DATABASE thing_connect
     CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
   ```

   设备分享迁移需要对父表 `device_bind`、`device_pool` 和 `users` 有 `REFERENCES` 权限。已有环境在应用迁移 030 前检查迁移账号权限。[MySQL 外键约束](https://dev.mysql.com/doc/refman/8.0/en/create-table-foreign-keys.html)

3. 验证账号可以登录，此时不需要选择目标数据库：

   ```bash
   (
     set -Eeuo pipefail
     export MYSQL_HOST=127.0.0.1
     export MYSQL_PORT=3306
     mysql -h "$MYSQL_HOST" -P "$MYSQL_PORT" \
       -u thingconnect_migrator -p -e "SELECT CURRENT_USER()"
     mysql -h "$MYSQL_HOST" -P "$MYSQL_PORT" \
       -u thingconnect_runtime -p -e "SELECT CURRENT_USER()"
   )
   ```

> [!WARNING]
> 不要手工导入 `scripts/schema.sql`。
>
> - 首次安装只接受不存在或完全无表的专用数据库。发现已有表时，安装器读取结构后停止，不建表、迁移、补数据、清空或覆盖。
> - 旧版 ThingConnect 数据库先完成可恢复备份，再按 [4.6](#production-update) 升级，不要交给首次安装入口。
> - Web 预检先在不选择目标数据库的情况下验证运行账号登录；表结构就绪后，再用不写入业务数据的零行语句逐表检查 DML 权限。

#### MySQL 连接预算

每个服务进程有独立连接池，参数在启动 YAML 中设置，修改后重启对应服务，不在 Admin 动态配置中管理：

| 参数 | 默认值 | 规则 |
|---|---|---|
| `database.max_open_conns` | `50`（省略或 `0`） | 负数导致启动失败 |
| `database.max_idle_conns` | `10`，且不超过连接上限 | 显式设为 `0` 表示不保留空闲连接；负数或大于连接上限导致启动失败 |

按同一 MySQL 实例上所有服务的连接上限核算，满足 `Σ(instances × max_open_conns) <= 0.8 × max_connections`。滚动更新时计入同时运行的新旧进程，至少预留 20% 给迁移、管理、监控和其他连接。

服务示例与 Docker 新生成配置中，Device、User、Call 每进程推荐 25/8，其余五个服务（含 Admin）推荐 15/5，分别为最大打开和最大空闲连接数。已有配置按实际值计算。

| 部署示例 | Device、User、Call | AI、VoIP、Recognition、Push、Admin | 合计连接上限 | MySQL `max_connections` 建议 |
|---|---:|---:|---:|---:|
| 八服务各单副本 | 3 × 25 | 5 × 15 | 150 | Docker 500 |
| 八服务各两副本 | 6 × 25 | 10 × 15 | 300 | 500 |
| 10 万在线生产规划示例 | 各 3 副本，共 9 × 25 | 前三项各 2 副本，Push 和 Admin 各 1 副本，共 8 × 15 | 345 | ≥ 1000 |

表中仅估算连接预算。按主机内存、业务负载和实测并发确定实例数与数据库上限，在线容量须经分阶段压测验证。

- **监控**：检查 `max_connections`、账号连接限制，以及 `Threads_connected`、`Max_used_connections`。
- **连接耗尽**：同时排查连接池总预算、长事务和连接未释放，不要只提高数据库上限。

### 2.4 验证 Redis

Admin 和七个业务服务使用相同的 Redis 数据节点、认证信息和 DB，修改启动 YAML 后重启。安装向导探测单节点。使用 Sentinel 时，先升级所有读取配置的程序，再为全部服务同时配置同一组 Sentinel，删除 `addr` 并用 `-validate-config-bundle` 检查。回退旧程序前恢复旧格式配置。

| 启动字段 | 取值 |
|---|---|
| `redis.addr` | 单节点地址，省略或空值使用 `127.0.0.1:6379`。Sentinel 模式须省略或留空 |
| `redis.master_name`、`redis.sentinel_addrs` | 同时填写主库名与非空字符串数组，如 `["sentinel-1:26379", "sentinel-2:26379", "sentinel-3:26379"]`。每项为 `host:port`，IPv6 使用方括号，端口为 1–65535 |
| `redis.sentinel_password` | Sentinel 认证密码，独立于数据节点的 `redis.password`。两种模式都使用 `redis.db` |
| `redis.pool_size`、`redis.min_idle_conns` | 每进程可独立设置，省略或 0 分别使用 `max(64, 10 × GOMAXPROCS)`、`min(8, 有效池大小)`。负数或最小空闲数超过显式正数池大小时启动失败 |

Device 的在线投影另用大小为 8 的连接池，读写超时各 2 秒。预算还须计入 Sentinel 发现和订阅连接。切主期间请求可能失败，恢复后核对服务就绪状态及在线补写积压，避免直接重放写请求。

连接部署使用的 Redis 实例，确认 `PING` 返回 `PONG`，并读取 `INFO server` 的 `redis_version` 核对 Redis 7+ 要求。[Redis CLI 文档](https://redis.io/docs/latest/develop/tools/cli/)

排查微信通话时，查看运行中的 `voip-server` 通过 `-c` 加载的 YAML。未指定 `-c` 时读取进程工作目录下的 `config.yaml`。标准部署的配置位于 `/opt/thing-connect/config-current/voip-server/config.yaml`，进程目录下的配置链接也指向该文件。

用该配置的 `redis.addr` 主机和端口替换示例值。Sentinel 模式先在哨兵节点用 `SENTINEL get-master-addr-by-name <master_name>` 查询当前主库，对主库执行以下检查，按 `redis.password` 输入密码。从能访问同一地址的网络环境执行，容器内的地址按服务所在网络解析。

```bash
(
  set -Eeuo pipefail
  export REDIS_HOST=127.0.0.1
  export REDIS_PORT=6379
  read -srp "Redis 密码（无密码直接回车）: " REDISCLI_AUTH
  echo
  if [ -n "$REDISCLI_AUTH" ]; then
    export REDISCLI_AUTH
  else
    unset REDISCLI_AUTH
  fi
  redis-cli -h "$REDIS_HOST" -p "$REDIS_PORT" PING
  redis-cli -h "$REDIS_HOST" -p "$REDIS_PORT" INFO server | grep '^redis_version:'
)
```

Redis 保存设备在线状态和待写入 MySQL 的连接记录，选型和配置须满足：

| 项目 | 要求 | 原因 |
|---|---|---|
| 部署形态 | 单节点、统一主库地址的主备实例或 Redis Sentinel。阿里云选择 Redis 标准版（双副本 / 高可用），7.0 及以上 | — |
| Redis Cluster 分片、读写分离版 | 不支持 | 在线状态和呼叫的多键 Lua 脚本要求同一主库原子执行，无法跨槽执行；从只读副本会读到滞后的在线状态 |
| 持久化 | 开启 AOF 或 RDB 加 AOF | 主备切换和重启后保留待写记录 |
| 内存淘汰 | `noeviction`，为在线 key 留足内存 | 在线 key 被淘汰会让设备显示离线；待写记录被淘汰会丢失上线 IP |

#### Redis 升级核对顺序

1. **升级前记录运行状态。** 核对运行实例的 `redis_version`、AOF/RDB 开关、生效配置及服务管理器实际使用的启动命令。备份配置和持久化数据，确认备份可恢复。[Redis 持久化与备份](https://redis.io/docs/latest/operate/oss_and_stack/management/persistence/)
2. **启动后核对版本和数据。** 用 `INFO server` 核对实际服务进程版本，从启动日志确认预期的 AOF 加载成功，再用 `INFO persistence` 确认 `aof_enabled:1` 和 `loading:0`。systemd 单元使用 `Type=notify` 时，使用支持 systemd 通知的 Redis 二进制，保持前台运行（`daemonize no`），启用就绪通知（`supervised systemd`）。[Redis 配置参考](https://raw.githubusercontent.com/redis/redis/7.4.12/redis.conf)
3. **按依赖顺序恢复业务。** Redis 就绪后先启动 Admin，等配置服务 `/health/ready` 通过，再启动已启用的业务服务并检查各自的 `/health/ready`。启用微信 VoIP 时按下节用访客呼叫完成验收。[业务服务启动顺序](#42-在服务器预检并启动业务服务)

#### 微信访客呼叫首次授权返回 `errcode: 10`

访客从小程序呼叫分享设备时，`voip-server` 在首次房间授权的微信 `join_voip_room` 回调中用 `SET KEEPTTL` 将短期呼叫凭证绑定到房间并保留原过期时间。Redis 5.x 不支持该选项，写入失败可使回调返回 `errcode: 10`。设备主人发起呼叫或设备反向呼叫访客仍可能正常。[Redis SET 命令说明](https://redis.io/docs/latest/commands/set/)

1. 按本节命令核对 `voip-server` 实际连接的 Redis 版本。若不符合 Redis 7+ 要求，升级或迁移共享 Redis，并确认 Admin 和所有已启用业务服务连接到符合要求的同一实例和 DB。Redis 7.4.12 已通过访客微信呼叫实机恢复验证，无需更新小程序。切换后用访客身份重新发起微信通话，确认设备收到来电并能接通。
2. 按请求时间检查 `voip-server` 日志中 `voip notify rejected` 的 `stage` 和 `reason`。上述写入失败对应 `authorize_room` 和 `dependency_error`。其他授权依赖故障、回调去重失败、TiRTC 令牌获取或 MQTT 下发失败也可返回该错误码。

### 2.5 MQTT 与 TiRTC 凭据

两者都在 Admin 安装完成后配置，此处只需提前准备，均没有可运行默认值。

| Broker 能力 | 部署要求 |
|---|---|
| MQTT 协议 | 业务服务的客户端默认使用 MQTT 3.1.1。Broker 须在该协议下支持 QoS 1 发布与订阅、通配订阅和 `$share` 共享订阅 |
| 在线事件 | Broker 须发布 Device 使用的 EMQX 格式 `$SYS` `connected` 事件，见[设备在线状态消费与升级验收](#设备在线状态消费与升级验收) |
| 认证与授权 | 设备使用 JWT，业务服务使用专用账号。按身份配置 Topic ACL，公网设备接入须启用 TLS。见[设备 MQTT 认证与授权](#设备-mqtt-认证与授权) |
| HTTP 管理接口 | [EMQX v5 HTTP 管理接口](#device-broker-api)用于在线状态自动核对，Device 单实例可选配，多实例部署必须配置 |

EMQX 5.8.9 用于本地两容器联调。项目未声明统一的 Broker 产品最低版本，选用其他版本或产品时按上表逐项验收。

- **MQTT**：Device、User、VoIP、Call、Recognition 各用一套。
  - Username 模式结合进程的 `SERVICE_INSTANCE_ID` 生成实际 ClientID。
  - 固定 ClientID 不能由多个服务或副本共用。
  - 使用 `mqtts://` 时，应用服务器的系统信任库须能验证 Broker 证书链。
  - 启动预检验证 Broker 连接认证。Device 还验证必需共享订阅的授权，预检使用临时会话且不写 Redis。预检失败时服务保持停止。
- **TiRTC**：App ID、Access Key ID 和 Secret Key ID。User、VoIP、AI、Call 启动前要求该配置已由 Admin 发布。

## 3. 首次安装

### 3.1 下载并运行安装脚本

以下命令只下载首次安装入口，脚本再把完整仓库克隆到 `/opt/thing-connect/xiaotai-server`：

```bash
(
  set -Eeuo pipefail
  curl -fsSLo /tmp/thing-connect-install.sh \
    https://raw.githubusercontent.com/tangeai/xiaotai-server/main/thing-connect/scripts/install.sh
  bash -n /tmp/thing-connect-install.sh
  chmod 0755 /tmp/thing-connect-install.sh
  sudo env \
    PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin \
    /tmp/thing-connect-install.sh
)
```

选择安装版本：

| `RELEASE_TAG` | 安装的源码 | 适用场景 |
|---|---|---|
| 不设置（默认） | `main` 分支最新提交，包含待发布改动 | 开发、集成验证，或需要最新修复的生产环境 |
| 设为 tag 名，如 `v1.10.1` | 该 tag 指向的提交 | 生产固定在稳定版本 |

只修改脚本下载 URL 不能固定源码版本，必须通过 `RELEASE_TAG` 指定。

| 场景 | 做法 |
|---|---|
| 工具链在其他目录 | 显式加入上述受控 `PATH`，不要把未经检查的用户 `PATH` 整体传给 `sudo` |
| 固定稳定版本 | 设置 `RELEASE_TAG=<tag>` |
| 私有镜像仓库或自定义目录 | 使用 `REPO_URL`、`DEPLOY_ROOT` 环境变量，不要修改脚本 |
| Ubuntu 缺少工具 | 加 `--install-deps`，安装缺少的基础工具及 Go、Node Snap。已有 Snap 工具链保留，版本不符合要求时按报错升级；MySQL、Redis 和第三方账号仍需提前准备 |

```bash
# 安装稳定版 tag
sudo env \
  PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin \
  RELEASE_TAG=v1.10.1 \
  /tmp/thing-connect-install.sh

# 私有仓库或自定义目录
sudo env \
  PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin \
  REPO_URL=git@example.com:team/xiaotai-server.git \
  DEPLOY_ROOT=/opt/thing-connect \
  /tmp/thing-connect-install.sh

# 自动准备工具链
sudo env \
  PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin \
  /tmp/thing-connect-install.sh --install-deps
```

`install.sh` 依次执行：

1. 取得部署锁，检查工具链版本、安装状态和安装端口；未完成的安装进入[恢复流程](#33-安装中断与恢复)。
2. 克隆仓库，或更新已有的干净工作树：默认检出跟踪 `origin/main` 的本地 `main` 并快进到远端提交；即使镜像默认分支不同，或上次安装停在 tag，也按此规则选取。若本地 `main` 有未推送提交或上游错误，安装停止。设置 `RELEASE_TAG` 时检出该 tag。
3. 按服务清单完整构建所有服务和 Web 静态资源。
4. 发布首次运行所需的二进制、静态资源、服务清单和本地服务脚本。
5. 生成只显示一次的安装令牌，通过本地启动脚本启动 Admin 安装模式。

脚本不配置反向代理、HTTPS、开机自启或日志轮转，也不复制示例配置。

### 3.2 完成 Web 安装

安装脚本和本地控制脚本默认使用 `SETUP_BIND=127.0.0.1`。在服务器本机打开下方地址。远程安装时，先在自己的电脑运行 `ssh -N -L 9000:127.0.0.1:9000 用户@服务器` 并保持连接，再用本机浏览器访问同一地址。

```text
http://127.0.0.1:9000/admin/
```

> [!CAUTION]
> 仅在受信网络中需要直接访问时，先通过安全组或防火墙限制 TCP 9000 的管理员来源，再在安装及恢复命令的 `sudo env` 后加入 `SETUP_BIND=0.0.0.0` 或指定服务器内网 IPv4，浏览器使用服务器实际地址。安装页使用 HTTP，写操作需要终端输出的一次性令牌。该变量只控制安装页，正式 Admin 端口另行限制。不要把令牌发送到聊天、工单或监控系统。

安装页面依次填写：

| 顺序 | 填写内容 | 说明 |
|---|---|---|
| 1 | MySQL 主机、端口、专用数据库名、迁移账号和 DML 运行账号 | 见 [2.3](#23-准备-mysql-账号) |
| 2 | Redis 主机、端口、密码和 DB | — |
| 3 | 首个管理员账号 | 密码规则见 [2.2](#22-准备依赖和网络) |
| 4 | 统一对外访问地址、可信代理和 HTTPS Cookie | 生产环境即使稍后才配置 Nginx，也填写最终的 `https://` 地址并勾选 HTTPS Cookie；只做本机或可信内网直连验收时可留空并关闭 HTTPS Cookie。同机 Nginx 使用默认可信代理 `127.0.0.1`，不要填写 `0.0.0.0/0` |

页面不要求 MQTT、TiRTC 或业务服务选择。先执行“连接检查并生成安装计划”，核对数据库动作，再确认安装：

| 数据库状态 | 安装器行为 |
|---|---|
| 不存在 | 创建数据库并初始化表 |
| 已存在且无表 | 初始化表 |
| 本机同一操作标识的中断任务 | 只恢复该未完成任务，不接管其他数据库 |
| 其他任何已有表的数据库 | 只读识别后拒绝，不建表、迁移、补数据、清空或覆盖 |

- **失败提示**：预检或安装失败时，页面保留失败阶段、具体依赖和处理建议，无需打开浏览器开发者工具。修复地址、账号授权或 TLS 后重试。页面不显示密码、内网连接串或上游客户端原始错误，详细原因脱敏后记录在服务端日志。
- **生成的密钥**：业务服务共享的 JWT 密钥、已安装服务共享的 `internal.key`、Admin JWT 密钥和用于 TOTP 及部分动态凭据的加密密钥，以 `0600` 权限写入带摘要校验的一次性配置 revision。

### 3.3 安装中断与恢复

数据库提交和配置激活都有恢复记录。使用相同 `DEPLOY_ROOT` 再次执行安装入口：

```bash
sudo env \
  PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/snap/bin \
  /opt/thing-connect/install.sh
```

| 中断时的状态 | 安装入口的行为 |
|---|---|
| 尚未提交配置（含令牌丢失） | 复用已发布文件，停止旧安装进程，生成新令牌并恢复页面；旧令牌失效 |
| 配置已激活，安装未结束 | 启动 Admin 完成恢复。重启 Admin 也会自动对账本机同一安装任务，但不拉起业务服务；返回安装页面，输入一次性令牌完成 Admin 安装 |
| 安装已完成 | 提示使用[更新入口](#production-update) |
| 恢复文件不完整 | 保留现场并报出缺失项，不删除配置或数据库 |

> [!WARNING]
> 恢复时使用同一部署目录和数据库，不要删表、删配置、手工改写 `config-current` 或重新安装。

## 4. 安装后必须完成

### 4.1 在 Admin 发布启动必需配置

首次登录 Admin Web 时绑定 TOTP，并把恢复码离线保存。然后在配置中心发布：

| 服务 | 启动前需发布的配置 |
|---|---|
| Device（必需） | `device-server/mqtt.connection`，用于维护设备在线状态 |
| User（必需） | `common/tirtc`、`user-server/mqtt.connection` |
| AI（按需） | `common/tirtc`；角色和资源按业务需要配置 |
| VoIP（按需） | `common/tirtc`、`voip-server/mqtt.connection`；使用微信通话还需配置微信应用 |
| Call（按需） | `common/tirtc`、`call-server/mqtt.connection` |
| Recognition（按需） | `recognition-server/mqtt.connection`；使用模型能力还需配置模型 Key，见 [AI 识别服务](#ai-识别服务) |
| Push（按需） | 见[小程序设备提醒服务](#小程序设备提醒服务) |

各 MQTT 服务使用独立账号或 ClientID。未使用的可选业务无需为了启动基础服务而填写配置。

**MQTT 表单检查**

| 操作 | 行为 |
|---|---|
| 测试连接 | 用尚未发布的表单值，从 Admin 服务器检查 Broker 网络、TLS 和账号认证 |
| 测试并发布 | 先执行同样的检查，成功后才写入数据库 |

- 固定 ClientID 模式使用临时连接 ID 测试，避免挤掉正在运行的同名客户端。
- 检查失败时，页面提示 Broker 可达性、证书、凭据或来源授权问题。
- 业务服务启动预检仍会使用正式 ClientID 做最终确认。

**配置生效方式**

| 配置 | 未发布时 | 发布后 |
|---|---|---|
| MQTT、TiRTC | 没有可运行默认值，必须显式发布 | 页面标记“需重启”，执行页面给出的重启命令 |
| 普通运行时配置 | 使用后端注册表默认值 | 热加载 |

- TiRTC 只检查字段完整性和格式，业务服务启动预检再确认配置可以读取。没有既能证明凭据有效、又不产生业务副作用的通用在线测试。
- 人机验证、SMTP、[短信验证码](admin/admin-server/README.md#短信验证码)、微信应用和 AI 资源按实际需要发布。
- 服务状态页显示每个服务缺少的配置及原因；配置齐全时显示可复制的服务器启动或重启命令。Admin 只提供状态和指引，不执行主机进程命令。

> [!CAUTION]
> 固件存储、识别存储和阿里云短信的只写凭据加密保存，另有 12 项动态凭据以明文 JSON 存储在 MySQL。按[字段清单与查看权限](admin/admin-server/README.md#动态凭据存储与查看权限)核对授权，落实[部署安全基线](../SECURITY.md#deployment-baseline)。

### 4.2 在服务器预检并启动业务服务

首次安装的 `/opt/thing-connect/enabled-services` 只启用 Admin、Device、User。VoIP、AI、Call、Recognition、Push 的配置文件可以存在，但需先在 Admin 发布该业务的必需配置，再显式启用。例如启用 AI：

```bash
sudo /opt/thing-connect/service-local.sh enable ai-server
sudo /opt/thing-connect/service-local.sh start-all
curl -fsS http://127.0.0.1:9004/health/ready
```

`service-local.sh` 常用命令：

| 命令 | 作用 |
|---|---|
| `enable <服务>` | 保存启用状态，之后 `start-all` 和更新才会管理该服务 |
| `disable <服务>` | 保存停用状态并停止服务；必需服务不能停用 |
| `start-all` / `stop-all` / `status-all` | 启动、停止、查看所有已启用服务 |
| `start` / `restart thing-connect:<服务>` | 逐个启停，用于排查；`start` 不保存启用状态 |

- 没有启用清单的旧安装按已有配置启动。
- `enable` / `disable` 只作用于本地进程管理；Supervisor 部署还需同步其进程定义，避免两个管理器混用。

`start-all` 先确认 Admin readiness，再依次检查每个已启用业务服务：

1. 基础 YAML 和 Admin 启动阻断配置
2. MySQL 连接及 schema 版本
3. Redis 连接
4. 对应服务的 MQTT 账号认证

首次启动预检失败时，待启动服务保持停止，终端显示原因和处理建议。预检不执行数据库迁移，也不修改业务数据。

逐个启动示例：

```bash
sudo /opt/thing-connect/service-local.sh start thing-connect:device-server
sudo /opt/thing-connect/service-local.sh start thing-connect:user-server
# 需要多人对讲时，先完成 Call 配置，再启用和启动：
sudo /opt/thing-connect/service-local.sh enable call-server
sudo /opt/thing-connect/service-local.sh start thing-connect:call-server
```

启动后检查进程和已启用服务的直接端口：

```bash
(
  set -Eeuo pipefail
  sudo /opt/thing-connect/service-local.sh status-all
  curl -fsS http://127.0.0.1:9000/health/ready
  curl -fsS http://127.0.0.1:9001/health/ready
  curl -fsS http://127.0.0.1:9002/health/ready
)
```

`/health/live` 只表示进程存活；`/health/ready` 才表示必需依赖和数据库版本满足要求。

本机直接入口（从其他电脑验收时把 `127.0.0.1` 替换为服务器实际 IP）：

| 入口 | 地址 |
|---|---|
| Admin Web | `http://127.0.0.1:9000/admin/` |
| 用户 H5 | `http://127.0.0.1:9002/` |
| Device API | `http://127.0.0.1:9001/v1/device`，按 API Reference 调用具体接口 |
| VoIP、AI、Call API | 端口分别为 9003、9004、9005 |
| Recognition、Push API | 端口分别为 9006、9007 |

`service-local.sh` 显示的状态：

| 状态 | 含义与处理 |
|---|---|
| `RUNNING` | 服务已通过进程存活检查，不代表就绪 |
| `STARTING` | 守护脚本存在，但服务尚未开始监听 |
| `CONFLICT` | 检测到历史遗留的多个守护进程；先执行对应服务的 `stop`，再检查端口和日志 |

同一服务的守护进程使用独占锁；PID 文件丢失时，脚本扫描并接管原守护进程，不会再启动一份。

该脚本适用于首次验收、故障排查和未接入独立进程管理器时的本机运行，不注册开机服务，也不提供日志轮转，长期运行见 [4.3](#43-可选接入生产进程托管)。

### 4.3 可选：接入生产进程托管

可以继续用 `service-local.sh` 管理服务，更新脚本会自动停启和验收。需要开机自启、集中日志时，再接入 systemd、Supervisor、容器平台或其他编排系统。托管配置须满足：

- **切换**：先执行 `sudo /opt/thing-connect/service-local.sh stop-all`，确认本地脚本管理的进程已停止，再启动新的进程管理器。同一服务的同一实例不能被两个进程管理器同时拉起。
- **启动顺序**：Admin 先启动并达到 `/health/ready`，再预检并启动已启用的业务服务。
- **配置**：每个进程使用安装器生成的 `config-current/<service>/config.yaml`，不要复制或手工拆分配置 revision。
- **实例 ID**：每个进程设置稳定且唯一的 `SERVICE_INSTANCE_ID`；Username MQTT 模式依赖它生成不冲突的 ClientID。
- **多实例**：除 Admin 外的业务服务可以运行多个实例，见[业务服务多实例](#multi-instance)。
- **停止**：发送 `SIGTERM` 并留出后台投递的收尾时间。等待超时后强制终止进程可能中断投递。
  - [Supervisor 模板](deploy/supervisor/thing-connect.supervisor.conf) 的 `stopwaitsecs` 和 [Docker Compose](../deploy/docker/docker-compose.yml) 的 `stop_grace_period` 均为 User 留出 50 秒、Recognition 260 秒（覆盖最长 240 秒的摘要调用及结果写回）、Push 30 秒。自定义部署时请核对这些等待时间。
  - [service-local.sh](scripts/service-local.sh) 对 User 和 Recognition 的主实例及多实例分别等待 50 秒和 260 秒。`push-server` 及其多实例（如 `push-server-2`）使用默认的 15 秒，超时后脚本向仍在运行的进程或进程组发送 `SIGKILL`。
- **健康检查**：对全部业务服务执行 readiness 检查；`/health/live` 不能替代 `/health/ready`。
- **运维职责**：部署环境负责异常重启、开机自启、日志收集和日志轮转。
- **运行账号**：首次 Web 安装沿用本地进程管理，需要写入安装状态和激活配置。Supervisor 模板中的服务使用独立账号 `thingconnect`，切换步骤如下。

#### Supervisor 账号与权限

1. 安装主机需有 `python3`、`passwd` 和 `util-linux`。首次安装脚本创建无登录 shell、无家目录的系统账号及同名专用组。已有同名账号须为非特权系统账号，不能共享主组或加入附加组。
2. 完成 Web 安装。已有 root 托管的部署先保留原 Supervisor 配置并按[生产更新流程](#production-update)升级到包含权限工具和官网目录支持的版本。备份原配置和目录权限，记录原 `www` 链接目标。停止原进程管理器中的所有实例，在磁盘上将 Supervisor 模板配置为 `user=thingconnect`，暂不加载。保持 supervisord 可查询，避免两个管理器并行启动。
3. 执行 `sudo /opt/thing-connect/deploy-prod.sh prepare-supervisor`。脚本通过 `supervisorctl status`、`pid` 和 `/proc` 核对同组实例，仍有 root 进程或身份不明时停止。仅该命令移交写目录，普通 Supervisor 更新、启动和重启要求已完成切换。脚本使用匹配版本源码中的 `scripts/supervisor-access.py`，可重复执行。若发现 root 遗留的 `public-site/.www.lock`，先停用全部实例并确认无进程持锁，再备份移走该文件并复查任务目录。部署根目录和日志目录由 root 持有，其他账号不可写。确认账号能遍历部署路径，定制的任务目录下 `imports`、`results` 可读写，外部数据目录可读。遇到同名账号冲突、异常链接或非标准路径时，先核对属主和权限再重试，切勿递归更改整个部署目录属主。
4. 按已启用服务裁剪 [Supervisor 模板](deploy/supervisor/thing-connect.supervisor.conf) 和组成员，所有实例保留 `user=thingconnect`。发布脚本不替换系统中的 Supervisor 配置。由 root 运行的 Supervisor 打开和轮转 `logs/` 下的输出日志。执行 `sudo supervisorctl reread` 和 `sudo supervisorctl update`，按上方启动顺序核对进程用户、就绪探针、官网、图片和导入导出。
5. 发布或自动回滚时，脚本为该组恢复程序、静态文件及默认 IP 库的读取权限。直接配置及激活 revision 中的配置由 root 持有，权限为 `0640`。默认写入范围为 `admin-server/var/admin-jobs/{imports,results}`、`var/board-images` 和 `public-site`。安装状态和外部地图只读。自定义目录及非标准授权由运维维护。
6. 如需退回旧版 root 托管，先停止所有实例。仅在数据库兼容时恢复匹配的程序、运维脚本、原目录权限与 Supervisor 配置。恢复备份中的 `www` 链接或原先无链接的状态，保留 `public-site` 和任务数据。仅当 `www` 的链接文本为 `public-site/www` 时使用专用官网目录。按上方顺序启动并复查就绪状态。数据库已变化时遵循[生产更新流程](#production-update)的回滚限制。

<a id="multi-instance"></a>

#### 业务服务多实例

Device、User、VoIP、AI、Call、Recognition 和 Push 七个业务服务可以各自运行多个实例分担请求并互为备份；Admin 只运行一个实例。`service-local.sh` 支持本机多实例，见[本机多实例联调](deployment-local.md#本机多实例联调)；生产也可使用 Supervisor 或其他进程管理器。

| 条件 | 要求 |
|---|---|
| MQTT 认证 | 连接 MQTT 的服务在 Admin 中把 `<服务>/mqtt.connection` 设为 Username 认证。ClientID 认证使用固定 ClientID，多个实例互相挤掉连接，只能单实例运行 |
| 实例 ID 与端口 | 每个实例的 `SERVICE_INSTANCE_ID` 和 HTTP 端口不能重复。同一服务的实例共用一个 `config.yaml`，用环境变量 `THING_CONNECT_HTTP_PORT` 覆盖 `server.http_port` |
| 连接预算 | 按全部实例重新核算 [MySQL 连接预算](#mysql-连接预算)：总量为各服务“实例数 × `max_open_conns`”之和。Redis 同样按实例数估算客户端连接 |
| 公网分发 | 经 Nginx 分发，每个服务的 upstream 列出全部实例 |
| 内部调用 | 运行多个 AI、VoIP 或 Call 实例时，User 调用其内部接口也要负载均衡，见下文“内网入口” |
| 跨主机部署 | 所有机器启用 NTP 时钟同步。Admin 上传的开发板图片保存在 Admin 部署根目录的 `var/board-images`，网关将 `/v1/board-images/` 转至 Admin；多个 Admin 实例之间共享此目录 |

> [!NOTE]
> 同机多实例只分担进程故障，不等于高可用。

**重复实例 ID**：MQTT ClientID 由 Username 和实例 ID 组成，两个进程使用同一实例 ID 时，后连接的进程会挤掉前一个。服务状态通过心跳发现同一 ID 的另一个运行中进程，把该实例的 `instance_id` 依赖标为 `unhealthy` 并写错误日志，两个进程都会降级；为其中一个改用唯一 ID 并重启后恢复。该检查要求各主机时钟同步，且不摘除 HTTP readiness。

**内网入口**：启用 [Nginx 模板](deploy/nginx/thing-connect.nginx.conf)中注释掉的内网入口（只监听 `127.0.0.1:9100`，只转发 `/v1/{ai,voip,call}/internal/`），把 `config-current/user-server/config.yaml` 中的 `ai.server_url`、`voip.server_url`、`call.server_url` 改为 `http://127.0.0.1:9100`，然后重启 User。内网入口不得开放到公网，`internal.key` 不变。

**用 Supervisor 增加实例**：

1. [Supervisor 模板](deploy/supervisor/thing-connect.supervisor.conf)中注释掉的 `device-server-2`、`user-server-2` 是第二个实例的写法。端口约定为主实例端口加 10：

   | Device | User | VoIP | AI | Call | Recognition | Push |
   |---:|---:|---:|---:|---:|---:|---:|
   | 9011 | 9012 | 9013 | 9014 | 9015 | 9016 | 9017 |

2. 取消注释并修改程序名、目录、实例 ID 和端口，保留原程序的 `priority`，把新程序加入 `[group:thing-connect]` 的 `programs`。
3. 执行 `sudo supervisorctl reread && sudo supervisorctl update`。
4. 在 [Nginx 模板](deploy/nginx/thing-connect.nginx.conf)对应 upstream 中加入 `server 127.0.0.1:<端口> max_fails=0;`，重新加载 Nginx。已停止的实例拒绝连接时，Nginx 把请求转给下一个实例。

> [!WARNING]
> 每个 `server` 都须保留 `max_fails=0`。Nginx 默认在一次连接失败后把该实例排除 10 秒；刚重启完的实例仍被排除时再重启下一台，upstream 没有可用实例，请求返回 502。

**`deploy-prod.sh` 的多实例行为**：

- 把 Supervisor 组中名为 `<服务>-<数字>` 的程序识别为该服务的额外实例。
- 启动或重启业务服务前预检必填配置和依赖；多实例服务按清单数量预检 MQTT 配置，按进程环境中的 `THING_CONNECT_HTTP_PORT` 检查各自的 `/health/ready`。
- `restart` 逐台重启：上一台通过 readiness 后才重启下一台，其余实例继续服务。
- `update` 先停止全部服务再迁移和发布，避免新旧二进制在同一数据库结构上混跑。

**VoIP 微信凭据刷新**：VoIP 使用微信稳定版接口凭据。

- 微信拒绝缓存的 token 时，实例先读取微信当前凭据；仍是被拒的值时，通过 Redis 键 `voip:wechat:refresh:<appid>`（TTL 30 秒，不保存 token）协调同一 AppID 的强制刷新，所有实例合计每 30 秒最多一次。
- 被拒的 token 在本实例 2 小时内停用；业务调用最多重试一次。
- 刷新失败期间，各实例按 1～5 秒退避重新读取微信当前凭据，相关接口返回微信接口调用失败，取得新 token 后自动恢复。
- 重置 AppSecret 后，先在 Admin 发布新的密钥。

**验收**：在 Broker 客户端列表确认每个实例各有一个连接且保持在线，ClientID 互不相同；逐个重启实例期间，经 Nginx 的请求不出现 502 或连接失败。

### 4.4 可选：配置 Nginx 单一入口

直接端口已经可用，Nginx 不是首次安装条件。需要域名、统一 80 端口或对公网隔离内部路由时再安装：

```bash
(
  set -Eeuo pipefail
  export THING_DOMAIN=thing.example.com
  [ "$THING_DOMAIN" != "thing.example.com" ] || {
    echo "请先替换 THING_DOMAIN" >&2
    exit 1
  }
  sudo apt-get update
  sudo apt-get install -y nginx
  cd /opt/thing-connect/xiaotai-server/thing-connect
  sudo install -m 0644 deploy/nginx/thing-connect.nginx.conf \
    /etc/nginx/conf.d/thing-connect.conf
  sudo sed -i "s/thing\.example\.com/$THING_DOMAIN/g" \
    /etc/nginx/conf.d/thing-connect.conf
  sudo nginx -t
  sudo systemctl enable --now nginx
  sudo systemctl reload nginx
)
```

[Nginx 模板](deploy/nginx/thing-connect.nginx.conf)使用一套公网入口分发请求：

| 路径 | 去向 |
|---|---|
| `/`、`/boards`、开发板详情、指南及 `/site-assets/` 等[官网路径](#官网公开页面) | 从部署根目录的 `www` 读取；首页文件不可读时，`/` 回退到用户入口 |
| `/v1/boards`、`/v1/boards/*`、`/v1/board-images/*` | Admin 公开开发板接口 |
| `/admin/`、`/v1/admin/` | Admin；转发时保留完整路径（`proxy_pass http://admin_server;`） |
| 各业务 API | 对应业务服务 |
| 其他路径 | User H5 |
| 所有内部接口 | 明确拒绝，不向公网代理 |

- 生产站点的 Nginx 配置由运维维护。升级现有站点时，将模板路由合入实际生效的域名配置，保留域名、TLS 和实例地址，再校验并重载 Nginx。
- 直连时设置 `server.trusted_proxies: []`。反向代理部署只填写实际代理 IP 或 CIDR，同机 Nginx 通常使用 `127.0.0.1`。安装与启动均拒绝 IPv4、IPv6 的任意 `/0` 网段。确认代理正确设置客户端来源头，用发码日志的 `client_ip` 核对真实客户端地址，避免所有请求共用代理 IP 额度。
- 模板只监听 80，不申请或管理证书。已有证书时自行增加 443、证书路径和 HTTP 跳转，再执行 `sudo nginx -t && sudo systemctl reload nginx`。
- 安装页面填写的统一对外访问地址和 HTTPS Cookie 必须与最终入口一致，不能只改 Nginx。

> [!WARNING]
> HTTP 明文传输管理员登录信息和会话 Cookie。公网生产环境应在 Nginx 或上游负载均衡器启用 HTTPS。

### 4.5 完成安全与运维收尾

正式开放服务前逐项确认：

- [ ] 公网只开放反向代理入口和确有需要的 MQTT TLS 设备接入端口；MySQL、Redis、Broker 管理端口、应用服务直连端口和各服务内部接口不直接暴露公网。
- [ ] 公网入口启用 HTTPS，Admin 配置中的 `cookie_secure` 与实际协议一致。
- [ ] 安装期间使用过的临时令牌、高权限数据库凭据和初始密码不进入聊天、工单、Shell 历史或监控；发生暴露时立即轮换。
- [ ] `config-releases`、`config-current`、`var/installer`、Admin 任务目录和数据库备份只允许受信运维账号读取。
- [ ] 定期加密备份 MySQL 数据、激活配置和安装状态。将 Admin 加密密钥及其 ID 与数据库备份分开保管，并在隔离环境[验证恢复](admin/admin-server/README.md#加密密钥与恢复)。
- [ ] 监控全部服务的 `/health/ready`、进程重启次数、磁盘空间、MySQL/Redis/MQTT 可用性，并配置日志收集和轮转。
- [ ] 使用非管理员账号完成一次用户注册、设备接入和已启用业务能力的端到端验收，不能只以进程存活作为安装完成标准。

完成以上检查后，首次安装流程结束。

<a id="production-update"></a>

### 4.6 版本更新与数据库升级

**强制解绑升级顺序**。滚动升级时暂停 Admin 强制解绑操作，保留原 Admin 提供启动配置。先升级全部 `user-server`，确认各实例就绪且从内网不带密钥 POST `/v1/internal/devices/force-unbind` 返回 403，再升级 `admin-server`。旧 Admin 严格校验配置字段，请在切换到新版 Admin 时才设置 `user_internal_url`（默认 `http://127.0.0.1:9002`）。多实例使用内网负载均衡地址，所有 User 实例的清理目标应保持一致。

整站停机更新时保持既定启动依赖，等所有 User 实例和 Admin 都完成切换再开放强制解绑。核对两端 `internal.key` 一致、公网同路径返回 404，并检查[存量解绑清理任务](#unbind-cleanup)。

首次安装使用 `install.sh`；已有环境使用 `deploy-prod.sh update`。使用前先核对生产目录、已启用服务和进程托管方式符合脚本约定；自建目录或其他编排系统按下文的备份、迁移、启动及就绪检查顺序适配。

> [!WARNING]
> **Call 在支持与不支持房间固定校验要求的版本之间升级或回退时，禁止新旧实例混跑。** 在夜间维护窗口先按[设备互呼隔离切换](#call-cutover)停新呼叫、排空并隔离原版本，再更换整组 Call。下列通用更新、重启和自动恢复流程均不能代替这些检查。

<a id="call-cutover"></a>

#### 设备互呼隔离切换

建房或接听时确定的连接校验要求随房间保存。旧 Call 不读取该要求，也不能为所有历史房间保留依据。主叫撤下能力后，旧实例可能接受缺少校验的重试，新实例也无法还原没有记录和有效凭据的历史要求。因此禁止按实例滚动、灰度分流或跨版本接续房间。

1. **封住建房入口。** 清点所有站点、内外网负载均衡、服务发现、直连端口和备用入口，记录每台 Call 的地址、PID、版本和托管方式。仅对设备互呼的新建请求 `POST /v1/call/request` 暂停准入，覆盖路径重写、尾斜杠、旧连接及代理重试。逐入口用无业务凭证的探测确认命中维护规则且未转发，核对旧代理进程已退出。直连流量须受同等控制。保留原版本处理已有房间的接听 `POST /v1/call/device/info`（`purpose=call`）、连接认领、查询、拒绝、取消和挂断。不要提前关闭整个 `/v1/call/`。
2. **核实房间和在途请求均清零。** 先确认原建房请求全部完成，按下方方法检查 Redis，等已有房间正常结束或自然过期。房间及锁归零后再封接听入口。逐入口、逐实例核对两个 POST 的转发队列、重试队列和在途数均为零，复查 Redis。全程保持封锁。入口未全覆盖、请求无法追踪、数据缺失或窗口内未排空时停止切换，保留原组处理存量，禁止强删键或缩短过期时间。
3. **摘流并停止全部原实例。** 从所有后端池、服务发现和备用路由摘除，排除存量连接，暂停自动重启、扩缩容、故障拉起和自动回滚。按实际托管方式逐机停完 Call，用 `service-local.sh status-all`、`supervisorctl status` 或容器清单核对，再用进程清单和 `ss -ltnp` 核对原 PID、监听端口及后端成员，复扫房间和锁。任一旧实例仍可接流量或被重新拉起时不得启动目标组。共享 Call 进程的多人对讲在停机期间也会受影响。
4. **整组启用目标版本。** 只启动目标 Call。逐实例比对 `sha256sum /proc/<PID>/exe` 与目标制品摘要，容器核对运行镜像 ID 与目标镜像。直连各实例确认 `/health/live`、`/health/ready` 成功，核对 MySQL、Redis、MQTT 和通知积压。仅向受控验收设备开放目标组，按[设备互呼](device-call.md)验证建房、接听、重试、同一连接重复认领、换连接拒绝和挂断清理。新版还须验证要求校验的房间拒绝缺少校验的重试。验收后关闭验收通道，复核房间、锁、在途请求清零，所有后端和拉起模板均指向目标版本，方可恢复接听、新建入口及自动托管。失败时保持隔离。
5. **回退也须排空。** 包括受控验收期间的回退，先关闭全部新建入口，由新版处理完已有房间，按步骤 2 确认清零，再摘流、隔离并停完所有新版。确认数据库与配置允许回退后才可整组启动旧版，按步骤 4 核验版本、健康和旧版支持的通话流程再放行。旧版不能保证房间校验要求持续有效，不能接受该限制时保持隔离。禁止自动恢复旧实例接手新版房间。

**排空核验方法**

- 以 Call 实际使用的 Redis 主库和 DB 为准。用只读连接分别执行 `SCAN 0 MATCH room:d_roomid_* COUNT 200` 和 `SCAN 0 MATCH room:lock:* COUNT 200`，每次带返回游标继续到 0，空页也要继续。
- 对去重结果用 `TYPE` 区分房间主键 `room:d_roomid_<32位十六进制串>`（hash，用 `HGET <键> status` 核对 `active`、`answered`）和辅助键 `:answered`、`:rejected_by`。锁为 string，值是房间 ID。用 `PTTL <键>` 看实际剩余毫秒，-2 表示键已消失，-1 或异常类型须排查。期限见[设备互呼房间策略](#设备互呼房间策略)。
- 封流后连续两次完整扫描确认房间与锁均为零，残留辅助键须查明原因。不要用 MySQL 多人对讲表 `call_rooms`、连接凭据或通知队列推算设备互呼房间数。
- 结合全链路请求开始与结束记录或代理的逐路由活动请求统计，核对已转发请求的服务端完成情况。客户端断开、代理超时或重试时，须另外核对原请求在服务端已结束。核对每台 Call 封流后连续更新的服务状态，两个 POST 同属 `request_write_active`，该采样值应归零。它还包含其他写请求，不能单独证明排空。检查 `call_notification_backlog_measured_at_ms` 持续更新、`call_notification_pending` 归零及 `call_notification_outbox` 健康。只有访问日志完成行、一次零值或过期心跳时不能放行。
- 此窗口只针对 Call。整站 `update`、Compose `down` 会影响其他服务，不能用于仅 Call 的停机窗口。按现有托管方式单独更换 Call 制品并保留入口控制。若还需整站更新或数据库迁移，另行安排相应窗口，确保脚本的自动启动或失败恢复不会绕过隔离。

#### 设备互呼房间策略

在 Admin 的 `call-server` 命名空间发布 `call.room_policy`，运行中生效。未发布时读取 Call YAML 的 `service` 同名字段。已发布的配置只含 `room_ttl_hours` 时，其余两项采用下表默认值。

| 整数字段 | 默认值 | 范围与生效时机 |
|---|---|---|
| `ring_ttl_seconds` | 90 | 15–600 秒，须短于通话上限。建房时设置房间、主叫锁及预拒接集合期限 |
| `room_ttl_hours` | 12 | 至少 1 小时。首次接听时为房间、双方锁和接听记录设置期限，删除拒接集合。重复接听不续期 |
| `offline_grace_seconds` | 60 | 15–3600 秒，设为 0 关闭离线回收。检查已接听房间时，双方按各自首次观测到的离线时间计时，恢复在线即清除对应计时 |

`call:rooms:active` 是按 Redis 时钟调度的有序集合，成员为房间 ID，分数为下次检查的 Unix 毫秒时间。每实例每 5 秒检查最多 64 间，单轮超时 10 秒。释放时移除成员，自然过期的成员在检查时清理，不能按集合大小判断是否排空。

任一方连续离线达到宽限期时释放房间和双方锁。设备在线记录有 150 秒有效期，宽限期从观测到记录缺失或为空时开始计算。MQTT 断连、Device 在线状态覆盖不足或 Redis 查询失败时暂停回收。查看服务状态中的 `call_rooms_reclaimed_total` 和 `call_reap_skipped_total`，跳过次数持续增长时检查 Call 的 MQTT、Redis 和 Device 的在线状态上报。

#### 选择发布版本

| `RELEASE_TAG` | 发布目标 | 源码要求 |
|---|---|---|
| 不设置（默认） | `origin/main` 最新提交 | 干净的本地 `main` 跟踪 `origin/main`，`update` 拉取并快进。功能分支、错误上游、领先或分叉的提交会阻止发布；上次按 tag 发布留下的 tag 检出会自动切回 `main` |
| 设为 tag 名 | 该 tag 指向的提交 | 工作区干净；`update` 从 `origin` 获取该 tag 并检出。本地同名 tag 与远端指向不同提交时拒绝发布 |

```bash
# 发布 origin/main
sudo /opt/thing-connect/deploy-prod.sh update
```

**固定 tag 发布**。先执行 `sudo /opt/thing-connect/deploy-prod.sh help`。帮助中有 `RELEASE_TAG` 时，可以直接运行：

```bash
sudo env RELEASE_TAG=v1.10.1 /opt/thing-connect/deploy-prod.sh update
```

旧控制脚本会忽略 `RELEASE_TAG`。若帮助中没有该参数，先从部署仓库的受信任 `origin/main` 取出支持它的控制脚本。以下命令适用于已有安装；自定义或旧版安装请按实际路径填写部署目录和源码目录。

```bash
sudo bash -eu -o pipefail <<'DEPLOY'
export DEPLOY_ROOT=/opt/thing-connect
repo="$DEPLOY_ROOT/xiaotai-server"
export REPO_PATH="$repo" RELEASE_TAG=v1.10.1
controller=$(mktemp)
trap 'rm -f -- "$controller"' EXIT
git -C "$repo" fetch origin refs/heads/main:refs/remotes/origin/main
git -C "$repo" show refs/remotes/origin/main:thing-connect/scripts/deploy-prod.sh >"$controller"
bash -n "$controller"
bash "$controller" help | grep -F RELEASE_TAG >/dev/null || { echo '该控制脚本不支持按 tag 发布' >&2; exit 1; }
bash "$controller" pull
test "$(git -C "$repo" rev-parse HEAD)" = "$(git -C "$repo" rev-parse --verify "refs/tags/$RELEASE_TAG^{commit}")"
bash "$controller" update
DEPLOY
```

- 独立执行 `build`、`deploy` 或 `migrate` 时，须使用与 `update` 相同的 `RELEASE_TAG`，源码须与发布目标一致；发布文件和执行迁移前还会校验构建标记。
- 选择比当前数据库 schema 更旧的 tag 时，只读迁移检查发现数据库版本高于程序并停止发布；不能用 tag 回滚已执行的迁移。
- 发布完成后，部署目录里的控制脚本来自目标版本。若目标版本使用旧控制脚本，下次固定 tag 发布仍按上面的旧环境步骤操作。要回到 `main`，可在同一示例中将 `RELEASE_TAG` 设为空，并将核对目标从 `refs/tags/$RELEASE_TAG^{commit}` 改为 `refs/remotes/origin/main`。

```mermaid
flowchart TD
    A["取得部署锁，拉取 origin/main 或 RELEASE_TAG"] --> B{"commit 与服务集合未变<br/>且配置齐全？"}
    B -->|"是，且未设 FORCE_UPDATE"| Z["输出版本一致，结束"]
    B -->|"否"| C["构建全部服务，补齐缺失配置"]
    C --> D{"基础配置校验通过？"}
    D -->|"否"| K["停止发布，原服务保持运行"]
    D -->|"是"| E["只读检查数据库所有权、结构和待迁移版本"]
    E --> F{"有待执行迁移？"}
    F -->|"否"| G{"新版 Admin 预检<br/>必填配置与依赖"}
    G -->|"失败"| K
    G -->|"通过"| H["停服，备份文件，发布"]
    F -->|"是"| I{"迁移配置与已验证备份齐全？"}
    I -->|"否"| K
    I -->|"是"| J["停服，备份文件，迁移，发布"]
    J --> J2["依赖预检"]
    H --> L["Admin 优先启动，检查 readiness"]
    J2 --> L
    L --> M{"有新增必填配置未完成？"}
    M -->|"是"| N["配置阶段，退出码 78"]
    M -->|"否"| O["记录发布成功"]
```

#### 核对发布版本

在 Admin 查看程序版本、Git 提交号和构建时间。配置修订号 `rN` 表示动态配置的发布次数，与程序版本无关。

| 构建来源 | 版本标记 |
|---|---|
| 指定版本 | `BUILD_VERSION=v1.2.3 ./build.sh` 为同一批服务设置统一版本 |
| Git 工作区 | 默认取 `git describe --tags --dirty`：标签提交显示标签名，后续提交显示标签、提交数和短提交号；有未提交修改时带 `-dirty`，安装和生产发布要求清理改动后重新构建 |
| 仓库无标签 | 使用 UTC 构建时间，Admin 按浏览器时区展示。历史程序未记录构建时间时按提交号核对 |
| 本地联调 | `deploy-local.sh` 从本地源码仓库获取版本和提交号 |

#### 是否执行完整更新

完整发布成功后，脚本在部署根目录原子记录 Git commit 和已安装服务集合。再次更新时先快进拉取源码，再判断：

| 当前状态 | 处理方式 |
|---|---|
| commit 和服务集合都没变化，且所有服务已有配置 | 输出“当前已发布版本与待发布版本一致”，直接结束 |
| 首次使用发布工具，或发布状态缺失、损坏 | 完整更新 |
| 已安装服务集合发生变化 | 完整更新 |
| 辅助发布文件没有完整刷新 | 完整更新 |
| 相同 commit 下缺少服务配置 | 完整更新，补齐配置 |

- 直接结束时，不检查 Supervisor 或停服状态，也不安装依赖、构建、备份、检查数据库或重启服务。
- 脚本不根据目录时间或运行中的进程猜测发布版本。
- 需要在同一 commit 下重新构建或修复发布文件时显式执行：

  ```bash
  sudo env FORCE_UPDATE=1 /opt/thing-connect/deploy-prod.sh update
  ```

#### 完整更新步骤

1. **构建与配置补齐**：取得部署锁并拉取发布目标，重新加载新版本服务清单，构建全部服务，为已启用服务创建部署目录。缺少 `config.yaml` 时复制该服务的 `config.yaml.example`，权限设为 600；已有独立配置或激活配置包保持不变。模板仍含必填占位值时校验停止发布，此时不替换运行中的程序、不执行迁移；填写实际生产配置后重新执行 `update`。高级 `build` 命令同样在完整构建成功后准备目录和缺失配置。
2. **只读检查**：重新检查服务托管清单，再检查数据库所有权、完整结构和待迁移版本。优先使用显式 `MIGRATION_CONFIG` 或已有 `admin-server/migration-config.yaml`；未配置独立迁移账号时使用 Admin 当前运行配置。只读迁移检查失败时停止发布。
3. **依赖预检**：使用新版本 Admin 程序检查已启用业务的必填动态配置和 MySQL、Redis、MQTT 连接，失败时保留原进程。无待迁移时在停服前执行；有待迁移时在迁移后、业务启动前执行。
4. **迁移**：数据库已是当前版本时输出“数据库已是当前版本”，跳过备份门槛和 DDL，代码与静态资源照常发布。存在待执行迁移时，见下文“准备数据库迁移”。
5. **发布与启动**：停服后备份当前文件，按嵌入迁移目录执行缺失的数据库版本，发布后按 Admin 优先顺序启动并检查 readiness。

迁移版本从 `core/NNN_*.sql` 和 `admin/NNN_*.sql` 自动发现，增加或修改表时不需要改安装脚本中的版本号。部署须按完整更新流程迁移并统一更新服务，不能只替换单个页面或服务；运行账号需要新表的 DML 权限。

#### 准备数据库迁移

存在待执行迁移时，脚本在停服前要求具备 DDL 权限的独立 `MIGRATION_CONFIG` 和可恢复的数据库备份。

1. 准备迁移配置。首次使用可从当前 Admin 配置复制，保留主机、端口、数据库名及其他字段，只把 `database.dsn` 中的用户名和密码改为 [2.3](#23-准备-mysql-账号) 的迁移账号：

   ```bash
   # 仅在 migration-config.yaml 尚不存在时复制，避免覆盖已有迁移凭据。
   sudo test -e /opt/thing-connect/admin-server/migration-config.yaml || \
     sudo install -m 600 /opt/thing-connect/config-current/admin-server/config.yaml \
       /opt/thing-connect/admin-server/migration-config.yaml
   sudoedit /opt/thing-connect/admin-server/migration-config.yaml
   sudo chmod 600 /opt/thing-connect/admin-server/migration-config.yaml
   ```

   - 手动部署未使用 `config-current` 时，从实际使用的 Admin `config.yaml` 复制。
   - 不要修改业务服务的运行账号，也不要把迁移配置指向其他数据库。
   - 安装页面填写的迁移密码不会自动保存成这个文件。

2. 用 `mysqldump` 生成完整备份，并在隔离 MySQL 实例完成恢复演练。

   > [!CAUTION]
   > 使用 `--databases` 生成的备份含 `CREATE DATABASE` 和 `USE`，在生产实例上导入会直接覆盖生产库。恢复演练必须在隔离实例上进行，或先改写这两行的库名。

3. 把备份绝对路径和恢复验证声明传给更新命令：

   ```bash
   sudo env \
     MIGRATION_CONFIG=/opt/thing-connect/admin-server/migration-config.yaml \
     DATABASE_BACKUP_FILE=/secure/backups/thing-connect-before-update.sql \
     DATABASE_BACKUP_RESTORE_VERIFIED=1 \
     /opt/thing-connect/deploy-prod.sh update
   ```

脚本确认备份文件存在、非空且可读，并记录 SHA-256；缺少备份或未声明恢复验证时，在执行任何 DDL 前停止。`SKIP_MIGRATIONS=1` 只适用于 DBA 已通过独立受控流程完成同一版本迁移的环境，不能用来绕过备份。

> [!WARNING]
> 数据库迁移不能随旧二进制自动回滚。schema 已变化时，不能直接启动旧版本。

#### 服务管理方式

`deploy-prod.sh` 自动识别服务管理方式，也可用 `SERVICE_MANAGER` 明确指定：

| 环境 | `SERVICE_MANAGER` | 发布方式 |
|---|---|---|
| Supervisor 中包含全部已启用服务 | `supervisor` | 发布前执行 `supervisorctl reread` 和 `supervisorctl update`；预检完成后停止服务，迁移、发布，再按 Admin 优先顺序启动并检查 readiness |
| 没有 `supervisorctl`，或没有任何 ThingConnect 条目 | `local` | 使用 `service-local.sh` 自动完成相同的停启和验收 |
| systemd、容器等外部编排 | `manual` | 要求服务事先停止且没有冲突的 Supervisor 条目；运维自行完成 stop-all、更新、start-all 和健康检查 |

- Supervisor 只配置部分已启用服务，或缺少任何已启用服务的进程定义时，在修改文件和数据库前拒绝发布。
- 手动模式、systemd、容器平台或其他编排系统也要提供等价的显式迁移、Admin 优先启动和 readiness 门槛。

#### 失败处理

| 失败阶段 | 结果 |
|---|---|
| 构建、基础配置校验、依赖连接预检 | 保留运行中的服务 |
| 停服后发布失败 | 触发文件恢复 |
| 数据库结构已变化后失败 | 整个服务组保持停止，需人工恢复数据库或确认兼容性，不能直接启动旧版本 |

#### 跨版本升级注意事项

跨越以下迁移版本时，除通用流程外还需按对应章节的顺序操作。v1.0.0 已包含 core 12 及之前的迁移；从更早的测试版升级时，先升级到 v1.0.0，并按该版本的部署指南操作。

| 迁移版本 | 涉及功能 | 操作要点 |
|---|---|---|
| core 13、core 14 | 队列首次入队时间、管理员重置邮件队列 | [队列迁移](#队列迁移) |
| core 20 | 小程序 alarm 提醒 | [小程序设备提醒服务](#小程序设备提醒服务) |
| core 21、core 22 | 设备消息订阅 | [小程序设备提醒服务](#小程序设备提醒服务) |
| core 25 | OTA 构建号 | [固件升级服务](#固件升级服务) |
| core 30 | 设备分享外键要求迁移账号具有 `REFERENCES` 权限 | [准备 MySQL 账号](#23-准备-mysql-账号) |
| core 36 | 共享 VoIP 通话撤销调度 | [调度与核实](#共享-voip-通话撤销调度) |
| core 37、core 38 | 统一 AI 识别、AI 识图预置方案与 `owner_only` 回填 | [AI 识别服务](#ai-识别服务) · [AI 识图运维与方案配置指南](image-recognition.md#发布与运维手册) |
| core 39 | 播放器硬件控制配置 | [硬件控制](device-h5-live.md#硬件控制) |

#### 升级遇到新增必填配置

新版增加了旧 Admin 无法编辑的必填配置时，`update` 进入配置阶段，退出码为 `78`，不记录完整发布成功：

| 数据库状态 | 配置阶段的行为 |
|---|---|
| 已是目标版本 | 只更新并启动新版 Admin，现有业务服务保持运行 |
| 需要迁移 | 先按正常流程停服、迁移和替换文件，再启动新版 Admin；业务配置未完成时，业务服务保持停止 |

1. 登录新版 Admin，填写、测试并发布提示的配置。MQTT 连接的 ClientID 不要与仍在运行的其他服务重复。
2. 再执行同一条 `update` 命令完成发布。

- 配置阶段不绕过业务服务的必填配置和依赖检查，也不会复制其他服务的 MQTT 身份。
- Admin 发布或就绪检查失败时执行对应回滚流程；数据库结构已变化时不自动恢复旧二进制。
- [Call 隔离切换](#call-cutover)期间禁止自动回滚。其他情况下，回滚恢复旧版本时直接启动各实例，跳过启动前的配置与依赖预检；失败原因是依赖故障时，旧版本仍能恢复运行，随后由 readiness 判定是否可用。
- 手动服务管理模式需由运维启动已更新的 Admin。
- `deploy-local.sh update` 使用相同流程；部署入口来自旧版本时，应确保它打包的本地源码包含此发布流程。
- 本地 `deploy-local.sh update` 在服务通过 readiness 后返回。需要验收设备列表时，用 `WAIT_FOR_DEVICE_LIST=1 deploy-local.sh update` 等待列表可读。没有完成 Broker 在线连接核对时，设备服务全部冷启动后，含离线设备的列表可能要等约 150 秒才可读。

<a id="deployment-recovery"></a>

### 4.7 失败后从哪里继续

| 停止位置 | 处理后继续执行 |
|---|---|
| 工具缺失、版本过低或构建失败 | 修复工具链或下载网络，重跑同一个安装/更新命令；构建日志按终端给出的路径查看 |
| 安装页面尚未完成、令牌丢失 | 使用同一目录再次执行 `install.sh`，按 [3.3](#33-安装中断与恢复) 恢复，不删表或配置 |
| 必填配置缺失（退出码 78） | 登录配置阶段提供的新版 Admin，补齐、测试并发布，再重跑 `update`；首次安装按安装流程启动 |
| MQTT 认证或依赖连接预检失败 | 检查连接地址、账号及网络，修复后重跑 `update` |
| 提示需要数据库迁移 | 准备独立迁移配置及可恢复备份，按[准备数据库迁移](#准备数据库迁移)带参数重试 |
| 数据库结构已变化后发布失败 | 保持服务停止，先恢复数据库备份或确认版本兼容性，再处理文件回滚；不能直接启动旧二进制 |
| 服务启动或 readiness 失败 | 查看 `/opt/thing-connect/logs/<服务名>.err.log` 和 `.out.log`，按错误修复；不要只凭 `RUNNING` 判断就绪 |

## 5. 按需配置与验收

### 用户 Web 语言、顶部链接与账号菜单

在 Admin 的服务配置中发布，均为全局作用域、无密钥：

| 配置 | 所在服务 | 行为 | 未发布时 |
|---|---|---|---|
| `web.language` | User、AI、Call 分别配置 | 默认语言可设为 English（海外独立站）。允许切换时，同一站点内沿用浏览器记住的手动选择；禁止切换时按当前服务的默认语言展示。下次打开页面时生效，实例应用版本在服务状态页查看 | 各服务 YAML 的 `web.language.default` 和 `web.language.allow_switch`，省略时为 `auto` 和 `true` |
| `web.navigation`（顶部导航链接） | User | 最多 3 个链接，填写名称（最多 20 个字符）和 HTTP(S) 地址（不允许包含账号密码），可调整顺序或停用。电脑端直接展示，手机端收进“相关链接”，均在新标签页打开。用户刷新设备页后生效，未配置或全部停用时不显示 | user-server YAML 的 `navigation.links`，省略时为空列表；发布空列表可显式隐藏 YAML 中的链接 |

- 语言配置不改变启动时对 Admin 的依赖。英文页面翻译界面和操作提示；邮件模板、AI 对话语言及云端资源描述需单独配置。
- `web.navigation` 支持运行时应用，revision 通过服务状态及公开导航接口观察。
- 设备页右上角头像显示账号菜单：查看当前登录邮箱、通过邮箱验证码修改密码或退出登录。登录失效后进入登录页，提示“登录状态已失效，请重新登录”。

### 官网公开页面

Nginx 从部署根目录的 `www` 提供官网。安装包中的 `admin-server/static/website` 包含生成页面所需的模板和资源。未安装官网时，根路径进入用户登录页。

1. 在 Admin 的用户服务配置中把 `web.site.public_url` 设为正式 HTTPS 根地址，并填写站点名称。
2. 使用仓库的 Nginx 模板。自定义部署目录时同步修改 `root /opt/thing-connect/www`。本地模式由 Admin 在部署根目录切换 `www` 符号链接。Supervisor 模式使用 root 持有的固定链接 `www → public-site/www`，Admin 只在 `public-site` 内切换版本。Nginx 账号需要能遍历对应目录。分机部署时让网关只读挂载生成目录及其链接目标。

   自行维护 Nginx 配置时，参考模板中的 `frame-src`。哔哩哔哩嵌入播放器在手机浏览器上会跳转到 `https://www.bilibili.com/blackboard/webplayer/mbplayer.html`，官网页面的 CSP 需要允许该地址。

| 页面 | 内容与行为 |
|---|---|
| `/` | 核心能力、体验步骤和前三块已上架开发板 |
| `/boards` | 无脚本开发板目录；原有 `/boards#<detail_slug>` 弹窗链接保持可用 |
| `/boards/<detail_slug>` | 以后台配置的详情标识为地址，展示已上架型号的适配状态和接入资源；下架后保留原地址及最后公开的内容 |
| `/getting-started`、`/faq`、`/guides/*` | 无 JavaScript 可读；常见问题的结构化数据与页面答案一致；教程为服务端 HTML，提供简体中文 |
| `/sitemap.xml` | 包含公开内容页及保留的开发板详情；未配置 `public_url` 时返回 404 |
| `/robots.txt` | 启用官网时提供 |
| 登录、设备等用户页面 | 发送 `X-Robots-Tag: noindex, nofollow` |

- 标题、描述、Open Graph 和 JSON-LD 随站名配置生成；canonical 和站点地图使用正式网址，不用请求 Host 推断。

#### 公开页面验收

部署后从仓库的 `thing-connect/` 目录运行只读验收：

```bash
python3 scripts/check-public-site.py --base-url https://你的正式域名 --json-output /tmp/public-site-check.json
```

脚本检查 robots、站点地图及其中所有地址的 HTTP 状态、canonical、标题与描述、原始 HTML 正文、JSON-LD、分享元数据，以及登录和设备页面的 noindex。失败时返回非零退出码，可接入部署后的验收任务。响应时间和字节数只用于定位单次请求，不代表 Core Web Vitals 或搜索排名。

人工验收：

- 直接获取页面 HTML，确认正文、canonical 正式域名与 JSON-LD 无需运行 JavaScript 即可读取。
- 站点地图中的每个地址返回 200，已下架型号详情返回 200，首次上架前的型号返回 404。
- 用手机和桌面浏览器验证接入指南、常见问题及开发板详情入口，以及 `/boards#<detail_slug>` 弹窗链接。

| 现象 | 排查 |
|---|---|
| `/robots.txt` 返回 404 | 检查 admin-server 的官网资源、反向代理和 CDN 规则 |
| `/sitemap.xml` 返回 404、页面缺少 canonical | 检查公开接口 `/v1/config/site` 的 `public_url`，再到 Admin 配置 `web.site.public_url`；不要用请求 Host 或猜测的域名生成正式地址 |
| 官网仍显示旧资料 | 查看 Admin 日志中的官网生成错误，检查数据库、磁盘空间和生成目录写权限。恢复后系统自动重试 |
| `/guides/*` 返回 404 | 检查 www 中对应的教程目录和 Nginx 静态路由 |

### 用户前端入口

H5 与小程序共用 `thing-connect-client` 的业务页面。运行 `./build.sh user-server` 构建用户前端。构建目录 `bin/static/` 随二进制安装到 `user-server/static/`，由 user-server 提供控制台和独立播放器。单独构建见[多端客户端说明](../thing-connect-client/README.md)。部署时注意：

- 用户页面使用同源 `/v1/*` 地址调用 AI、通话等业务服务，必须经 [Nginx 单一入口](#44-可选配置-nginx-单一入口)分发；只启动 user-server 无法访问其他服务的业务 API。
- 角色页入口为 `/agent?device_id=...`，多人对讲入口为 `/room?device_id=...`。旧入口 `/v1/ai/agent` 与 `/v1/call/group/page` 同源跳转，并传递查询参数及浏览器片段。
- 小程序内嵌页与浏览器页面使用相同入口；设备端 API 和 MQTT 协议不依赖页面构建产物。

user-server 启动时检查 `static/console/index.html` 和 `static/player/index.html`。升级前已打开旧 React 控制台的用户若遇到资源加载失败，刷新原页面即可进入当前客户端。

发布脚本在控制台和播放器的静态资源目录中保留上一版带哈希的 JS 和 CSS，供已打开的页面继续加载。同一构建重复部署会保留这些文件。反向代理和 CDN 应遵循页面入口的 `Cache-Control: no-cache`；验收时保持旧标签页打开，进入此前未访问的功能，再普通刷新并确认新版入口和登录状态。

**播放器发布与验收**

播放器使用 TiRTC Web SDK 2.5.0（build 20）。在 `thing-connect-client/` 执行 `npm run build:player` 时，Vite 按 [SDK 校验清单](../thing-connect-client/player/sdk.sha256) 校验以下三个文件。部署时将 `player/sdk/` 的内容与播放器页面一起发布到对应目录。

| `user-server/static/js/` 中的文件 | 浏览器默认请求地址 |
|---|---|
| `tirtc.es.min.js` | `/static/js/tirtc.es.min.js?v=2.5.0-20` |
| `librender.wasm` | `/static/js/librender.wasm?v2` |
| `plugin.wasm` | `/static/js/plugin.wasm?v2` |

多节点 `user-server` 滚动升级时，旧节点可能对带 `?v=2.5.0-20` 或 `?v2` 的请求返回旧文件，污染 CDN 和浏览器缓存，导致脚本与 WASM 混用、播放器连接失败。播放器静态资源须同批原子切换。若无法原子切换，切换期间须隔离新旧资源，禁止对外刷新缓存或向用户提供混版文件。

1. 预发时验证代理和 CDN 将查询串纳入缓存键，带参与无参请求分别缓存。保持 `/player` 的 `Cache-Control: no-cache`。若代理或 CDN 忽略查询串，立即停止发布。
2. 在所有节点落盘整套播放器页面、脚本和两个 WASM，逐节点确认就绪并使用同版 `thing-connect-client/player/sdk.sha256` 校验。在包含 `user-server/` 的部署根目录执行以下命令，将清单路径替换为实际绝对路径。三个文件均须显示 `OK`。

   ```bash
   (cd user-server/static/js && sha256sum -c /绝对路径/sdk.sha256)
   ```

3. 全部节点核验通过后，先刷新表中 SDK 脚本和两个 WASM 的缓存，覆盖带参、无参地址及根路径别名 `/librender.wasm`、`/plugin.wasm` 的所有查询串变体。确认各地址返回的文件与清单一致后，再刷新 `/player` 入口。
4. 在预发环境先保留旧版暖缓存打开新页面，再分别禁用和启用缓存访问播放器。核对网络响应的 SHA-256、控制台实载版本和构建号。任何节点或缓存返回的哈希、实载版本或构建号不符时，立即停止发布，排查节点和缓存键，纠正后从步骤 2 重新核验。若浏览器或小程序 WebView 仍命中旧文件，清除资源缓存并重新打开页面复验。用已发布的小程序和浏览器分别连接在线测试设备，验证画面、收听、按住说话、断线重连、返回及令牌失效后跳回登录。
5. 在预发环境演练成套升级和回退。回退时在所有节点恢复上一版页面、脚本和两个 WASM，按同样的隔离要求和步骤 1–4 使用旧版清单核验，先刷新 SDK 和 WASM，再刷新 `/player` 并复验冷暖缓存。

### 绑定引导码

| 二维码 | 载荷 | 微信入口 | 浏览器入口 |
|---|---|---|---|
| 官方小程序码 | 微信生成的图片 | 直接打开小程序 | 仅微信识别 |
| 设备分享码 | `/device-share/qr/open#<43位凭证>`，凭证仅放在片段中 | `pages/device-share/index` | `/device-share` 继承片段并领取 |
| 绑定引导码 | `/bind/qr/open`，可选查询参数 | `pages/bind/index` | `/bind` 预填后由用户确认 |

1. 部署 user-server 和 Nginx 模板。按[绑定引导入口](api-reference.md#get-bind-qr-open)检查 GET 的 302 目标。以 HEAD 返回 204 且带 `X-ThingConnect-Bind-QR: 1` 为准，模板的 GET 和不支持方法的 404 也带该头。
2. 在微信公众平台「扫普通链接二维码打开小程序」添加 `https://<H5 域名>/bind/qr/`，保留末尾斜杠，功能页面填 `pages/bind/index`。下载校验文件并保留原名与内容。
3. 常规部署将文件放在 `/opt/thing-connect/wechat-verify/bind/qr/`，Docker 使用[独立只读挂载](../deploy/docker/README.md#配置和验收)。确保 Nginx 能读取文件。官网发布会整体替换 `www/`，切勿将校验文件置于该目录。
4. 替换下方示例域名和文件名，检查校验文件返回 200、正文一致及入口响应头，再完成微信校验并发布规则。未命中规则时，微信也进入 H5。参数限制和开发者工具联调见[客户端说明](../thing-connect-client/README.md#绑定引导码)。

```sh
curl -i https://xiaotai.chat/bind/qr/MP_verify_example.txt
curl -I https://xiaotai.chat/bind/qr/open
curl -i 'https://xiaotai.chat/bind/qr/open?device_id=TIRZ00000001'
```

### 设备二维码分享

在 Admin 的「服务配置 → 用户服务 → 用户策略」发布 `user-server / user.device_share_policy`。填写 `invite_ttl_minutes`，取值为 1 至 1440 的整数分钟。没有已发布值时使用 user-server YAML 的 `device_share.invite_ttl_minutes`，默认 15 分钟。发布后检查 User 服务上报的生效 revision。变更只作用于之后生成的邀请。Admin 需要先升级至包含该配置项的版本才能发布。

代理将 `/device-share`、`/device-sharing` 和 `/v1/user/device/shares` 及 API 子路径交给 user-server。Nginx 模板在公网入口直接处理 `/device-share/qr/open`，因此 user-server 实例可滚动升级。直连 user-server 时也支持该路径。

1. 在所有公网网关启用精确路径 `/device-share/qr/open`。按[分享二维码入口](api-reference.md#get-device-share-qr-open)验证跳转。以 HEAD 返回 204 且带 `X-ThingConnect-Share-QR: 1` 为准，模板的 GET 和不支持方法的 404 也带该头。其他反向代理按同样约定处理，避免将探测和打开分配给新旧版本混合的后端。
2. 验证公网 GET、HEAD 和原领取页后，启用支持两种链接的小程序与 H5。旧小程序内的扫码入口只接受旧路径时，可以用手机相机打开 H5。旧链接继续交给原 H5 页面处理。
3. 在微信后台配置 `https://<H5 域名>/device-share/qr/`，将校验文件原样放在 `/opt/thing-connect/wechat-verify/device-share/qr/`，Docker 使用[独立只读挂载](../deploy/docker/README.md#配置和验收)。确认对应 URL 返回 200、`text/plain` 和原文件内容，再用指定版本验收普通链接跳转规则。小程序的分享网页域名由 `TARO_APP_SHARE_WEB_ORIGIN` 指定，使用新路径需要该域名允许小程序发起 request 探测。H5 使用当前站点域名。接入及本地扫码见 [H5 与微信小程序](../thing-connect-client/README.md#设备分享)。

### AI 识别服务

`recognition-server` 是独立业务服务，默认端口 9006，与 `ai-server`、`voip-server`、`call-server` 并列，统一承载环境声音检测（`audio_direct`）、AI 会议纪要（`audio_asr_llm`）与 AI 识图（`image_batch_llm`）。

| 项目 | 要求 |
|---|---|
| 部署 | 配置模板为 `recognition-server/config.yaml.example`，按 [4.6](#production-update) 补齐配置后发布 |
| 共享依赖 | 与其他业务服务使用相同 MySQL/Redis、共享 `jwt_secret` 和 `internal.key`，使用独立 MQTT 连接身份。Admin 不与业务服务共用管理员 JWT |
| 工作协程 | 在启动 YAML 顶层设置 `recognition_workers`，重启生效。`fast`（声音分析、语音合成和摘要）、`async`（异步转写提交与轮询）、`vision`（识图）按实例独立配置，各取整数 1–64，省略或填 0 时为 4。按实例数核对数据库连接池和模型并发配额 |
| Admin 配置 | 在「服务配置 → AI 识别 → 服务配置」配置 `mqtt.connection`、`recognition.models`（千问兼容接口、异步转写 `asr_base_url`、TTS 接口、主 `api_key` 及可选 AI 识图 `vision_base_url`/`vision_api_key`）及 `recognition.storage`（私有读 OSS）。只用声音检测且 `media_days=0` 时可暂不启用 OSS；启用 AI 会议纪要、AI 识图或原声留存时必须启用 `recognition.storage` |
| 运行时外部资源 | PDF 导出依赖中文字体文件（可通过环境变量 `RECOGNITION_FONT_TTF` 指定，或安装系统常用开源中文字体）。缺失时仅影响会议纪要 PDF 导出，不阻断声音检测、会议纪要与 AI 识图上传 |
| 识图与内存 | 图片方向旋正和缩放最多 2 并发以控制内存峰值。AI 识图通过私有 OSS 短期签名 URL（默认 300 秒，方案可配 60–600 秒）供多模态视觉模型拉图，要求视觉模型服务可访问 OSS 签名域名 |
| MQTT 授权 | 发布 `device/+/notify`，单独合并时参考 `deploy/emqx/recognition-acl.conf` |
| 代理 | Nginx 模板将 `/v1/recognition/` 转发到 9006 并拒绝内部路径；对精确路径 `/v1/recognition/requests` 设置 `client_max_body_size 25m`、`proxy_request_buffering off` 与 `proxy_read_timeout 310s` / `proxy_send_timeout 310s` 以支持大音频与多图批次流式上传。`user-server` 同步放行 `/recognition`、`/recognition-records`、`/recognition-record` H5 路由 |
| 服务发现 | `user-server` 的 `discovery.recognition_server_url` 使 `/services` 返回 `recognition-srv`；省略时不影响原服务发现 |
| 健康与状态 | `/health/ready` 仅检查 MySQL、Redis 和 MQTT。队列积压与外部目标状态通过心跳上报给 Admin，不影响就绪结果。服务状态名称为 `recognition-server`，动态模型与存储配置 revision 随心跳上报 |

#### 私有 OSS 存储、CORS、Lifecycle 与小程序域名

AI 识别媒体存储（`recognition.storage`）独立于公开的 `system/ota.storage`，必须使用**私有读 Bucket** 与最小权限 RAM 子账号（仅授予该桶下 `<key_prefix>/*` 的 `PutObject`、`GetObject`、`DeleteObject` 权限），禁止开启公网匿名读。阿里云 OSS 域名保持 `force_path_style: false`（Virtual-Host 模式）；自建 MinIO 可设为 `true`。

1. **私有桶 CORS 规则（支持浏览器原声播放、原图预览、Range 拖动与直下）**：
   - 来源（Allowed Origins）：填用户 H5 与管理后台站点源站（如 `https://xiaotai.chat`），不建议通配 `*`；
   - 允许方法（Allowed Methods）：`GET`、`HEAD`；
   - 允许请求头（Allowed Headers）：`Range`、`If-Range`、`Origin`；
   - 暴露响应头（Expose Headers）：`Content-Length`、`Content-Range`、`Accept-Ranges`、`ETag`、`Content-Disposition`；
   - 缓存时间（Max Age）：如 `3600` 秒。
2. **OSS Lifecycle 兜底规则**：
   - 识别服务后台 `MediaRetentionWorker` 按每个类型的 `retention.media_days`（含 `0` 天终态即删）物理清理对象，并按 `storage_scope` 防止切换桶后跨桶误删；上传失败或超时废弃的批次会立即过期其媒体行以进入清理；
   - 建议在 OSS 控制台为 `<key_prefix>/` 前缀额外配置一条桶级 Lifecycle 过期删除兜底规则（天数 ≥ 业务最大留存天数，例如 365 天或按合规要求），防止意外孤儿对象长期堆积。
3. **微信小程序 `downloadFile` 合法域名**：
   - 小程序用户端点击「下载原始录音」或「保存原图」会直接请求私有 OSS 短期签名链接；须在微信公众平台「开发管理 → 开发设置 → 服务器域名」中将私有 OSS 的 Bucket 域名（如 `https://<bucket>.oss-<region>.aliyuncs.com`）加入 **`downloadFile` 合法域名**。

#### 升级迁移顺序

涉及统一 AI 识别架构（核心迁移 `037_unified_ai_recognition.sql`、`038_image_recognition.sql` 与 `recognition.storage` 配置项）的发布须严格按以下顺序执行：

1. **执行数据库迁移**：运行新版 `admin-server -migrate-only` 完成增量迁移（`037` 保留全部既有声音检测数据；`038` 为纯 DML 迁移，幂等预置 3 个默认停用的 AI 识图方案并按主键区间游标分批回填历史会议纪要的 `owner_only=true`，可重复执行）。`038` 写入 `schema_migrations` 后旧版本二进制会因启动版本校验拒绝启动，回滚旧版本须先停服并恢复迁移前备份。
2. **升级 `admin-server` 与管理后台静态资源**：先上线新版 Admin，在「服务配置 → AI 识别 → 服务配置」中配置 `recognition.models`（`asr_base_url` 及可选 `vision_base_url`/`vision_api_key`）与 `recognition.storage`，点击「测试连接」验证通过并发布。
3. **升级反向代理配置**：同步 Nginx 对 `/v1/recognition/requests` 的 `25m` / `proxy_request_buffering off` / `310s` 超时设置并平滑 reload。
4. **升级 `recognition-server` 与 `user-server`（含新版用户端 H5 静态资源）**：确认 `/health/ready` 正常后，在管理后台「服务配置 → AI 识别 → 识别类型」按需启用预置识图方案或创建自定义方案。
5. **发布验收（兼容老固件）**：设备 `GET /v1/recognition/config` 顶层 `policy.schemes` 与 `schemes` 仅返回 `audio_direct` 声音方案，AI 会议纪要与 AI 识图通过 `POST /v1/recognition/device/negotiate` 协商获取格式与上限。启用识图或会议纪要方案后，**用真机或模拟器实测设备 `/v1/recognition/config` 响应体积**，确认响应体 ≤ 2048 字节且老固件声音识别正常工作。

详细的迁移前备份与数据副本演练、回滚与新旧混跑注意点、灰度上线建议、方案提示词与防误报配置清单见 [AI 识图运维与方案配置指南](image-recognition.md)。AI 识图与安全警告结果仅供参考，**该功能不能替代烟雾报警器等专业安防设备**。

> [!IMPORTANT]
> 设备使用的服务发现若由静态文件或其他网关提供（例如按环境区分的 `/pre/services`、`/prod/services`），每个环境的响应都要包含 `recognition-srv`，值为设备可访问的识别服务根地址。缺少该字段时设备没有识别入口，也不会向识别服务发请求。

### 设备 MQTT 认证与授权

公网设备连接 Broker 时同时依赖 JWT 认证和 Topic 授权，二者共同保证每台设备只能访问自己的 Topic。

**JWT 认证**：

- 使用 HS256 和业务服务共享的 `jwt_secret`，从 Password 读取 token，“Secret 使用 Base64 编码”保持关闭。
- `verify_claims` 至少包含 `device_id = "${username}"`。
- 业务服务签发的临时 token 和正式 token 都带 `clientid` claim，值分别为 `temp_client_id` 和 `sn_{device_id}`。

**Topic 授权**：[`deploy/emqx/acl.conf`](deploy/emqx/acl.conf) 是完整的 EMQX 文件授权规则，可直接作为生效的文件授权源。

- 服务账号用户名与 Admin 发布值不同时同步替换；`authorization.no_match` 设为 `deny`。
- 服务账号使用与设备用户名互不重叠的专用用户名，不按来源 IP 放行本机连接。设备直连或经同机 TLS 代理连接时，均按认证身份授权。
- 使用数据库、HTTP 或云端授权源时配置等价规则。

| 身份 | 订阅 | 发布 |
|---|---|---|
| 正式设备（ClientID `sn_{device_id}`，Username 为 `device_id`） | `device/sn_{device_id}/cmd`、`device/sn_{device_id}/notify` | `device/sn_{device_id}/ack`、`device/sn_{device_id}/up` |
| 临时设备（ClientID = Username = `tmp_*`） | 自己的 `cmd` | 自己的 `ack`、`up` |
| 临时设备，老固件（ClientID `mac_*`） | 按 ClientID 限定自己的 `cmd` | 按 ClientID 限定自己的 `ack`、`up` |
| Device 服务账号 | `device/+/up`、`device/+/ack`、`$SYS/brokers/+/clients/+/connected` | `device/+/cmd` |
| User 服务账号 | `device/+/ack` | `device/+/cmd` |
| VoIP、Call 服务账号 | — | `device/+/cmd`、`device/+/notify` |
| Recognition 服务账号 | — | `device/+/notify` |
| `dashboard` 运维账号 | `$SYS/#` | — |

AI 和 Push 不连接 MQTT。其他设备的 Topic、系统主题和通配订阅均被拒绝。

从按来源 IP 或 `#` 全量授权的旧规则切换到此文件：

1. 逐个核对规则中的用户名与各服务在 Admin 发布的 MQTT 用户名一致。
2. 依赖本机全权限的运维工具改用 `dashboard` 账号或单独授权。
3. 切换后在 EMQX 授权统计中确认 `deny` 不增长，并验收一次设备绑定、VoIP 通知和设备间通话。

> [!NOTE]
> Device 启动预检只核对 Device 的订阅授权。其他服务的发布被拒绝时，Broker 可能直接丢弃消息，不会让服务启动失败。

**ClientID 绑定**：在 `verify_claims` 中加入 `clientid = "${clientid}"` 后，Broker 拒绝使用其他设备 ClientID 的连接，防止合法设备冒用 ClientID 挤掉对方或伪造在线状态。不带 `clientid` claim 的 token 会被拒绝（CONNACK `0x86`），启用步骤：

1. 确认 Device 已签发 `clientid` claim，再至少等待一个 `device-server/device.token_policy` 的 `token_expiry`（期间调整过时取最大值），使旧 token 全部自然过期。
2. 在 Broker 客户端列表确认所有 `sn_` 连接的 ClientID 都等于 `sn_` 加 Username。
3. 启用该校验。之后如需回滚 Device 到不签发 `clientid` claim 的版本，先从 `verify_claims` 移除该项。

### 设备在线状态消费与升级验收

```mermaid
flowchart LR
    Dev["设备"] -->|"心跳 device/+/up"| Broker["MQTT Broker"]
    Broker -->|"共享订阅：心跳与 connected 系统事件"| Device["Device 实例（可多个）"]
    Device -->|"批量写在线状态与待写连接快照"| Redis[("Redis")]
    Device -->|"补写上线 IP"| MySQL[("MySQL")]
    Device -.->|"事件丢失后核对"| API["Broker 管理接口"]
    Others["User / VoIP / Call / Recognition"] -->|"查询在线状态"| Redis
```

Device 以共享订阅 `$share/thing-connect-presence/<主题>` 订阅 `device/+/up`、`$SYS/brokers/+/clients/+/connected`，维护 `online:{clientID}`。运行多个 Device 实例时，每条事件只投递给其中一个实例。

| 连接类型 | 在线有效期 | 依赖 |
|---|---|---|
| 正式连接 `sn_` | 150 秒，由心跳续期 | 心跳与连接事件 |
| 临时绑定连接 `tmp_` | `device.code_policy` 的 `code_ttl`，且不短于 150 秒 | 不发心跳，依赖连接事件 |

- Broker 需要发布 EMQX 系统连接事件，并授权 Device 账号订阅上述主题。
- User、VoIP、Call、Recognition 保留下行和 ACK 能力，通过 Redis 查询在线状态，不订阅全量设备心跳。
- 绑定与解绑通知不修改在线状态，也不保证强制断开 Broker 连接。设备处理 `auth_grant` 或 `unbind` 后自行转换连接，离线按 TTL 收敛。

**写入语义**：

- 在线状态只向后延长：只有新到期时间晚于现有记录时才写入；连接 IP 按连接时间保留较新的一条。重复、乱序和多个 Device 实例并发写入都不会缩短在线时间，也不会让旧连接覆盖新连接。
- Device 退订普通和共享的 `disconnected` 主题，忽略迟到的断开事件。正式设备离线由心跳 TTL 判定，最后一次有效观测后最多等待 150 秒。
- 心跳有效期按原始观测时间计算，重试不会延长过期心跳；应用服务器与 Redis 须保持时钟同步。

**故障排查：`presence subscription rejected`**

| 项目 | 说明 |
|---|---|
| 含义 | MQTT 连接认证成功，但必需主题未获订阅授权。仅在 Admin 中保存账号密码不代表主题权限已配置 |
| 处理 | EMQX 按共享订阅中的实际主题做授权检查，按日志中的 `topic` 为 Device 专用账号授权。文件授权示例见 [`deploy/emqx/device-acl.conf`](deploy/emqx/device-acl.conf)，规则须位于通用拒绝规则前；数据库、HTTP 或云端授权在对应授权源配置相同权限。同时启用 Broker 系统连接事件发布 |
| 预检 | Device 启动预检验证两个在线主题的 SUBACK，权限不足时在停服前拒绝完整更新。预检使用单独的共享组，不会分走运行中实例的事件 |

#### 写入缓冲与 readiness

| 项目 | 取值 |
|---|---|
| 心跳批量写入 Redis | 最多 256 条或 100 毫秒一批 |
| 内存接收队列 | 最多 16384 条 |
| Redis 不可写时的合并缓存 | 继续接收事件，按设备合并为最新一条，最多 262144 台设备；以 0.5～2 秒退避重试 |
| MQTT 订阅或退订失败 | 连接恢复任务以 1～30 秒有界退避重试，任务随连接关闭退出 |

Device readiness 不通过的条件：

| 条件 | 恢复方式 |
|---|---|
| 接收队列或合并缓存溢出（记为事件丢失），丢失的只有在线观测 | 配置自动核对时完成核对即恢复；未配置时 150 秒后由心跳修正 |
| 丢失的事件带有上线 IP | 必须完成核对才恢复，见[连接 IP 缺口](#连接-ip-缺口) |
| Redis 写入超过 5 秒没有进展 | 写入恢复后 |
| MQTT 订阅失败 | 订阅成功后 |
| `presence_connections` 补写失败、缺少采样、采样超过 60 秒或最老待写超过 150 秒 | 任务成功且新样本确认无超时积压后恢复 |

> [!IMPORTANT]
> Admin 和 User 查询设备时共同检查 Device 心跳。在线记录缺失时，当前 Device 实例的 MQTT、presence 和 Redis 依赖须健康，且至少一个实例已完成或复用 Broker 核对结果，或已运行满 150 秒，才能确认离线。Admin 按设备显示[在线、离线或未知](admin/admin-server/API.md#管理资源)，User 在无法确认列表中的设备状态时返回 503。仅 `presence_connections` 异常会影响 Device readiness，不影响在线覆盖判断。

#### 设备上线 IP 记录

- **来源**：Broker `connected` 事件中的 `ipaddress`，只记录正式 `sn_` 连接，参考 [EMQX 系统主题定义](https://docs.emqx.com/en/emqx/latest/guides/observability/mqtt-system-topics.html)。
- **时间校验**：`connected_at` 须为有效的正数毫秒时间戳，且不超过应用当前时间一分钟，用于防止较旧连接覆盖较新记录。缺失或异常时间的连接事件仍更新在线观测，但不记录 IP，已有可靠 IP 保留。
- **暂存**：IP 与连接时间随在线状态原子写入 Redis 哈希 `presence:connections:pending`，每台设备只保留最新待写快照，不设 TTL。有序集合 `presence:connections:pending_since` 保存首次待写时间，更新快照不重置等待年龄，确认写入时一并删除。
- **补写**：各实例按首次待写时间从早到晚领取最多 256 条，`presence:connections:inflight` 记录 15 秒租约，覆盖单批 MySQL 写入的 5 秒超时和 Redis 确认的 2 秒超时。租约过期后其他实例可接管。MySQL 提交成功且租约匹配时，快照相同则删除，快照变化则只释放租约。心跳不写 MySQL，SQL 等待不阻塞 Redis 更新。Redis 要求见 [2.4](#24-验证-redis)。
- **局限**：事件未送达、尚未写入 Redis 时进程异常退出或 Redis 数据丢失仍可能导致缺失。此字段表示最近观测到的上线来源，不是完整连接审计。
- **地址含义**：设备 IP 是 Broker 所见地址，NAT 或未透传原地址的 MQTT 代理可能使它显示出口或代理地址；不要用应用 HTTP 地址推测 MQTT 来源。注册 IP 和成功登录 IP 来自 HTTP 服务解析的客户端地址，反向代理部署必须设置 `server.trusted_proxies`，只有可信代理转发的来源头参与解析。

#### 连接 IP 缺口

未配置 Broker 管理接口时，丢失连接 IP 后 Device readiness 持续报错。Redis 恢复可写后保存无 TTL 的 `presence:connections:gap` 标记，不会因等待 150 秒自动恢复。任选一种处理：

- **人工处理**：停止 Device，核对 Broker 连接记录并补齐或明确确认缺失范围，再清除此标记并启动验收；保留 `presence:connections:gap_cleared`。
- **自动核对**：配置 [Broker 管理接口](#device-broker-api)后启动 Device，由启动核对完成。

<a id="device-multi-instance"></a>

#### Device 多实例

Device 多实例除满足[业务服务多实例](#multi-instance)的通用条件外，还须配置 [Broker 管理接口](#device-broker-api)。多个实例共同分担在线事件：

- 某实例的在线订阅连接断开时立即结束 MQTT 会话，Broker 把该实例未处理和新到的事件改派给组内其他实例。
- 每次断线重连后，Device 把断线期间记为事件缺口：配置了 Broker 管理接口时自动核对补齐，readiness 在核对完成或 150 秒内恢复；未配置时由后续心跳在 150 秒内修正在线状态，但断线期间新上线设备的 IP 要等它下次连接才会记录。

<a id="device-broker-api"></a>

#### Broker 管理接口与自动核对

**配置**：Admin 中发布 `device-server/mqtt.broker_api`。

- 填写 EMQX 管理接口地址（例如 `http://127.0.0.1:18083`）、API Key 和 API Secret。在 EMQX 控制台“系统设置 - API 密钥”创建密钥；EMQX 支持密钥角色时选择只读角色。
- 地址留空表示不自动核对。未发布 Admin 配置时读取 Device `config.yaml` 的 `broker_api`。修改后运行时生效。
- 管理接口只供 Device 从内网访问，不得开放公网。

**触发时机**：Device 启动或发生事件丢失（接收队列溢出、待写缓冲溢出或订阅断线重连）时，由持有 Redis 租约的实例核对，其他实例每 5 秒复查。每次 Redis 核对操作单独设置超时，最长 5 秒。续租失败时中止本轮核对。

- 启动时须覆盖订阅空窗。只有对等实例在本机完成订阅后开始并成功完成全量核对，且没有未覆盖的缺口，才可复用结果。快速重启也须满足这一条件。
- 运行期间，完整核对已覆盖缺口时，各实例直接恢复，不因核对耗时超过 60 秒重复读取。

**核对内容**：分页读取 Broker 的全部在线连接，恢复 `sn_` 和 `tmp_` 设备的在线状态，按页批查正式设备的 `device_connection.last_online_at`。只有记录缺失或 Broker 连接时间更新时才补写 IP，比较精度为毫秒。

| 接口 | 使用条件 | 读取方式 |
|---|---|---|
| `/api/v5/clients_v2` | 优先使用 | 游标分页 |
| `/api/v5/clients` | 仅当 `clients_v2` 返回 404、400、405 或无法解析为游标响应 | 按连接时间拆分为互不重叠的区间，每个区间一次读完。同一毫秒的连接数超过 1000 时核对失败并保留标记，需要提供游标接口 |

- 401、403 和 5xx 视为读取失败并重试，用于暴露管理接口凭据或 Broker 故障。读取失败按 5 秒递增退避，最长 1 分钟。
- 只有在丢失发生之后开始的完整读取成功，才清除丢失状态和缺口标记；读取期间再次丢失时保持未恢复，下一轮重试。

| Redis 键 | 内容 | TTL |
|---|---|---|
| `presence:reconcile:lock` | 本轮核对的持有者，每 10 秒续租 | 30 秒 |
| `presence:connections:gap` | 最近一次丢失时间 | 无 |
| `presence:connections:gap_cleared` | 最近一次完成清除的读取开始时间；任一 Device 实例完成读取后，早于该时间的迟到丢失记录不会重建标记 | 无 |

两个时间均取 Device 所在主机时钟，多实例部署须启用 NTP 同步。

#### Device 状态指标

Device 的服务状态实例包含以下 `metrics`，通过 Admin 服务状态接口按实例读取；采样时间用于区分旧快照：

| 指标 | 含义 |
|---|---|
| `presence_queued` | 内存接收队列中的事件数 |
| `presence_pending_devices` | Redis 不可写期间合并缓存中的设备数 |
| `presence_rejected_total` | 累计丢弃的事件数 |
| `presence_write_failures_total` | 累计 Redis 写入失败次数 |
| `presence_subscription_gaps_total` | 累计订阅断线重连次数 |
| `presence_reconcile_last_ms` | 本实例最近一次完成核对或复用核对结果的时间（毫秒时间戳） |
| `presence_reconcile_clients` | 最近一次核对读到的设备连接数 |
| `presence_reconcile_failures_total` | 累计核对失败次数 |
| `presence_online_updates_total`、`presence_connection_updates_total` | Redis 已确认的在线和连接快照有效更新数；对应 `*_ignored_total` 包含同时间、旧时间及已过期的无效更新。网络中断而未收到脚本结果时不推测写入是否成功 |
| `connection_pending` | 待补写 MySQL 的设备数 |
| `connection_oldest_pending_age_ms` | 最老待写记录的等待时长 |
| `connection_backlog_measured_at_ms` | 待写积压的采样时间 |
| `device_verification_reviews_total` | Device 进程累计计数，无指标标签。未签名上报遇到绑定验证码满额并取得复核许可时加 1 |
| `device_verification_review_timeouts_total` | Device 进程累计计数，无指标标签。取得许可后，复核或复核后的再次准入返回错误，且错误包含 `context.DeadlineExceeded` 或复核上下文已超时时加 1。复核预算取 3 秒与请求剩余预算中的较短者 |

容量相关的投影指标见[容量验收与 Broker 调优](#容量验收与-broker-调优)。

### 用户发码限额与滚动发布

每个渠道默认每 24 小时单 IP 200 次，全站邮件 2000 次、短信 1000 次。已发布的显式限额优先，仅缺失字段采用默认值。易盾请求仅传递可解析的非私有全局单播地址，IPv4 映射地址按 IPv4 发送。回环、链路本地和私网地址不传递，服务端仍按客户端 IP 限流。

1. 先升级 Admin 和管理页面，核对[发码配置](admin/admin-server/API.md#send-limits)及服务商凭据，再更新 User 实例。旧 Admin 缺少 `sms.send_rate_limit` 定义并返回 404 时，User 使用短信默认限额。旧邮件三字段配置保留原值，缺失的扩展字段采用默认值。无需修改数据库结构。
2. 各实例使用同一 Redis 实例和库。短窗沿用既有邮箱、IP、号码键，短信冷却沿用原键。原始 IP 拼写与规范地址不同、或邮箱带有 `+tag` 时，历史独立计数不会合并。邮件冷却、24 小时和渠道总量从新版实例首次准入开始计数。运行中调整上限立即影响后续判定，已有窗口按原 TTL 到期。
3. 混跑期间旧实例只执行原有限制，不能保证全站总量。尽快排空旧实例，核对各实例的配置 revision。不要清空 Redis。排障时按 `request_id` 关联受理与投递记录，`queued` 仅表示排队，`skipped` 表示未投递。

### 设备绑定验证码限额与滚动发布

<a id="device-ip-window"></a>
#### 未签名上报的单 IP 固定窗口（L2）

Device 实例共享同一个 Redis SET `rate_ip_fps:<IP>`。固定窗口实例在同一原子操作内判断并记录准入，首个通过 L2 的 MAC 启动窗口。配置一致时，每个固定窗口内准入的不同 MAC 数不超过上限。重复请求不重复计数，满额拒绝的新 MAC 不入集合，后续请求均不续期。通过 L2 后仍需满足[单设备限频、重放和发码条件](api-reference.md#post-v1devicereport)。

| `device.code_policy` 字段 | 默认值 | 生效规则 |
|---|---|---|
| `ip_rate_limit_max_fingerprints` | 50 | 按当前请求读取。恰好满额时允许已有成员。调低后不移除成员，集合超过当前上限时拒绝所有未签名请求，包括重复请求。 |
| `ip_rate_limit_window` | 60s | 新窗口按配置取整秒，正数不足一秒按一秒。已有键保留到期时间，缺少到期时间的集合在固定窗口实例首次访问时补设期限并保留成员。 |

1. **滚动升级**。保持共享 Redis 与配置一致，任意顺序替换 Device 实例，持续接收上报，无需清键或排空。对仍有有效期的集合，切换实例不重开窗口。
2. **混跑期间**。旧实例可写入被拒成员并续期，也可能允许超额集合中的重复请求。固定窗口实例无法区分超额集合中哪些成员曾获准，因此对整个超额集合限频。混跑期间没有跨版本的全局硬上限。
3. **确认生效**。最后一个旧写者及其在途写入退出，且遗留窗口自然到期后，所有实例按固定窗口计数。检查遗留键的剩余有效期，持久键从补设期限起算。相邻窗口边界可集中准入两批，跨窗口累计量可能高于旧版，不能按任意连续 60 秒最多 50 个验收。
4. **回退**。保持同一 Redis，任意顺序回退 Device 实例，保留现有集合和期限。旧实例恢复原有写入与续期规则，已自然到期的窗口不会恢复。

#### 全局待绑定验证码限额（L4）

- Device 按 Redis 中未到期的绑定验证码执行 `device.code_policy.global_max_pending_codes` 限额。签名上报豁免准入限制，生成的验证码计入待绑定数。验证码到期即释放新实例的限额，后台按批清理到期索引。
- Device 和 User 实例可以按任意顺序滚动更新。混跑期间，旧 Device 发出的码可能未进入索引，导致新 Device 暂时放宽限额。旧 User 消费新码后可能留下未到期的索引项，造成短时偏紧。仍在运行的旧 Device 继续使用原计数与周期性扫描，扫描与写入并发时也可能产生双向偏差。
- 新 Device 只在未签名上报遇到满额时尝试复核。所有新实例共用 Redis 中 4 秒的复核许可，覆盖最长 3 秒的复核和至少 1 秒的冷却，许可期间的其他满额请求直接返回限频错误。复核最多检查限额两倍的条目，每批最多 128 条，并受请求剩余预算约束。确认记录仍不存在后才清除索引项，复核后重新原子判断准入。签名上报形成的超量条目或并发变动可能超出复核覆盖，残项到期后释放名额。Redis 失败或复核超时按依赖错误处理。Device 服务状态中的 `device_verification_reviews_total` 和 `device_verification_review_timeouts_total` 分别统计本进程获准执行的复核和其中的超时次数。
- 从旧 Device、User、旧清理任务及其在途写全部退出开始，等待一个历史最大 `code_ttl` 周期，取值涵盖滚动开始前仍可能有效的验证码。旧码及旧核销留下的索引项在期限内退出新实例计数。部署使用共享的单实例 Redis，旧全局计数仅供仍运行的旧 Device 使用，新实例尽力同步发码和主动核销的增减，旧 Device 负责旧计数校准。

### 请求预算与队列观测

#### 请求预算

七个业务服务按进程独立执行 `server.request_limits`，修改 YAML 后重启生效，不通过 Admin 动态配置发布。省略时使用默认值；各组不共用并发名额，满额立即拒绝，不排队。

| 组 | 范围 | 默认并发 | 默认总预算 |
|---|---|---:|---:|
| `token` | 设备 MQTT token、AI token、用户 RTC token、创建实时查看会话（`POST /v1/user/device/watch`）、多人对讲 connect-token | 128 | 10 秒 |
| `query` | 其余 GET/HEAD JSON 请求 | 64 | 10 秒 |
| `upload` | AI 知识库上传、识别音频和多图批次提交 | 8 | AI 25 秒，Recognition 至少 300 秒 |
| `upstream` | 其余 AI 请求（含角色查询）、微信回调、VoIP 呼叫发起与微信登录及 SN 票据、邮箱或手机登录及发码、Push 创建订阅及内部事件 | 32 | 25 秒 |
| `write` | 其余写请求，包括设备 profile、OTA 检查及状态、绑定码上报、多人对讲续租、1v1 信令、设备分享和强制解绑 | 128 | 10 秒 |

- **取值**：格式见各服务的 `config.yaml.example`。并发范围 1–10000，配置值范围为 1 毫秒至 3 分钟，0 表示默认值。
- **计时范围**：从进入应用开始，覆盖读取请求体、鉴权、数据库/Redis 连接池等待和下游调用；下游已有更短超时时取较短值。健康接口、页面及静态资源不占用名额。外部代理的超时须覆盖所选预算。
- **下游等待**：MQTT 的 Broker 确认等待受调用方请求预算约束，Paho 客户端的入队等待由库管理，已发出的消息仍可能送达。Call 联系人变更、内部解绑和 VoIP 授权变更提交后的通知使用独立的 5 秒确认预算，同一次变更的多个目标共用这段时间。房间通知 outbox 随后台任务生命周期停止等待。微信 VoIP 回调代理及 AI、VoIP 云端客户端在未提供专用 HTTP 客户端时，单次请求最多等待 10 秒。调用方的较短预算仍优先。
- **补偿操作**：已知资源的必要补偿可能使用独立的短超时，例如 MCP 创建后的失败删除最多 5 秒；不会重新发起创建或付费识别。
- **AI 知识库上传**：生产 Nginx 模板使用默认的请求体缓冲，Nginx 先接收完整请求体再转给 AI，客户端上传时间主要消耗在代理侧。直连 AI 或关闭 `proxy_request_buffering` 时，读文件也计入 25 秒。按预期文件大小和最慢上传速率设置 AI 的 `server.request_limits.upload.timeout`，并给云端处理留出时间。用户 H5 的表单请求总时限为 60 秒。

过载响应沿用业务错误 `50000`，并带 `Retry-After: 1`：

| 服务 | 过载响应 |
|---|---|
| Device、User、AI、Recognition、Push | HTTP 500 |
| Call、VoIP | HTTP 200 |
| 微信通知 | HTTP 200、`errcode=10` |

上传或写请求失败不证明尚未提交，客户端先查询已有结果，不得盲目新建任务。处理中的超时由原业务错误映射返回。

#### 运行指标

| 指标 | 上报服务 | 含义 |
|---|---|---|
| `request_<组>_active`、`request_<组>_limit` | 所有业务服务 | 当前并发和上限 |
| `rejected_total`、`completed_total`、`deadline_exceeded_total`、`duration_ms_total` | 所有业务服务 | 进程累计值 |
| `sql_pool_wait_total`、`sql_pool_wait_ms_total` | 所有业务服务 | SQL 连接池等待次数和时间 |
| `sql_pool_open/in_use/idle` | 所有业务服务 | SQL 连接数 |
| `redis_pool_connections/idle/timeouts_total/misses_total` | 所有业务服务 | Redis 连接池 |
| `mqtt_ack_active`、`mqtt_ack_completed_total`、`mqtt_ack_failed_total`、`mqtt_ack_timeout_total`、`mqtt_ack_canceled_total`、`mqtt_ack_duration_ms_total` | Device、User、VoIP、Call、Recognition | 从订阅、发布到收到设备 ACK 的完整调用统计；失败包括订阅和发布失败。不证明媒体会话成功 |

本地写通道的 `request_write_active` 和 `request_write_limit` 表示当前并发与上限。`request_write_rejected_total`、`request_write_completed_total`、`request_write_deadline_exceeded_total`、`request_write_duration_ms_total` 分别累计满额拒绝次数、已结束请求数、超时次数和耗时毫秒数。累计值只在同一实例生命周期内计算增量。

#### 异步队列积压

各队列在服务状态中上报 `*_pending`、`*_oldest_pending_age_ms`、`*_backlog_measured_at_ms`，部分队列另有 `*_exhausted`。计数包含已领取及退避中的任务；下游投递告警只使服务状态降级，不摘除 HTTP readiness（Device 连接补写除外）。

| 服务 | 队列 | 指标前缀 | 降级条件 |
|---|---|---|---|
| Device | 上线 IP 补写 | `connection_` | 见 [Device readiness](#写入缓冲与-readiness) |
| User | `cleanup_outbox` 解绑清理 | `cleanup_` | 最老任务超过 15 分钟，或积压超过 1 分钟未能采样 |
| User | `admin_user_commands` 管理员密码重置邮件 | `admin_user_command_` | 同下方通用条件；耗尽命令保留 1 小时，期间降级 |
| Call | `remark_outbox` 备注通知 | `remark_` | 通用条件 |
| Call | `call_notification_outbox` 一对一通话通知 | `call_notification_` | 通用条件；最近 1 小时内有丢弃的通知 |
| AI | `ai_cloud_outbox` 云端角色对账 | `ai_cloud_` | 通用条件 |
| Recognition | `recognition_outbox` 识别通知 | `recognition_` | 通用条件；最近 1 小时内有耗尽重试的通知 |

**通用条件**：每 15 秒采样一次，查询最多 5 秒；一分钟没有有效样本或最老积压超过 15 分钟时降级。排空并获得新样本后恢复；耗尽记录超过 1 小时后移出 `*_exhausted`（如 `recognition_exhausted`）。

**重试与等待年龄**：

- 等待年龄从首次入队计起，替换尚未完成的同一目标保留首次等待时间；AI 已完成的版本屏障记录不算积压，已完成后重新入队开始新的计时周期。
- 解绑清理、备注通知、AI 对账使用有上限的随机退避持续重试，不自动丢弃仍需完成的工作。
- 识别通知排除旧绑定生命周期和已交付记录，最多投递 8 次；耗尽的记录不计入待处理数量和最老等待年龄。耗尽后通过设备查询补偿并排查 Broker 权限，不能用单次发布成功代替收包验收。

<a id="unbind-cleanup"></a>

**User 解绑清理（`cleanup_outbox`）**：

| 指标 | 含义 |
|---|---|
| `cleanup_pending` | 待通知 AI、VoIP、呼叫服务清理的任务数 |
| `cleanup_oldest_pending_age_ms` | 最老任务自首次入队起的等待时长；同一设备重新解绑不重置 |
| `cleanup_unknown_target` | 目标服务不在当前 User 配置中（如移除了 `voip.server_url`）的任务数；不计入 `cleanup_pending` 和健康判定 |
| `cleanup_backlog_measured_at_ms` | 积压的采样时间 |

- 降级不影响 `/health/ready`，因为摘除 User 实例无法恢复下游清理。排查对应目标服务的内部接口、`internal.key` 和 `last_error` 列。
- 未知目标也会阻止重绑。持续返回 6016 时，按设备号检查队列及目标服务。

**人工处理存量孤儿任务**

1. 核对每个 User 实例实际加载的 `ai.server_url`、`voip.server_url`、`call.server_url`，对照历史部署记录和目标服务数据。临时宕机、漏配、曾部署且有待清理数据或情况不明时保留任务，恢复地址及服务后等待自动投递。仅凭 `cleanup_unknown_target` 数值不能判定任务可删。
2. 在维护窗口备份候选行，记录工单、目标、设备和任务 ID。下例仅适用于已确认从未部署 AI 且无关联数据的环境。其他目标须逐项核实，禁止清空队列。

```sql
SELECT target, COUNT(*) AS pending, MIN(created_at) AS oldest
FROM cleanup_outbox GROUP BY target;

SELECT id, device_id, target, attempts, created_at, next_attempt_at
FROM cleanup_outbox WHERE target = 'ai' ORDER BY id;
```

3. 将示例 ID 和设备号替换为已核准的单条记录。在同一会话中逐句执行，锁定行与备份不符时执行 `ROLLBACK` 并停止。仅当删除行数为 1 且复核无误时执行 `COMMIT`，否则执行 `ROLLBACK`。

```sql
START TRANSACTION;
SELECT * FROM cleanup_outbox
WHERE id = 123 AND device_id = 'TIRZ00000001' AND target = 'ai' FOR UPDATE;
DELETE FROM cleanup_outbox
WHERE id = 123 AND device_id = 'TIRZ00000001' AND target = 'ai';
SELECT ROW_COUNT() AS deleted;
```

4. 重查队列，等每个 User 实例的 `cleanup_backlog_measured_at_ms` 更新后核验 `cleanup_unknown_target` 归零。仍有未知目标时逐项排查。确认对应设备没有剩余任务后再重绑。

### 共享 VoIP 通话撤销调度

撤销分享立即阻止访客发起新通话。对已经登记的房间，VoIP 通过 MQTT 通知设备停止通话。访客主动挂断使用同一调度，但在后台单独显示。

1. 先在维护窗口执行增量迁移，确认 `036_voip_cancel_schedule.sql` 已应用。用 `SHOW INDEX FROM voip_shared_rooms` 核对 `idx_voip_cancel_` 前缀的 `due`、`open`、`expiry`、`list`、`device_receipt` 五个索引，再升级 Admin 和全部 VoIP 实例。部署期间保持新版调度关闭。既有进程可以继续使用旧列。迁移后只启动与当前 schema 兼容的二进制。
2. 在「服务配置 → VoIP 服务 → 共享通话撤销调度」发布 `voip-server/share.cancel`，设置 `enabled: true`、`command_devices: []`，再重启 VoIP 实例。检查服务状态中每个实例的 `share.cancel` revision 与 `voip_share_cancel_v2=1`。没有发布配置时使用 VoIP YAML 中的 `voip.share_cancel`，省略时默认关闭。动态配置为全局配置，启用窗口内完成 VoIP 实例重启。
3. 默认使用 `/notify`。只有实验环境验证固件能通过 `/cmd` 正确处理取消消息，并验证迟到的取消不会中止其他房间后，才将完全匹配的 `board_model` 和 `firmware_version` 加入 `command_devices`。重新发布并重启生效。
4. 回退时发布 `enabled: false` 并重启全部 VoIP 实例。旧调度接手尚未关闭的房间，原有退避及告警口径恢复，无需回填 SQL。已结束跟踪的历史行保留关闭状态，撤销过的权限保持失效。

启用后，离线或在线状态未知时只重查。每个房间最多累计三次常规 Broker 确认，之后继续等待结束回执。进入待核实后，只有可信连接时间前进才按房间补发。跟踪从房间创建起最长 24 小时，结束跟踪和设备确认后各保留 30 天。仍在保留期的房间可接收迟到回执，保留时间从设备回执重新计算。早于 24 小时的历史房间按批关闭，旧领取次数不折算为投递。

| 指标或状态 | 含义 |
|---|---|
| `voip_share_cancel_pending`、`voip_share_cancel_oldest_pending_age_ms`、`voip_share_cancel_backlog_measured_at_ms` | 到期且可领取的行数、最老逾期时间和采样时间。关闭新版调度时，这些指标沿用原有等待房间口径。 |
| `share_call_cancel` | 到期工作超过两分钟、采样或维护超过一分钟未更新，或近五分钟内连续三次调度失败时显示异常。检查实例日志中的 MySQL、在线状态读取或 MQTT 错误，排除原因后等待下一次有效采样。 |
| `voip_share_cancel_risk_measured_at_ms`、`voip_share_cancel_unverified_revoked`、`voip_share_cancel_unverified_from_acking_device` | 风险采样时间、撤权后仍待核实的行数和曾有回执设备的未核实行数。风险与调度健康分别展示。 |
| `voip_share_cancel_ack_retained`、`voip_share_cancel_late_ack_retained` | 保留期内的设备结束回执和迟到回执计数，持续变化。 |

Broker 确认只证明 Broker 接收通知。`/cmd` 自动应答无法与具体通知关联。24 小时期限用于限制服务端调度，媒体的实际结束时间由设备对原房间的结束回执确认。待核实记录中曾有回执的设备优先排查设备端日志。查看「业务管理 → 共享通话撤权」可核对单个房间和迟到回执。

**User 管理员密码重置邮件（`admin_user_commands`）**：

- 待处理量包含未领取和已领取的邮件。Admin 在同一事务内写入命令和审计，User 从 `admin_reset_mail_outbox` 领取；升级期间也会排空已有的 Redis 命令。
- 每条命令最多尝试 5 次。恢复 SMTP 后，在 MySQL 按 `attempts=5 AND next_at<=NOW(6)` 查询耗尽行，以 `mysql-<id>` 匹配密码重置审计的 `command_id`；Redis 历史命令按 `thingconnect:admin:user-commands:exhausted` 中的流 ID 匹配。核对用户后可重新发起发送。
- 邮件为至少一次投递；进程在 SMTP 接受邮件后、确认前退出可能导致重复发送。

**Call 一对一通话通知**：

- 通知与房间状态在 Redis 中原子保存。`call_notification_pending` 按待发送消息计数，包含已领取与退避中的消息。
- 同一房间按顺序发送，发布失败按不超过 256 秒的随机退避重试。
- 自创建起超过 2 分钟（按 Redis 时钟，与实例时钟无关）仍未发布的通知直接丢弃并记录告警日志，设备通过 `GET /v1/call/room` 恢复状态。最近 1 小时内丢弃的数量计入 `call_notification_exhausted`，满 1 小时后自动恢复。
- 待发送计数需要重建且积压房间超过 10000 个时积压采样失败，样本过期后降级。
- 应用重启后其他 Call 实例可继续领取；Redis 数据的重启保留取决于其持久化配置，须配置并验证 Redis 持久化与备份。
- 成功发布表示 Broker 已接受 QoS 1 消息，不代表设备已处理；旧房间或已拒接目标的待发来电在发送前丢弃。

**故障排查：AI `ai_cloud_outbox` 持续降级**

| 项目 | 说明 |
|---|---|
| 症状 | `ai-server` 日志出现 TiRTC 错误 `16280032 device_product_not_belongs_to_customer(<设备ID>)` |
| 原因 | 该设备在 TiRTC 存在，但所属产品不属于当前配置的 TiRTC 账号。服务只把 `16280016`（设备不存在）视为云端角色已不存在，其余错误按退避持续重试，对应 `ai_cloud_role_target` 记录保持待处理，告警不会自行恢复 |
| 处理 | 核对 AI 服务配置的 TiRTC 账号与设备所属产品是否一致，修正账号配置后记录自动完成。确认该设备无需云端角色清理时，由运维核对后删除这条目标记录，下一次采样后恢复 |
| 限制 | 永久失败的目标没有终止状态 |

#### 队列迁移

- 管理员重置邮件队列需要 core 14 迁移；三个队列的首次入队时间由 core 13 迁移维护。
- 旧记录没有可靠的首次入队时间，从迁移时开始计龄，不能据此推断升级前的等待时长。
- 迁移将旧识别通知中尚未尝试、受会话时区影响的未来时间归一到当前 UTC，不改动已领取的租约；后续首次投递和重试都遵守 `next_at`。
- 迁移可重复执行，运行账号仍只需 DML；回滚遵循 [4.6](#production-update) 的数据库备份恢复流程，不允许通过删除迁移记录启动旧二进制。

#### 容量验收与 Broker 调优

分布式 token 压测、JSONL 汇总、72 小时稳态及故障验收步骤见[容量与故障验收](tests/scale-acceptance.md)。

Device 在线投影指标：

| 指标 | 含义 |
|---|---|
| `presence_projected_samples_total` | 合并后成功提交 Redis 的观测数 |
| `presence_projection_age_ms_total` | 这些观测从接收到提交的累计年龄 |
| `presence_projection_age_le_<阈值>ms_total` | 累计直方图，阈值为 10、50、100、500、1000、5000 毫秒，另有 `presence_projection_age_le_inf_total` |

这些指标不是物理 Redis 写次数，也不包含设备到 Broker 的网络延迟；失败写入和被合并的旧观测不计为成功样本。

**在线状态压测**：`tests/presence-load` 用真实的共享订阅消费链路做容量验收。模拟设备连接测试 Broker 并发送心跳，在进程内启动多个与 Device 相同的消费者，每 5 秒输出 Redis 在线覆盖率和各消费者的队列、缓存、丢弃和核对指标。

> [!CAUTION]
> 只能连接测试 Broker 和专用 Redis 库。工具退出时仅删除本次设备前缀对应的在线状态 key。

```bash
cd /opt/thing-connect/xiaotai-server/thing-connect
go run ./tests/presence-load -broker tcp://<测试Broker>:1883 -devices 10000 -consumers 2 \
  -redis <测试Redis>:6379 -redis-db 15 -jwt-secret '<测试 jwt_secret>' \
  -broker-api http://<测试Broker>:18083 -broker-api-key <key> -broker-api-secret <secret>
```

- **验收**：重启 Broker 或停止一个消费者，设备重连后覆盖率回到 100%，`rejected` 不增长；只有订阅断线时 `gaps` 增长，随后完成核对。
- **规模**：单台测试机到同一个 Broker 地址最多约 2.8 万个连接（受本地端口范围限制）。更多设备时给 Broker 开多个监听端口，用逗号分隔传给 `-broker`，设备轮流分配，消费者使用第一个地址。再大的规模在多台机器上用不同 `-prefix` 并行运行。

**Broker 侧检查**：

- Device 账号保持默认共享订阅策略即可；在线状态与投递到哪个实例无关。
- 在 EMQX 监控中关注 Device 客户端的 `messages.dropped` 和消息队列长度；持续增长说明 Device 处理不过来，应增加实例或排查 Redis。
- EMQX 集群中共享订阅跨节点生效，系统连接事件来自各节点，管理接口返回全集群的连接，Device 无需按节点配置。
- 设备按[接入指南](device-integration.md#token-生命周期)的指数退避加随机抖动重连，正式 token 的到期时间也被打散，Broker 重启后不会在同一秒集中重连。

### Admin 离线 IP 库

概览按北京时间划分自然日和周一开始的自然周。注册、当前绑定和绑定日志使用 MySQL 会话时区。设备最近上线、用户最近登录和房间时间均以 Go 驱动 DSN 的 `loc` 存取，传入 `time.Time` 即使调用 `.UTC()` 仍按驱动时区写入。各服务应保持相同、稳定的 `loc`。已有数据请保留原有 MySQL 会话时区和驱动时区，直接切换会造成历史分桶错位，并影响最新时间比较。推送和识别使用 UTC，短信使用 Unix 毫秒，功能日计数使用北京日期。

数据文件准备见 [IP 库说明](resources/ipdb/README.md)。

数据概览可选使用外置地图。部署方在部署根目录下的 `external-data/geo/` 单独放置获准公开提供的 `china.json` 和可选 `meta.json`，确保代理将 `/admin/geo/` 原样转发至 Admin，透传压缩协商、条件请求和缓存响应头，保留 304、404 和 413 状态码。配置覆盖、文件格式和替换步骤见[数据概览离线地图](admin/admin-server/README.md#数据概览离线地图)。

中文 IP 归属地使用三个离线库。发布前把库放到源码的 `thing-connect/resources/ipdb/`，默认发布到 `external-data/ipdb/`。首次更新到空的默认库目录时先继承 `admin-server/ipdb/` 的库文件。显式指定旧库目录时继续原地发布。备份和回滚仅管理指定库目录，两个地图目录均由运维独立维护。库文件独立于 Git 传输，目录、打包与重启步骤见 [Admin IP 中文归属地](admin/admin-server/README.md#ip-中文归属地)。

### 小程序设备提醒服务

`push-server` 为可选服务，默认端口 9007。

| 项目 | 要求 |
|---|---|
| 代理 | 公网 Nginx 转发 `/v1/push/`，拒绝 `/v1/push/internal/` |
| 内部调用 | recognition-server 的 `push.server_url` 指向推送服务内网地址，两者共享 `internal.key` |
| 小程序 | 沿用 `API_ORIGIN` |
| 发布顺序 | Admin（含推送配置入口）→ push-server → recognition-server；确认配置版本再恢复消费 |

#### 微信长期订阅提醒配置

在 Admin“服务配置 → 推送服务 → 微信长期订阅提醒”填写：

| 配置项 | 说明 |
|---|---|
| 小程序 AppID、AppSecret | 更换 AppID 时同步填写该小程序的 AppSecret |
| AI 异常提醒 | 启用后，所有成功分析且 `alarm=true` 的结果共用一种提醒；标签为空仍触发 |
| 长期模板 ID 与字段 | 报警时间、设备编号、提示说明（及值）、所在位置（及值）的字段名。留空字段名表示发送时省略该字段 |
| 模板 27919 | 保留默认字段名；提示说明与所在位置都是枚举，按目标小程序获批模板填写，配置通用异常提示，点击详情查看模型标签 |
| `label_key` | 有获批自由文本字段的模板可填写（如 `thing5`）；卡片最多展示 20 字，详情保留最多 256 字 |
| 跳转页 | 默认 `pages/notifications/index`；自定义页面需在小程序中发布并处理 `ref` 参数 |
| 提醒间隔 | 60～86400 秒，接口建议间隔默认 60 秒；未设置、重置或旧设置低于 60 秒时按 60 秒限频 |
| 发送次数上限 | 默认 3 次，可设 1–10，已有显式值继续生效。每次实际微信发送（含令牌刷新后的第二次）各占一次；结果未知时停止重发 |
| 积压降级阈值 | 微信队列默认 300 秒，可设 1–86400 秒 |

配置加载：服务按全局配置版本热更新，在服务状态中核对 `push-server/wechat.notifications` 的生效 revision。

| 情况 | 行为 |
|---|---|
| 已配置 Admin，进程启动 | 读取当前发布版本 |
| 首次取得微信配置前 | 偏好设置可读写；内部事件 POST 返回 503/50300；微信发送 worker 等待配置 |
| 运行中 Admin 暂时不可用 | 沿用进程内最后有效的版本 |
| 尚无发布记录或未配置 Admin 地址 | 使用本地 YAML：`push.template_id/alarm_hint/location` 和 `wechat` 凭证；完整策略使用 `push.notifications`，结构与 Admin 的公开配置值一致，密钥按 AppID 从 `wechat.apps` 读取 |

#### 投递语义

- 每次识别请求的首次成功异常分析生成一条提醒，共用设备的 alarm 间隔；alarm 使用当前设备绑定的授权。
- 更换模板或 AppID 后，用户需要为新目标授权，旧目标的待发任务在发送前校验时终止。模板和 AppID 不变时，待发任务取发送时的有效字段映射、提示文案和跳转页。已开始调用微信的请求按原调用结果处理。
- 来源队列和微信队列分别上报待处理数、最老等待时间和采样时间。
- 用户事件记录保留 72 小时，终态微信投递记录保留 7 天。

Admin“服务配置 → 推送服务”中的 `event.delivery_policy`：

| 项目 | 默认值 |
|---|---|
| 报警有效期（来源和微信共用） | 从音频受理起 120 秒 |
| 来源提交上限（含首次） | 3 次 |
| 两段待发容量 | 32000 和 6400，按 32 个分片分配 |
| 每个 AppID 每秒速率 | 50 次。这是本地限速值，运营应按渠道配额调整 |

| 情况 | 处置 |
|---|---|
| 超过容量 | 进入 `skipped_overload` |
| 失去时效 | 停止发送 |
| 识别实例首次取得投递策略前 | 登记为 `policy_unavailable`，配置恢复后不补发 |
| 来源关闭，或本实例未配置 `push.server_url` | 登记为 `disabled`，配置恢复后不补发 |
| 内部密钥错误 | 暂停同一 push 目标，并自动进行只读鉴权探测 |
| 微信返回限流码 45009 或 45011 | 同一 AppID 的实例共用冷却时间：首次等待 2 秒，恢复探测再次限流时翻倍，最多 30 秒。冷却后只允许一个仍在有效期内的任务探测；微信受理后从每秒 1 次逐秒翻倍到配置速率。等待期间任务的原始截止时间和次数上限持续生效 |

#### 设备消息上线验收

1. 在微信公众平台为对应型号开通消息能力；VoIP 服务中的 AppID 和型号须与获批设备消息模板匹配。
2. 执行到 core 22 的迁移并更新服务，再发布小程序。已有账号授权保留，设备报警需要从设备卡片的“AI 识别”页单独授权。
3. 用绑定两台设备的账号仅授权一台设备，分别触发异常识别，确认微信只收到已授权设备的提醒。
4. 体验版验收时核对投递记录与对应的事件引用，用体验版直接打开 `/pages/notifications/index?ref=<id>` 查看详情。外发请求省略 `miniprogram_state`，消息卡片按正式版入口验收；正式版灰度或发布后再点击卡片验证跳转。

入口提示服务暂不可用时，检查小程序实际请求的域名，以及公网代理到 push-server 的 `/v1/push/user/capabilities` 路由。该接口未携带用户令牌时应返回 HTTP 401 和数值业务码 401。

#### 从 core 20 之前升级

1. 停止旧推送 worker 与来源发布器。
2. 执行至 core 020 迁移。
3. 发布 Admin、推送服务并配置 alarm 模板。
4. 启用新版识别生产者。

- 旧 crying、quarrel 配置及与 AppID、模板匹配的账号授权供在途旧事件使用；alarm 的提醒间隔单独设置。
- 已完成的长期授权继续有效；迁移前尚未回报的会话需要重新订阅。

### 固件升级服务

#### 升级已有环境

| 顺序 | 操作 | 继续条件 |
|---|---|---|
| 1 | 迁移前核对仍在分发的镜像。core 25 为已有发布记录填入构建号 `1`；实际构建号不同的包先下架，再按镜像的真实构建号建档 | 设备能从检查响应读取 `firmware_version` 和 `build_number`。只读取 `version` 的客户端需先适配 |
| 2 | 按[生产更新流程](#production-update)完成数据库迁移。OTA 需要 core 25 的表结构，运行账号需要 `ota_firmware_releases` 和 `device_ota_state` 的 DML 权限 | 迁移完成，运行账号可读写两张表 |
| 3 | 配套部署 Admin Web 和所有 admin-server 实例；从管理入口确认旧实例已退出，再创建具名来源草稿 | 固件管理接口使用 `firmware_version`。旧 Admin 可按记录 ID 发布，但无法执行来源能力检查 |
| 4 | 更新所有 device-server，从负载均衡或服务入口核对旧实例已退出流量 | 全部实例就绪后，再灰度发布具名来源的包或同版本的新构建 |

混合版本部署遇到 HTTP 400 时，先确认具体接口和处理请求的实例：

| 处理请求的版本 | OTA 检查接口 | 状态上报接口 |
|---|---|---|
| v1.5.0 | 拒绝 `firmware_family` 和 `build_number` | — |
| v1.5.1 | 接受这两个字段 | 拒绝 `build_number` |

#### 选择固件下载方式

两种方式都需要设备能匿名读取的 HTTP 或 HTTPS 下载地址。发布记录未指定固件来源时，只匹配默认来源的设备。

| 方式 | 部署与操作 |
|---|---|
| 填写链接 | 在「业务管理 → 固件升级」填写已有文件的 HTTP 或 HTTPS 地址、字节数和 SHA-256。保存草稿只登记文件信息 |
| 上传到 OSS 或兼容存储 | 在「系统管理 → 系统配置」启用 `system / ota.storage`，填写桶、区域、Endpoint、对象前缀、下载根地址和访问凭证。测试连接并发布后，通过 HTTPS 打开 Admin 上传文件。字段说明见[上传固件版本](admin/admin-server/README.md#上传固件版本) |

直传前的准备：

1. 确认凭证可写入固件前缀。测试连接会在此前缀写入或更新 `.upload-check`。
2. 内网对象存储还需在 Admin 的 YAML `ota_storage` 中配置相同的 Endpoint、Bucket 和寻址方式，供服务端核对测试目标。
3. 在桶上按 [OSS 浏览器直传的跨域设置](admin/admin-server/README.md#oss-浏览器直传的跨域设置)填写管理后台来源、允许的方法和请求头。
4. 从浏览器上传一份测试固件，确认 Admin 已保存草稿。修改 Endpoint 或桶后刷新管理页面。

- **上传上限**：默认 16 MiB，可设为 1–64 MiB。使用 Admin 的 `POST /v1/admin/ota/files` 中转时，反向代理的请求体上限还须为 multipart 表单预留空间。
- **配置生效**：首次发布动态配置前，Admin 使用 YAML 中的 `ota_storage`。发布后运行实例在 30 秒内加载配置，可通过上传能力接口核对生效的 revision。启动时无法确认已发布配置时，直传暂时关闭且 revision 为 -1，读取成功后恢复。
- **备份**：按 [Admin 密钥恢复说明](admin/admin-server/README.md#加密密钥与恢复)保留与固件存储凭据匹配的密钥和 ID。
- 关闭 `enabled` 后仍可填写外链。

#### 灰度验收与故障排查

1. 将 Admin 的 `device_internal_url` 指向 device-server 内网地址，默认 `http://127.0.0.1:9001`。通知检查使用内网接口 `POST /v1/internal/ota/notify-check`、共享的 `X-Internal-Key` 和含 `device_id` 的 JSON 正文。Device 的 MQTT 账号需要发布 `device/+/cmd` 和订阅 `device/+/ack` 的权限。
2. 选一台已绑定且在线的测试设备，核对板型、芯片、硬件修订和来源，加入灰度名单。通知设备检查后，按 [OTA 检查接口](api-reference.md#post-v1deviceotacheck)核对目标版本、构建号、文件大小和 SHA-256。
3. 在 Admin 核对设备的下载、重启和成功状态，再全量发布。需停止分发时下架该包，后续检查不会选中它。

**具名来源发布返回 HTTP 409、业务码 `40902`**：

- 检查 Admin 与 Redis 的连接。
- 至少需要一个在线 device-server，且每个在线实例的心跳都须声明 `ota.firmware_family`。
- 逐个核对 `SERVICE_INSTANCE_ID` 是否唯一，并在「服务状态」页确认实例健康。
- 心跳过期的实例不参与判断；还需从流量入口确认旧实例已下线，再重试发布。

## 6. 相关文档

| 主题 | 文档 |
|---|---|
| Admin 功能、RBAC、配置中心和任务 | [Admin Server README](admin/admin-server/README.md) |
| 业务接口 | [API Reference](api-reference.md) |
| 设备接入流程 | [设备接入指南](device-integration.md) |
| 本地开发联调 | [本地开发联调部署](deployment-local.md) |
