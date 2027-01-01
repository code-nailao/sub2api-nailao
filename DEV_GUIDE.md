# Sub2API 开发指南

本指南在固定上游版本的[原版指南](https://github.com/Wei-Shaw/sub2api/blob/b0fa9f3e6eeab1968a53e1289b69daa4bb40ca2b/DEV_GUIDE.md)基础上，按本仓库实际依赖与流程整理。保留原生 Go / Ent / Vue / pnpm 开发方式。

## 开始前

读 [AGENTS](AGENTS.md) 和 [二开差异总表](SOURCES.md)。从最新 `main` 按类型创建短期分支（新功能 `feature/<主题>`、修复 `fix/<主题>` 等），规范见[工作区规范](docs/sources/WORKSPACE.md)。改动先有 issue，PR 正文关联它或写明为什么没有，写法见同一文档的“Issue 与 PR”。不要直接合并上游 `main`：上游同步是单独任务，需要更新固定基线、检查二开差异并做回归。

## 工具链以仓库文件为准

| 项目 | 来源与约定 |
| --- | --- |
| Go、模块依赖 | [backend/go.mod](backend/go.mod)（当前 Go 1.27.5）；Portal、媒体引擎和价格服务与 Main 使用同一工具链，升级时同步核对扩展的 `go.mod`、CI 与构建镜像 |
| ORM / HTTP | Ent + Gin；改 schema 或 interface 时同步生成代码和测试替身 |
| 前端 | Vue 3 + TypeScript + Vite、Nuxt UI（Vue 模式）、Tailwind CSS 4；以 [package.json](frontend/package.json) 和 `pnpm-lock.yaml` 为准，固定 pnpm 9.15.9，不混用 npm/yarn 锁文件 |
| PostgreSQL / Redis | 使用独立的本地或测试实例，不连接任何生产库、Redis 或凭据 |
| 原版基线 | [.upstream-sub2api](.upstream-sub2api)，不从旧分支或 README 推断版本 |

依赖升级时一起核对锁文件、Go 指令、构建镜像、CI 和安全扫描；不为通过测试静默换版本。数据库口令放在本地私有配置里，不写入文档或提交。

## 模块与修改位置

| 目录 | 职责 |
| --- | --- |
| `backend/cmd/server`、`backend/internal` | 进程入口、HTTP、服务和持久化；改动优先复用原版实现 |
| `backend/ent/schema`、`backend/ent`、`backend/migrations` | 数据结构、生成代码和迁移；不修改已有迁移的字节 |
| `frontend/src` | 原版页面、状态和 API 客户端；二开组件集中在 `features/sources/`，原版文件只保留小挂接 |
| `extensions/sources-brand` | 品牌色板与外观偏好 |
| `extensions/sources-portal` | 首页与编辑器、上游余额、工作台授权、智商检测等独立服务 |
| `extensions/sources-pricing-feed` | 只读公开模型广场的价格协议适配，独立构建和持久快照 |
| `extensions/sources-media-engine` | 媒体引擎（持久图片任务引擎） |
| `extensions/sources-monitor-*` | 渠道状态页的本地预览，不进入生产构建 |
| `scripts/sources_extensions` | 基线获取、核心差异和扩展边界检查，公开目录与 PR 正文检查 |
| `scripts/sources_release` | 固定源码构建、CI 结果核对、镜像发布 |
| `deploy/sources` | 固定槽位部署工具和迁移检查，见[发布与部署](docs/sources/DEPLOY.md) |
| `docs/sources` | 二开设计文档，见[索引](docs/sources/README.md) |

各扩展有自己的依赖和测试，前端统一命令不能代替它们的验证。

## 本地命令

在自己的分支和工作区运行。按改动范围选择检查。

```sh
# 前端：安装固定依赖、启动开发服务器
cd frontend
pnpm install --frozen-lockfile
pnpm dev

# 前端：类型、只检查 lint、一次性测试与构建
pnpm typecheck
pnpm lint:check
pnpm test:run
pnpm build
```

`pnpm lint` 会自动修复；只检查时用 `lint:check`。修改依赖要一并提交 `pnpm-lock.yaml`。交互或样式变化要在真实浏览器中检查桌面、手机和不同权限，编译成功不等于页面验收。

主站前端全量测试分片可以在 **Main Frontend Vitest Observation** 手动运行。也可用 Node 24、固定 pnpm 和已安装的锁定依赖，在仓库根目录运行：

```sh
python3 -B scripts/sources_validation/vitest_shards.py
```

同一运行器先跑一次未分片全量，再并行跑三片。两轮各限三个 worker，禁用 Vitest 结果缓存。观察运行记录每片耗时、并行总耗时和各片进程耗时之和。耗时比较还需核对 Actions 的排队和依赖准备时间。脚本按 Vitest 实际发现清单核对文件，并比较两轮的用例和状态。失败、缺片、重复、未执行或超时均报失败。两轮状态不一致的用例需要单独复跑。排查时可用 `--output` 指定一个尚不存在的本地目录，保留合成测试的原始 JSON 和日志。原有 lint、类型检查和关键用例继续由 `make test-frontend` 检查。

```sh
# 后端
cd backend
make test-unit
make test-integration
# 按影响范围选择包或用例，必要时加 -race
# go test -tags=unit ./internal/<package> -run '<TestName>'
# go test -race -tags=integration ./internal/<package> -run '<TestName>'
golangci-lint run ./...

# 修改生成源后按 backend/Makefile 重新生成并检查差异
make generate
```

CI 中的后端单元测试使用 `scripts/sources_validation/unit.sh`：它把一个测量整个进程堆内存的原版用例放到单独进程执行，其余用例照常运行，不跳过也不放宽任何用例。

组合标签数据库回归是独立的后端必过项。在有隔离 Docker 测试环境时，从 `backend/` 运行 `go test ../scripts/sources_validation/combined_postgres*.go` 和 `go run ../scripts/sources_validation/combined_postgres.go`。入口按 Go 工具链实际选择的文件发现 `internal/service` 中仅组合标签编译的顶层测试，不依赖名称前缀；漏跑、重复或跳过即失败。不要连接业务数据库。


集成验证使用 `scripts/sources_validation/integration.py`：`other` 从 Go 包清单中精确排除 service，`service` 编译一次后按耗时分为 `TestO` 与补集两个独立进程，运行后校验测试清单。可选的外部测试显式记录跳过，不能计入通过。仓库变量 `CI_INTEGRATION_MODE` 切到串行策略时由 `all` 还原原版完整入口，组合标签数据库检查仍然独立必跑。

后端作业使用本地组合动作 `.github/actions/go-cache`。模块缓存由依赖和工具链标识，构建缓存按任务族和源码树更新；仅调整版本不新存整份缓存，Go 仍自行核验具体编译输入，任何缓存命中都不代替测试。只有主线 push 的指定作业可保存，PR 仅读取。必要时通过 `CI_GO_CACHE_MODE` 退回旧合并缓存，不清空共享缓存。

服务包集成作业分别记录编译、用例发现和两个分区的执行耗时。需要评估预热时，可在 main 手动运行 [Integration cache observation](.github/workflows/integration-cache-observation.yml)。它使用与正式服务包集成相同的工具链、构建标签和包，分别使用现有缓存、空构建缓存，以及同一运行器刚填充的构建缓存编译。模块依赖提前准备，编译期间禁止再下载模块。工作流只读远端缓存，编译产物只用于计时，不运行测试。独立实验结果不参与合并和发版门禁。

对照时从实验摘要取编译时间、缓存命中类型和占用，从作业查看恢复耗时、排队及整条 CI 耗时。未恢复缓存时检查恢复作业日志以区分普通未命中和工具故障。同一运行器的预热结果不包含缓存上传或下载，也不代表 CI 墙钟收益。只有在多次同类运行中确认节省覆盖缓存传输和额外运行器成本，并缩短整条 CI 的关键路径，才评估保留专用缓存。

集成测试先确认使用专用的数据库、Redis 和网络；真实支付、模型和 SMTP 出口默认不可达。给 interface 加方法后补全测试替身；Ent 生成物和 schema 一起提交，避免只交半套代码。

管理端 PostgreSQL 集成夹具在 `/tmp` 下创建独立私有目录，仅监听 Unix socket 并在结束后清理，目录长度不依赖检出路径或 `TMPDIR`。定向验证可运行 `go test -tags=integration ./internal/handler/admin -run '^TestAdmin(Deposit|UsageLookup)Postgres$' -count=1`；仍需本机 PostgreSQL 工具，不读取应用数据库连接配置。

### 独立模块与本机联调

仓库根目录不是 Go 模块。Main 的 Go 命令在 `backend/` 执行，Portal 的 Go 命令在 `extensions/sources-portal/` 执行；不要从根目录运行 `go test ./extensions/sources-portal/...`。例如只检查首页与内容管理时，从仓库根执行：

```sh
(cd extensions/sources-portal && go test ./... -run 'Home|Content')
(cd extensions/sources-portal && go build ./...)
node extensions/sources-portal/webapp/src/plaza.test.mjs
pnpm --dir extensions/sources-portal/webapp install --frozen-lockfile
pnpm --dir extensions/sources-portal/webapp test:ui
pnpm --dir extensions/sources-portal/webapp build
```

Portal 的 Go 构建不会构建 Vue 页面，页面改动须另跑上面的前端构建。Main 前端定向测试使用 `pnpm test:run <spec 路径...>`，按改动选择用例；成功的定向测试不等于全量测试通过。

本机验收应覆盖主站入口：主站首页加载 Portal 首页，管理员从主站菜单进入首页内容编辑器，再检查系统设置和创建密钥弹窗。Main 与 Portal 使用同一个浏览器 origin；`/api/v1/*` 仍由 Main 应答，Portal 的路径见[同源部署](extensions/sources-portal/README.md#同源部署)。仅打开独立的 Portal 预览，不能证明主站登录、菜单与推荐分组已经联通。

记录实际运行的提交、前端产物和数据来源。使用真实本地 Main 与合成分组时，明确说明数据是合成的；使用 [Portal 浏览器夹具](extensions/sources-portal/README.md#测试与回退)时，明确说明身份与接口是模拟的。验收中的服务保留到用户检查完成，再按本次记录的 PID 和资源归属清理，不能按端口或进程名批量结束其它任务。

## 二开检查

```sh
python3 scripts/sources_extensions/fetch_baseline.py     # 拉取固定原版提交到本地引用（core_parity 需要）
python3 scripts/sources_extensions/core_parity.py        # 核心文件路径与哈希
python3 scripts/sources_extensions/check_boundaries.py   # 扩展不依赖 Sub 内部包、SQL 或管理员余额接口
python3 deploy/sources/migration_lint.py --base origin/main  # 新迁移只扩展结构
python3 -m unittest discover -s deploy/sources -p 'test_*.py'
python3 -m unittest discover -s scripts/sources_release -p 'test_*.py'
python3 -m unittest discover -s scripts/sources_extensions -p 'test_*.py'
PR_BODY="$(cat <正文文件>)" python3 scripts/sources_extensions/check_pr_issue.py  # 开 PR 前检查正文是否关联了 issue
```

- 对照 [SOURCES](SOURCES.md) 找到受影响的能力；原版已支持的能力优先沿用原实现。
- 核心改动审查后登记到 `docs/sources/CORE-PATCHES.json`，再运行 `core_parity.py`。它只核对路径和哈希，不代替业务测试。
- 模型映射、Key、钱包、分组或价格的变化，先弄清身份和配置语义；不要用删账号重建、恢复旧库或重放未知请求来“修复”。
- 运行时、资金或迁移相关的变化需要相应的真实验证（真实 PostgreSQL、并发、中断恢复）；失败、跳过和未验证的边界写在 PR 里。
- 提交前检查 `git diff --check`、暂存范围和敏感信息（见 AGENTS 的“公开仓库的边界”）。

## 部署脚本检查

主线的常规部署检查在 Ubuntu 上执行。Apple 容器生命周期测试依赖原生 `plutil`，只有 Apple 容器脚本、对应生命周期测试、该脚本直接复制的初始化模板或 `deploy/tests/fixtures/bin/` 夹具的变更才需要 macOS。普通业务、发布元数据、CI 工作流与分类器维护只走 Linux。无法确定变更范围时执行完整检查。手动触发 CI 也会执行全量测试。

区分原生检查耗时：作业创建至首个步骤开始为调度与准备时间，步骤开始至完成为执行时间。无运行器且无步骤是未启动；已有步骤再取消属于运行中断；断言失败按测试失败处理。不要把取消计为成功，未启动时可只重跑失败作业。

调整判定范围时，先安装 `.github/release-tools/requirements-release.txt` 中的依赖，再运行 `python3 .github/release-tools/test_backend_ci.py`。若新增 Apple 测试依赖，将对应路径及测试用例一起补上。

## 发布

发布由维护者执行，不是开发步骤。合并到 `main` 不自动发版；版本号、CHANGELOG 和 tag 由发布负责人更新。打 tag 后 CI 构建并发布镜像，部署使用 `deploy/sources/deploy.py`，设计与步骤见[发布与部署](docs/sources/DEPLOY.md)。

紧急修复已定版时，把同一项修复、测试、版本登记和发布说明放进同一个修复 PR，关联修复 issue。先复核自上个发布版本以来的全部变更及组件范围，不混入无关功能；不确定版本时仍单独准备版本 PR。合并进主线后照常验证，不能凭 PR 成功直接发布。

仅常规补丁版的纯元数据 PR 可以走快速检查。分类读取 Git 对象而不是分支名，只接受 VERSION、变更日志、发布说明、该文件的核心登记及可选的新增组件范围。保留发布工具、扩展边界、登记、部署、公开树、issue 和独立安全检查。混改、无法证明完整性时不减项；非法登记或范围直接失败。仓库变量 `CI_RELEASE_METADATA_MODE` 控制观察、启用和关闭，默认只记录判断。用真实版本准备 PR 对照验证后才启用；主线和手动检查不减项。


CHANGELOG 用中文写，面向用户，参考原版 sub2api 的发布说明格式：每个版本一条短总述，条目按「新增功能」「优化改进」「Bug 修复」「破坏性变更」归类，没有的类别不写。写清楚用户能感知到什么变化，不写内部实现细节和纯工程改动。

原生部署脚本检查在 macOS 上运行，测试容器命令由仓库夹具提供，JSON 提取仍使用系统原生 `plutil`。排队和执行分别统计：若作业取消且未分配执行器、没有测试步骤，应先读运行器注解，再仅重跑失败作业；有真实测试失败时必须检查断言，任何取消均不是通过。
