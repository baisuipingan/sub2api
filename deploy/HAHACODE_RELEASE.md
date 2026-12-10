# HaHaCode 发版

在开发机上一条命令完成：本机交叉编译 linux/amd64 镜像、推到 GHCR、等同一提交的 CI 通过、再按 digest 部署到服务器。

```bash
git commit -am '...'          # 改动先提交到 main
./deploy/hahacode-ship.sh     # 自动选下一个序号 haha.N
```

最后一行是 `[ship] DONE: <version> is live` 就是发版成功。任何一步失败都会打印 `[ship] FAILED: 原因` 并停下，后面的步骤不会执行；CI 没通过时服务器不会有任何变化。

## 脚本做了什么

| 步骤 | 内容 | 失败时 |
|---|---|---|
| 1 source | 必须在 `main`、工作区干净；本地领先就推送，分叉就停；核对 `.hahacode-release.json`、`VERSION` 和上游 tag | 什么都没发生 |
| 2 server state | 读服务器 `current.json`；有 `pending.json` 就停；epoch 不能变小；迁移有改动但 epoch 没变就停（见下文） | 什么都没发生 |
| 3 version | 取线上序号 +1，跳过 GHCR 上已存在的 tag | 什么都没发生 |
| 4 checks | 本机跑部署脚本测试 | 什么都没发生 |
| 5 build | `docker buildx` 构建 linux/amd64：前端和 Go 在本机原生编译，只有运行层走模拟；推到 GHCR 并取 digest | 镜像未用，序号作废 |
| 6 verify | 按 digest 拉回，核对架构、二进制版本和 commit、全部标签 | 镜像未用，序号作废 |
| 7 CI | 等这个提交的 `CI` 和 `Security Scan` 都成功（第 5、6 步期间它们已经在跑） | 镜像未用，序号作废 |
| 8 deploy | 服务器上的部署脚本和 overlay 与仓库不一致就先同步；调用 `hahacode-release.sh deploy <digest>`；确认 `current.json`、无 `pending.json`、健康检查 | 见「回滚」 |

服务器端的 `hahacode-release.sh deploy` 会加锁、检查磁盘、备份 PostgreSQL 和 `.env` 并校验、只重建应用容器、校验运行的镜像 ID / 版本 / `/health`，成功后轮转备份。

## 数据库迁移

`.hahacode-release.json` 决定回滚方式：

| 情况 | `schema_epoch` | `database_rollback` |
|---|---|---|
| 没有迁移，或旧镜像仍能正常读写新库 | 不变 | `image-only` |
| 旧镜像读不了新库（新表被依赖、字段语义变化、数据被改写） | 加 1 | `backup-required` |

迁移有改动但 epoch 没变时脚本会停下。确认旧镜像能用新库后，加 `--migrations-reviewed` 重跑；否则改 `.hahacode-release.json` 提交后再跑。

## 回滚

`image-only` 且 epoch 没变：部署失败时服务器脚本会自动切回旧镜像。上线后想退回，执行：

```bash
ssh hahacode 'cd /opt/sub2api/deploy && set -a && . ./hahacode-release.env && set +a && ./hahacode-release.sh rollback'
```

其他情况（`backup-required`、跨 epoch、留下了 `pending.json`）不能直接回滚：

1. 停止业务写入。
2. 读 `pending.json` / `current.json` 里的备份路径，用 `gzip -t` 和 `pg_restore --list` 确认备份完好，在独立数据库里恢复验证。
3. 核对备份之后的充值、用量和外部文件变更，决定恢复窗口。
4. 切镜像或恢复数据库；镜像、数据、发布记录三者一致后，把 `pending.json` 移到 `hahacode-releases/records/`。

拿不准时按第二种处理。

## 一次性准备

开发机：

- Docker 能运行 linux/amd64（Kiri、Docker Desktop 均可）；`docker login ghcr.io`，令牌需要 `write:packages`。
- `gh auth login`，令牌需要 `repo`、`workflow`。
- `~/.ssh/config` 里配置别名 `hahacode`（HostName、Port、User root、IdentityFile）。

服务器（`/opt/sub2api/deploy`）：

- `hahacode-release.env`，权限 600，只放这 5 个变量：`HAHACODE_DEPLOY_DIR`、`HAHACODE_SERVICE`、`HAHACODE_DB_CONTAINER`、`HAHACODE_HEALTH_URL`、`HAHACODE_IMAGE_REPOSITORY`。部署用的基础文件、overlay 或环境文件不在默认位置时，再加 `HAHACODE_BASE_COMPOSE`、`HAHACODE_RELEASE_COMPOSE`、`HAHACODE_ENV_FILE`。
- `docker login ghcr.io`，令牌只需要 `read:packages`。
- 不要手动改 `postgres_data/`、`hahacode-releases/backups/`、`current.json`、`previous.json`、`release.lock`。备份保留最近 7 份、14 天内全部，以及当前、上一版、待处理发布引用的备份，可用 `HAHACODE_KEEP_RELEASE_BACKUPS`、`HAHACODE_RELEASE_BACKUP_GRACE_DAYS` 调整。

可选的环境变量见 `./deploy/hahacode-ship.sh --help`，例如构建镜像源 `HAHACODE_GOPROXY`、`HAHACODE_NPM_REGISTRY`。

部署后的功能配置见 [HAHACODE_CONFIG.md](HAHACODE_CONFIG.md)。
