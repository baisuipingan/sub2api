# HaHaCode 镜像发布

## 同库双实例切换

默认不设置 `HAHACODE_ROLLOUT_ROLE`，单实例安装、迁移与启动流程保持不变。以下两个角色仅用于已经安装、运行在标准计费模式且迁移清单相同的实例。发布工具需要在启动容器时显式传入该变量。两个角色都会校验数据库迁移记录，发现缺失、未知或校验不符时退出。两者都保留其他进程正在使用的并发名额和排队计数。

1. 先确认旧版和目标镜像、迁移文件、备份和回切路径。锁定发布，保留旧入口配置，按容器并行运行时的总连接数核对数据库容量。
2. 在第二个回环端口启动新镜像，传入 `HAHACODE_ROLLOUT_ROLE=bridge`。使用独立应用目录和日志，共享数据库、Redis、登录配置和文件存储。该进程处理网关、工作台与计费，不启动共享定时任务、原始请求采集或归档上传。
3. 检查就绪状态。只改入口的后端目标并平滑重载，直接把新请求交给临时实例。保留已建立的长连接。确认新连接持续命中目标，再等旧代理进程、旧容器连接、后台操作与结算完成。旧实例仍有工作时保留它。
4. 旧版退出后，在原端口用同一个新镜像和原数据卷启动 `HAHACODE_ROLLOUT_ROLE=primary`。这个角色负责常驻任务和原始数据归档。同一时间只运行一个常驻实例。确认新主进程就绪和原归档目录恢复后，把新流量交给它，再等临时实例排空退出。
5. 若第一次切换后验证失败且旧实例仍健康，恢复旧入口，临时实例继续完成在途请求。若已停止旧实例，保持临时实例接流量，优先恢复同一新版的主进程。旧单实例镜像可能在启动时清空同伴的并发计数，禁止直接与仍在服务的临时实例混跑。恢复数据库另行决策。

容器内的两个角色均提供只读 Unix 套接字 `/tmp/hahacode-rollout/status.sock`，设置了 TMPDIR 时使用该临时目录。通过套接字请求 `GET /` 可以核对角色、提交、数据库和 Redis 连接、本进程请求、工作台及计费队列。退出前应确认接入已切走，计数稳定，活动连接与队列归零，提交和完成的用量任务数相同，且无丢弃、失败或待补结算。现有 `hahacode-release.sh deploy` 仍是单实例重建命令，不会执行这套双实例编排。

## 常规镜像发布

发布序号 `sequence` 按 `.hahacode-release.json` 中的 `upstream_version` 单独计数。每次升级官方版本，首次构建从 `1` 开始。同一官方版本后续构建按 `2`、`3` 递增。例如官方版本升级到 `0.2.31` 时，首个镜像为 `0.2.31-haha.1`，第二个为 `0.2.31-haha.2`。发版前核对目标版本已有的镜像标签，保留已发布的标签和摘要供回退。

在 HaHaCode 仓库提交改动，从 GitHub Actions 运行 **HaHaCode Release**，为同一官方基线的每次构建分配新的序号。构建作业按摘要拉回 Linux AMD64 镜像并核对版本和 Git 提交，运行摘要提供可部署的固定镜像引用。应用镜像发布到 `ghcr.io/baisuipingan/hahacode-sub2api`。生产发布使用同一提交通过 CI 和安全扫描的镜像。`office_tools` 默认不勾选，该选项只用于构建旧办公节点镜像，浏览器工作台不需要。只有在需要部署旧办公节点时才勾选。

生产主机只负责备份、拉取镜像、切换容器和健康检查。需要在开发机排查构建时，使用下面的命令。


```bash
# 本地构建并检查二进制版本和镜像标签
./deploy/hahacode-release-image.sh ghcr.io/your-org/hahacode 1

# 发布到已登录的镜像仓库，记录输出的 repository@sha256:digest
./deploy/hahacode-release-image.sh ghcr.io/your-org/hahacode 1 --push
```

`.hahacode-release.json` 指定官方基线和数据库兼容性。引入托管 Key、搜索用量或其他旧版无法读取的数据时，发布策略使用 `backup-required`。只有数据库仍兼容前后两个镜像时，才将发布标记为同一 schema epoch 的 `image-only`。

