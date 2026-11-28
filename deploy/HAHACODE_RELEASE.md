# HaHaCode 镜像发布

在 HaHaCode 仓库提交改动，从 GitHub Actions 运行 **HaHaCode Release**，为同一官方基线的每次构建分配新的序号。构建作业按摘要拉回 Linux AMD64 镜像并核对版本和 Git 提交，运行摘要提供可部署的固定镜像引用。应用镜像发布到 `ghcr.io/baisuipingan/hahacode-sub2api`，办公工具镜像发布到 `ghcr.io/baisuipingan/hahacode-office-tools`。生产发布使用同一提交通过 CI 和安全扫描的镜像。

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

如部署使用不同的基础文件、覆盖文件或环境文件，设置 `HAHACODE_BASE_COMPOSE`、`HAHACODE_RELEASE_COMPOSE`、`HAHACODE_ENV_FILE`。主应用的聊天和办公服务启动开关是 `OFFICE_AGENT_ENABLED`。它默认关闭，开启后还需在后台配置工作台功能、所在模型分组和私有存储。

工作台每次模型调用的部署输出上限默认是 8,192 tokens。可在部署目录的 `.env`（或 `HAHACODE_ENV_FILE`）中填写 `OFFICE_AGENT_MAX_OUTPUT_TOKENS`，支持 128–32,768。更新后使用同一基础 Compose 文件和 HaHaCode 覆盖文件重建应用容器。直接使用应用配置文件的部署可填写 `office_agent.max_output_tokens` 并重启应用。工作台配置显示当前部署上限和每个模型实际生效的额度，单模型设置和能力档案可以进一步降低调用上限。

同机反代部署应将 `BIND_HOST` 设为 `127.0.0.1`。在兼容转发 IP 开关关闭时，用 `SERVER_TRUSTED_PROXIES` 指定应用实际看到的反代地址，并让代理覆盖客户端传入的转发 IP 头。私有 R2 存储还需在 Cloudflare 确认已关闭开发 URL 和任何公开自定义域名。后台连接测试只验证配置的 S3 入口。

独立联网搜索可在后台配置供应商与美元单价。调用和结算规则见 [HaHaCode 联网搜索 API](../docs/HAHACODE_SEARCH_API.md)。

发布会备份当前 PostgreSQL 和环境文件，校验 gzip 和 PostgreSQL 归档目录，记录待发布信息后只重建应用容器。健康检查会验证实际运行的镜像 ID、应用版本及健康端点。通过后在 `hahacode-releases/` 留存当前、上一版及历史记录。备份和环境文件包含敏感数据，保存时保留文件权限。

每次发布或回滚成功后，本机发布备份保留至少最近 7 份、最近 14 天内的全部备份，以及当前、上一版或待处理发布引用的备份。`HAHACODE_KEEP_RELEASE_BACKUPS` 和 `HAHACODE_RELEASE_BACKUP_GRACE_DAYS` 可按容量调整。应用后台的独立备份使用自己的保留设置。

同一 schema epoch 的 `image-only` 版本可执行 `./hahacode-release.sh rollback`。跨 epoch 或标记为 `backup-required` 的发布失败时，先停止业务写入，读取 `pending.json`、`current.json` 和备份记录，在独立数据库验证恢复。复核备份之后收到的充值和用量，以及外部文件变更，再决定恢复窗口。验证可用后按照复核结果切镜像或恢复数据库。确认运行的镜像、数据和发布记录一致后，归档 `pending.json`。