把 `hahacode-release.sh` 和 `docker-compose.hahacode.yml` 放入已确认的 HaHaCode 部署目录。覆盖文件中的服务名需与现网 Compose 应用服务一致。沿用现网项目名、挂载、反代和数据库配置。若 Compose 项目名由参数指定，设置同一个 `COMPOSE_PROJECT_NAME`。

```bash
export HAHACODE_DEPLOY_DIR=/path/to/hahacode
export HAHACODE_SERVICE=sub2api
export HAHACODE_DB_CONTAINER=hahacode-postgres
export HAHACODE_HEALTH_URL=http://127.0.0.1:8080/health
export HAHACODE_IMAGE_REPOSITORY=ghcr.io/your-org/hahacode

./hahacode-release.sh status
./hahacode-release.sh deploy ghcr.io/your-org/hahacode@sha256:<digest>
```

如部署使用不同的基础文件、覆盖文件或环境文件，设置 `HAHACODE_BASE_COMPOSE`、`HAHACODE_RELEASE_COMPOSE`、`HAHACODE_ENV_FILE`。在后台「工作台设置」开启浏览器原生对话和办公工具，选择模型分组和可用模型。启用私有云文件时配置并测试对象存储。`OFFICE_AGENT_ENABLED` 是旧节点配置，当前用于旧派发记录的定期清理。

在「工作台配置 → 对话模型」管理输出预算。「跟随模型」使用上游默认，要求显式输出参数的协议按档案取值。需要统一限制时可选择「统一限制」，也可在单模型高级设置配置较低的上限。保存后对新提交的工作台对话生效。

「工作台配置 → 对话模型 → 能力档案目录」可下载或导入档案 JSON，也可恢复内置目录。导入前可下载当前版本留存。导入的同 ID 档案覆盖内置值，其余内置档案继续可用。更新仅对新提交的工作台对话生效，无需重新发布应用。

同机反代部署应将 `BIND_HOST` 设为 `127.0.0.1`。在兼容转发 IP 开关关闭时，用 `SERVER_TRUSTED_PROXIES` 指定应用实际看到的反代地址，并让代理覆盖客户端传入的转发 IP 头。私有 R2 存储还需在 Cloudflare 确认已关闭开发 URL 和任何公开自定义域名。后台连接测试只验证配置的 S3 入口。

独立联网搜索可在后台配置供应商与美元单价。调用和结算规则见 [HaHaCode 联网搜索 API](../docs/HAHACODE_SEARCH_API.md)。

「工作台设置 → 扩展与连接器」可控制内置插件、用户导入和只读 MCP 连接。部署默认关闭用户自行填写的 MCP 地址。启用平台 OAuth 连接器时，在授权服务注册支持 PKCE S256 的公开客户端，将后台显示的回调地址加入允许列表，并配置 MCP 资源、授权和令牌端点及只读 scope。MCP 和令牌端点须允许工作台来源的跨域读取。用户在会话内登录后选择可读的资源，访问令牌保存在当前浏览器标签页的内存中。关闭标签页、更换浏览器或令牌失效后可重新登录。


发布会备份当前 PostgreSQL 和环境文件，校验 gzip 和 PostgreSQL 归档目录，记录待发布信息后只重建应用容器。健康检查会验证实际运行的镜像 ID、应用版本及健康端点。通过后在 `hahacode-releases/` 留存当前、上一版及历史记录。备份和环境文件包含敏感数据，保存时保留文件权限。

每次发布或回滚成功后，本机发布备份保留至少最近 7 份、最近 14 天内的全部备份，以及当前、上一版或待处理发布引用的备份。对应数据库备份已删除的环境文件副本，超过同样的宽限期后也会清理。`HAHACODE_KEEP_RELEASE_BACKUPS` 和 `HAHACODE_RELEASE_BACKUP_GRACE_DAYS` 可按容量调整。应用后台的独立备份使用自己的保留设置。

同一 schema epoch 的 `image-only` 版本可执行 `./hahacode-release.sh rollback`。跨 epoch 或标记为 `backup-required` 的发布失败时，先停止业务写入，读取 `pending.json`、`current.json` 和备份记录，在独立数据库验证恢复。复核备份之后收到的充值和用量，以及外部文件变更，再决定恢复窗口。验证可用后按照复核结果切镜像或恢复数据库。确认运行的镜像、数据和发布记录一致后，归档 `pending.json`。
