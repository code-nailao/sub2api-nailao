# Main 固定发布工具

本目录是一套固定的发布工具：在一台 Docker 主机上，用两个固定槽位轮流替换 Main serving 和唯一后台，Nginx 只引用固定的 upstream 名称。工具不随版本修改；如果某次发版需要改它们，先停下来走 PR，不要在服务器上现场修。

| 文件 | 作用 |
| --- | --- |
| `deploy.py` | 唯一的发布入口：`main <image>`、`rollback`、`status`、`watch`、`adopt`，以及 Main 路由预览和同步 `route [--sync]` |
| `legacy_standby.py` | 显式旧状态迁移和遗留容器退役，由 `migrate-state`、`retire-legacy` 调用 |
| `serving_retirement.py` | 接流实例的代际、引用和延迟退役记录，由发布流程及 `retire-pending` 调用 |
| `preparation.py` | Main 一次性准备操作的持久记录，以及 `resume`、`abort` 的核验 |
| `portal.py` | Portal 的发布逻辑，由 `deploy.py` 的 `portal <image>`、`portal-rollback`、`portal-status`、`portal-adopt` 调用（见下文“Portal”） |
| `migration_lint.py` | CI 检查：新迁移只能扩展结构，破坏性变更必须放进带 `contract` 的迁移 |
| `sources-main-watch.service` | 常驻监测（只写 journal，第一版不推送） |

以下命令中的 `<host>` 是部署主机，`ghcr.io/<owner>/<image>@sha256:<digest>` 是本次发布的镜像（始终用 digest 固定）。

## 发布前确认组件与版本

发版负责人先核对私有交接清单里的配置变更。涉及首次启用 Passkey 时，按[开关与来源核对](#passkey-启用与回退检查)确认管理端版本，再决定本轮是否可加载 WebAuthn 配置。

开发完成、本机验收、合并、发布镜像和部署是不同状态。先按依赖顺序合并功能 PR，再从最新 `main` 准备版本号与 CHANGELOG 的发版 PR；合并后确认该提交的 CI，通过后才创建与 VERSION 一致的 tag。构建与发布流程见[发布与部署](../../docs/sources/DEPLOY.md#构建)。本机检查不能代替发布流程要求的同提交 CI。

`release-images.json` 中的 Main 和 Portal 是**两个独立镜像**。核对清单的版本、源码提交及各组件 digest，分别用 `images.main` 和 `images.portal` 的仓库与摘要部署，不能共用一个 digest。默认发布范围包含二者，少数历史版本的范围由 `.github/release-tools/component-scopes.json` 固定；有 Portal 改动的版本必须包含 Portal 镜像。

涉及 Main 设置字段和 Portal 页面一起变化时，先运行下文的 Main 发布，确认 `status` 与接口正常，再运行 [Portal 发布](#portal)并确认 `portal-status`。`deploy.py main` 不会更新 Portal 首页或内容编辑器。两次发布共用发布锁，顺序执行，不并发启动；其中一项失败时分别记录实际运行版本与恢复结果，不能把整组标成已上线。

### Passkey 启用与回退检查

1. 首次启用前保留已验证的密码登录、二步验证和账号恢复路径。若已在使用 Passkey，先核对原设置和存量凭据依赖的 RP ID，不套用首次启用流程。
   - **先确认管理后台和前端都包含修复。** 旧版或版本不明时保持两角色 WebAuthn 禁用，先按正常流程发布修复版。等切流和守护成功，确认管理路由已指向修复版。暂停中的候选 serving 无法代替这一步。重新打开管理页，避免旧标签页提交未编辑的 OIDC 设置。
   - 只向已修复的后台经管理员鉴权 `PUT /api/v1/admin/settings`，单独提交 `{"passkey_enabled":false}`。确认请求和业务均成功，比较保存前后的 OIDC PKCE、ID Token 校验、密码、TOTP、会话绑定和敏感操作验证，任何异常都停止投放。不要回填未指定的 OIDC 设置。部署未配置时，读到的关闭状态不能证明已保存。**部署配置有效且数据库没有开关记录时，原版默认开启。**
   - 若设置回包携带 `settings_committed=true` 和 `settings_refresh_required=true`，写入已经提交，`changed_keys` 只列实际变动键。通过管理 GET 核对当前值，不重发 PUT。若回读仍不可用或没有明确提交回执，暂停后续投放。OIDC 编辑返回 `409 OIDC_SETTINGS_CHANGED` 时本次未写入，先核对另一管理员的修改，保留草稿。
   - 仅在以上步骤完成、旧槽已完成退役且通过复用预检后进入获准的配置轮换。若本次只能轮换一次，先发布修复并预存关闭，将配置投放延后。不要原地重启接流或并行拉起后台。
2. 在 `env_files.serving` 和 `env_files.background` 对应的受控配置中同步下面的字段，替换全部占位符。RP ID 用主站登录页的纯域名，来源只填写经核准的浏览器 HTTPS origin，包含非默认端口，不含路径、尾斜杠、查询或通配符。不把反代上游、其他子站或候选预览入口加入来源。两个角色共享原数据库、Redis 和鉴权配置。

   ```dotenv
   WEBAUTHN_ENABLED=YOUR_ENABLE_FLAG
   WEBAUTHN_RP_ID=YOUR_MAIN_DOMAIN
   WEBAUTHN_RP_ORIGINS=YOUR_MAIN_HTTPS_ORIGIN
   WEBAUTHN_RP_DISPLAY_NAME=YOUR_SITE_NAME
   ```

3. 启用标志取布尔真值。通过正常 Main 发布流程校验两个角色并在新进程启动时加载配置，保持后台文件锁和旧实例排空。切换后从「系统设置 → 安全与认证」核对依赖方配置和开关，再确认 `GET /api/v1/settings/public` 的 `passkey_enabled` 仍为假。两边不一致时停止启用。
4. 在已授权的窗口仅开启「Passkey 登录」，无需重启。复核公开设置、登录页和重新进入的个人资料页。用专用测试账号验证当前密码确认、注册、登出后免密登录、撤销、撤销后拒绝和密码回退。密码登录继续执行原有二步验证。Passkey 登录要求认证器完成用户验证，原版不会再单独弹出 TOTP。保留验证码、限流、会话和敏感操作的原有保护。
5. 单项回退只在修复版后台关闭同一开关。复核公开设置、注册和登录的开始及完成请求均被拒、密码与原有二步验证正常，且第一步记录的其他登录策略未变。已登录用户的凭据列表、改名、密码确认后删除仍受原权限控制。保留凭据和既有会话，不删除开关记录。若还需撤回部署配置，在后续受控轮换中只恢复两份配置原有的 WebAuthn 字段。

## Main 接流策略与路由同步

`sources_main_serving` 只写当前目标槽位的一个 serving，显式使用 `max_fails=0`，不写 `backup`。单后端 upstream 不会因为被动失败计数而被摘除；单个请求仍可能超时或连接失败。唯一 serving 故障时没有同槽备用自动接管，A/B 发布、守护回滚和后台唯一性继续保留。各 location 的重试、超时、HTTP 协议和缓冲设置不由这项路由变更修改；`sources_main_admin` 与 Portal 的 upstream 不变。

旧 standby 可能仍被内部共享别名或已有连接引用。它不再是 Nginx 备用后端，退役前仍需按[迁移与退役说明](LEGACY-STATE.md)核对依赖。

`deploy.py route` 只预览当前状态对应的路由；`deploy.py route --sync` 是受发布锁保护的写操作，仅同步 serving 块，不切换应用版本或后台。同步前重新核对状态、当前路由、容器身份与健康；未完成的发布、缺失或歧义的路由及槽位不一致会阻止同步。内容已一致时不 reload。

变更先原子写入，再运行 `nginx -t`；校验失败恢复旧文件且不 reload。reload 回执异常时，磁盘配置与实际 worker 可能不同，命令报告未确认状态并保留恢复依据，不能当作已回退。成功回执也不表示旧 worker 已退出；存量连接与内部调用的退役验收需要另行完成。部署器与 Portal 模块应作为兼容的一组校验，不能假定任意版本可以混装。

## 每次发版

用一个临时 systemd 单元运行，这样 SSH 断开也不会打断发版：

```bash
ssh <host> 'sudo -n systemd-run --unit=sources-deploy --collect /usr/bin/python3 /opt/sources-deploy/bin/deploy.py main ghcr.io/<owner>/<image>@sha256:<digest>'
```

```bash
ssh <host> 'sudo -n journalctl -fu sources-deploy'
```

整个过程无人值守，耗时主要是 5 分钟的自动守护（在一次演练中，守护之前的全部步骤约十几秒）。步骤和失败时的处理：

| 步骤 | 内容 | 失败时 |
| --- | --- | --- |
| 预检 | 核对 Nginx 固定名称、目标槽位、可用内存和公网健康，再记录候选镜像 ID 并列出待执行迁移 | 核对未通过时退出。一次性容器的结果未确认时保留准备记录 |
| 迁移准入 | 只在存在待执行迁移时复核计划、锁和长快照。[准入说明](../../docs/sources/DEPLOY.md#迁移准入) | 阻塞或无法核实时退出，旧版本继续服务 |
| 迁移 | 用新镜像执行待执行迁移（带 `contract` 的需要 `--allow-contract`） | 退出；迁移只增不删，旧版本继续服务 |
| 启动检查 | 用 serving 和 background 配置分别运行 `-check-startup`，构造依赖并核对迁移账本 | 退出，正式槽位维持原状 |
| 静态资源 | `-export-web-assets` 导出后核对数量，按公开权限追加，再核对内容与可读性。复用同名资源时校验字节一致 | 旧版继续服务，保留已经追加的资源 |
| 启动新 serving | 目标槽位的单个 serving 容器，等待就绪 | 删除新容器，退出 |
| 后台交接 | 旧后台收到一次 SIGTERM。支持只读排空的旧后台继续提供普通管理读接口，旧版本可能中断管理读。工具定期复查定时备份状态，查询失败时退避重试。Docker 确认旧后台退出或容器已移除后，新后台才启动并持锁就绪 | 发送 SIGTERM 返回失败后，Docker 和运行态查询共用 30 秒确认窗口。确认发出停止信号后，若常规等待和适用的备份等待均已到期，则用同一个 30 秒窗口确认退出并尝试恢复。到期仍无法恢复时，工具保留失败原因并释放发布锁 |
| 切流 | 重写 `00-sources-main-upstreams.conf`，`nginx -t`，reload 一次 | `nginx -t` 失败：恢复原文件；首次写入时删除被拒绝的新文件；不会 reload |
| 守护 | 5 分钟：新主实例就绪、无重启和 OOM、内存不超过上限 70%，预热结束后 30 秒内涨幅不超过 4GiB（预热默认关闭）、公网健康、Nginx 连不上新端口的次数 | 流量切回旧槽位，后台交还旧版本，新 serving 停止并保留供排查 |
| 退役 | 旧 serving 重启策略改为 `no`，排空，发 SIGTERM，不等待 | — |

`guard_memory_warmup_seconds` 只为接流初期延后内存增长检测，默认 `0` 保持原行为，最大为 300 秒。预热期间绝对内存比例、OOM、重启、就绪、公网健康和连接错误保护仍然生效。预热结束后从新样本开始检查增长，不把冷启动样本带入稳态窗口。预热时间额外计入总守护时长，`guard_seconds` 仍是预热后的观测时长；启用预热时，它至少为 30 秒，采样间隔必须大于 0 且小于 30 秒。启用预热后若未能用两个间隔不超过 30 秒的有效样本完成增长检查，守护失败并回退，不按成功处理。

每次正式运行在 `history.jsonl` 追加一行，记录结果和各步骤耗时；失败的演练不写记录。`--dry-run` 是全局参数，写在子命令之前（`deploy.py --dry-run main <镜像>`），会运行列出迁移、迁移准入和启动检查需要的只读一次性容器。有待执行迁移时，演练检查数据库准入并跳过启动检查；两个环境的完整配置在正式运行中迁移之后、创建正式服务容器之前校验。公网健康预检在演练中同样执行。

排查发布耗时可读 `status` 的 `stage_timing` 和正式执行历史。阶段的结束状态、空耗时和嵌套关系见[阶段状态与耗时](../../docs/sources/DEPLOY.md#阶段状态与耗时)。

公网健康请求带固定的 `User-Agent`，因为公网入口前的部分边缘防护会拒绝 urllib 的默认标识。预检时公网健康不是 200 就停止，现场不变，错误里写明看到的状态码（0 表示没有响应）。只有在当前版本已经让公网健康失败、要向前发布修复时，才加 `--allow-public-health-failure`（`deploy.py main --allow-public-health-failure <镜像>`）：预检只打印警告，守护照常要求切流后返回 200。`rollback` 不做这项预检。

两个槽位 A、B 轮流使用，容器名固定为 `sources-main-{a,b}-{serving,background}`。发到某个槽位时，那里原有的容器（上上个版本）会被删除，所以始终只保留一个可回滚的上一版本。

### 恢复中断的准备

切换前的一次性操作在 `status.in_progress` 中显示为 `phase=preparing`。记录包括候选镜像 ID、操作参数、容器名称、确认的容器 ID 和回执阶段。已获取成功回执的操作在清理前保存结果。硬中断后用 `deploy.py --dry-run resume` 只读核对，再用 `deploy.py resume` 续接同一次发布。两个命令都使用发布锁。

恢复先核对原槽位的容器代际、serving 就绪、后台持锁、受管路由、已有的路由 reload 回执、配置指纹和目标槽位。只在身份匹配且 Docker 明确证明未开始时，才启动记录中的原容器。尚未执行的迁移在恢复时重新采样数据库准入，之前通过的检查不会沿用。已经退出的迁移不重跑，用候选的只读启动检查重新核对两套环境和数据库迁移账本校验和。若复核过程中再次中断，下次恢复先核实上次复核容器的身份、退出和清理，再对接流与后台分别执行本次检查。完成的导出需要保存过资产摘要，恢复时重新核对文件内容和读取权限。此前请求了暂停的候选会继续准备到暂停点。

若 Docker 无法确认创建、启动或退出，或导出已退出却没有保存摘要，准备会保留待核查。用 `deploy.py abort` 可按 ID 丢弃已确认的临时容器和准备记录。名称消失时还会核对实际 ID。恢复后创建的 serving 按本次创建回执的 ID 启动，发现同名替代时保留槽位。迁移结果不明时先核对账本。已应用迁移和已追加的静态资源保留。进入正式 serving 启动、后台交接和切流之后，沿用[原恢复流程](../../docs/sources/DEPLOY.md#无法自动恢复的情况)。

### 公开资源权限

部署程序按导出清单追加常规文件。新文件权限为 `0644`，新目录为 `0755`，不改变发布进程的 umask，也不修改已有资源权限。已存在的同名资源必须可公开读取、内容一致，公开目录和所需子目录必须可遍历。拒绝符号链接和多重硬链接。导出目录与公开目录的上层路径应由部署方控制。请在部署前验证 Web 服务进程可访问公开目录的上层路径。

候选就绪后会复查资源。暂停发布时保留导出目录、资源数量和清单摘要，恢复时只读复查。切换前还应从正式站点请求新入口脚本、样式表及按需加载的资源，核对响应状态、内容类型和摘要。这一步同时验证 Web 服务进程身份、访问控制和缓存规则。

## 保留旧接流实例，延后退役

配置 `defer_serving_retirement: true` 可启用保守的接流退役流程。切流和守护通过后，新版本登记为当前版本，旧 serving 保持监听和网络，`status` 单独显示待退役记录。自动回滚和部分切流失败同样保留可能接过流的 serving，不因新路由已经移走便强制删除。

每次 Main 路由 reload 前记录 Nginx 进程代际，确认新 worker 出现后才记录已加载。带共享别名的候选在启动前登记身份，即使首次 reload 前失败，也保留可能已接受内部请求的实例，须显式退役。目标槽有待退役实例、旧 worker 或有效 TCP 引用时，拒绝复用，演练也执行这些只读检查。该模式不会强停旧 worker，也不会主动断开旧实例的共享网络别名。内部调用可能继续使用旧实例，维护者需验证调用方已停止引用；旧实例可能因此保留较长时间，应预留新旧实例并存的内存。

TCP 检查区分本地端口和对端端口。本地端口命中目标的活动连接始终阻止退役。只有对端端口同号时，探针才核对同一地址族的本地监听和当前网络命名空间的地址清单（`ip -j address show`）。确认是外部客户端连入本机其他监听端口后，忽略该条同号记录。环回、主机别名、方向或地址不明的连接仍会阻止退役。缺少 `ip`、读取超时或地址清单异常时，保留同号引用。探针不把地址写入退役记录。

在相关旧 worker 退出、旧端口无有效连接、实例无在途任务，并核对外部路由和内部调用方后，使用带时间戳的私有证据执行：

```bash
python3 deploy.py --config <MAIN_CONFIG> retire-pending \
  --container-id <EXACT_CONTAINER_ID> --evidence-file <PRIVATE_EVIDENCE_JSON>
```

证据包含 `checked_at`、`container_id`、`started_at`、当前 upstream 文件的 `upstream_sha256`，以及 `external_routes_verified`、`internal_clients_verified` 两个确认值和对应的 `external_routes_note`、`internal_clients_note`。证据须在五分钟内；它不能替代程序的代际、连接和身份检查。检查通过后只发送正常退出信号，确认退出才记为已退役；超时保留记录，不强杀、不删除容器。中断后重跑只核对同一进程，不重复发送已记录的退出信号。

如果已有尝试发送退出信号的记录，可独立演练复查：

```bash
python3 deploy.py --config <MAIN_CONFIG> --dry-run retire-pending \
  --container-id <EXACT_CONTAINER_ID>
```

复查持同一发布锁，核对实时容器身份和路由，区分同代仍在运行、同代已退出、身份变更、容器缺失和观测失败。已有停止尝试及其核查记录时，无需再次提交原证据文件，也无需旧进程继续提供 HTTP 接口。演练不发送信号、不写退役回执。正式重跑会重新检查身份和引用，确认同代退出后才登记。首次尝试停止仍须提供新鲜的私有证据。

此模式保护接流实例的在途请求，不改变唯一后台的交接过程。后台交接期间仍可能出现管理写入暂停，不能据此承诺所有接口零中断。默认未启用时保留原发布行为；即使后来关闭配置，已有待退役记录仍需处理后才能复用目标槽。

## 回滚和查看状态

```bash
ssh <host> 'sudo -n /opt/sources-deploy/bin/deploy.py rollback'
```

```bash
ssh <host> 'sudo -n /opt/sources-deploy/bin/deploy.py status'
```

回滚会复用上一槽位已停止的容器。启动前检查当前后台是否在创建定时备份。备份进行中默认中止，可用 `deploy.py rollback --allow-running-backup` 继续。

如果 `status` 里显示 `in_progress.phase=held`，使用 `resume` 完成发布，或用 `abort` 移除候选实例。`phase=aborting` 时，检查剩余容器后重试 `abort`。启动暂停、演练和验证步骤见[暂停发布](../../docs/sources/DEPLOY.md#暂停发布)。

发布因错误或中断留下 `in_progress` 时，下一次 `main` 或 `rollback` 都会拒绝执行。先用 `status` 和 `docker ps` 确认现场，处理完后再把 `state.json` 的 `in_progress` 清空。`FAILED AND NOT RESTORED` 时原因写在 `in_progress.failed`。`status` 里的 `restart_policy` 可用来确认容器的重启策略。

一次性检查、迁移或导出容器的创建或清理结果无法确认时，`in_progress.one_off` 保留容器名称和操作阶段。确认这个容器的实际状态、完成清理并核对服务后，再解除发布阻塞。

手动回滚发生异常中断时，`status` 与 `watch` 会保留失败步骤和原因；已成功完成守护恢复的回滚仅留下失败历史。

每次完整核验两条在线路由时，只有未被路由采用、也不再属于任何保留实例的旧探测告警才会清理。曾被切入路由后失联的证据保留，直到同一角色、名称和端口重新通过探测。

常规排空、备份延长和恢复等待期间，Docker 的 `inspect` 和容器列表查询共用当前期限。超过 `background_exit_timeout` 和适用的备份等待期后，状态查询、退出确认、恢复后台和清理新 serving 共用一个 30 秒恢复窗口。备份状态读不到时在窗口内重试。切流前若确认旧后台退出，就按原重启策略恢复当前槽位。若 Docker 确认旧容器已被移除，则继续交接给已准备好的目标后台。恢复就绪检查为写失败记录预留最后 5 秒。切流失败或守护失败后若进入恢复窗口，交还后台后的 serving 清理仍沿用原截止时间。清理未完成时会留下失败记录并释放发布锁。详见 [发布与部署](../../docs/sources/DEPLOY.md)。

## 首次接入

在一台已经运行着 Main（serving、后台各一个容器）的主机上接入本工具。每步都可单独回退。

1. **安装工具**：把同一提交的 `deploy.py`、`preparation.py`、`portal.py`、`legacy_standby.py`、`serving_retirement.py` 一起安装到 `/opt/sources-deploy/bin/`，只有 root 可写。
2. **记录现状**：

   ```bash
   sudo -n /opt/sources-deploy/bin/deploy.py adopt --serving <主容器> --background <后台容器> \
     --public-health-url https://example.com/health
   ```

   它从正在运行的容器生成 `/opt/sources-deploy/main.json`、两个只有 root 可读的 env 文件和固定输入目录，并把这些容器记为当前版本（槽位 `legacy`）。不碰运行中的容器，不打印任何变量值。`--public-health-url` 必填，是守护阶段检查的公网健康地址，写入 `main.json` 的 `public_health_url`；以后要改，直接编辑该文件。可先加全局参数 `--dry-run`（`deploy.py --dry-run adopt ...`）查看会执行的命令。
3. **Nginx 改用固定名称**：所有反向代理改为 `proxy_pass http://sources_main_serving`，管理后台改为 `http://sources_main_admin`。这两个 upstream 定义在 `/etc/nginx/conf.d/00-sources-main-upstreams.conf`（由 `deploy.py` 在每次切流时重写，不要手工编辑；第一次可按当前容器端口手写一份同名 upstream）。静态资源指向固定目录 `/opt/sources-web/main/assets`。改完先 `nginx -t` 再 reload；预检会拒绝仍引用按版本命名 upstream 的配置。
4. **常驻监测**：安装并启用 `sources-main-watch.service`，停用此前按版本命名的监测服务。
5. **第一次正式发版**：`deploy.py main <image>`，它会把 `legacy` 槽位换到 A 槽位。旧容器在确认没有依赖后手动删除。

## 旧 standby 状态迁移

旧状态在新的发布、回滚或暂停恢复前必须运行 `migrate-state`。它持有同一发布锁，拒绝任何未结束的操作，保存原状态和精确遗留身份清单；不改变容器。旧 `slots.*.standby` 配置可继续读取，新槽位只创建 serving 与 background。`status` / `watch` 始终只读。

遗留容器通过 `retire-legacy --container-id <RECORDED_ID>` 逐个处理，默认只停止并保留；验收后才可另加 `--remove` 删除。运行中容器需要实际外部路由、真实 reload 的 worker 代际、Docker 共享别名脱离、内部调用和完整排空计数证据。不能按名称通配符清理，也不能通过清理失败回滚健康的新服务。命令、证据字段及回退边界见 [旧状态迁移](LEGACY-STATE.md)。

## 已知限制

- 手机推送第一版不做，监测结果只写 journal。

## 内部调用方使用稳定别名

正式接流的 serving 容器在它所在的每个网络上带 `main.json` 中 `serving_alias` 指定的固定别名。旧版本容器退役停止后，会从这个名字的解析结果里消失。因此同一 Docker 网络内的调用方（例如 Portal）应使用旧版和新版共用的别名。暂停实例在 `resume` 校验通过之后才注册共享别名。

`adopt` 只登记旧容器。调用方应在第一次正式发版之后再切换到别名，并在确认旧地址不再有连接后再退役旧容器。

## Portal

Portal 用同一个入口发布：`deploy.py portal <镜像>`。逻辑在 `portal.py`，复用 `deploy.py` 的执行、锁、状态文件和 Nginx 安装步骤。设置文件默认是 `/opt/sources-deploy/portal.json`（全局 `--config` 显式给出时以它为准；Main 命令的默认值不变）。

### 为什么会有一小段不可用

Portal 只有一个容器。它的状态目录只允许一个写入者：进程先绑定监听地址，再对状态目录加非阻塞文件锁。拿不到锁会立即以代码 1 退出，拿到锁并初始化存储后才开始处理 HTTP 请求。所以新进程只能在旧进程退出之后接管服务，**从旧 Portal 收到 SIGTERM 到 Nginx 切到新容器之间，Portal 的页面不可用**。单写入者状态下这段间隔无法避免，工具只能让它尽量短：

- 拉取镜像、预检、启动检查和创建新容器都在给旧 Portal 发信号之前完成；
- 旧进程一退出就启动已经创建好的新容器，每 0.25 秒检查一次退出和 `/health`；
- 新容器 `/health` 返回 200 后立即切换 Nginx。

旧 Portal 收到 SIGTERM 后立即关闭监听、停止接受连接，并取消只读余额查询；同步刷新不再按上游查询的长时限等待，退出取消不会改写余额记录、检查计划或告警状态，也不记为上游失败。已接受的其他请求及检测 worker 已开始的提交或轮询仍完成并保存后才释放状态目录锁。Portal 的关闭日志显示在途请求、后台等待、检测当前轮次和排空耗时，等待期间会定时更新。此行为需要包含该退出逻辑的 Portal 版本，旧版本仍可能等待余额查询的原有长时限，因此工具的等待配置不变。工具从不发送 SIGKILL。Docker 也不会重新启动一个被 `docker kill --signal=TERM` 停下的容器（即使重启策略是 `unless-stopped`），所以信号发出后，恢复服务的唯一办法就是等它退出、再启动一个容器。两个超时：

- `exit_timeout`（默认 420 秒，长于预期最长的排空时间）：超过后工具每 30 秒在日志里打印一条 `WARNING`，说明距信号已过多久、已超过预期最长排空时间、Portal 页面不可用、工具继续等待并会在旧进程退出后立即启动新容器、不会杀任何进程。旧进程在这之后退出时，发布照常继续完成。
- `exit_abort_timeout`（默认 3600 秒，不得小于 `exit_timeout`）：到这时旧进程仍未退出，工具才停止，报告 `FAILED, NEEDS AN OPERATOR`，保留 `in_progress`。此时没有杀任何进程；新容器已创建但从未启动；Nginx 没有改动；Portal 一直不可用，直到旧进程自行退出，Docker 不会重启它。运维人员应等它退出（`docker ps -a` 看状态，`docker logs` 看它在处理什么），然后 `docker start <旧容器>`（原来的上一版本，未改动），确认 `portal-status` 正常后清除 `in_progress`，再重新发布。

### 每次发布

和 Main 一样用临时 systemd 单元运行：

```bash
ssh <host> 'sudo -n systemd-run --unit=sources-deploy-portal --collect /usr/bin/python3 /opt/sources-deploy/bin/deploy.py portal ghcr.io/<owner>/<portal-image>@sha256:<digest>'
```

```bash
ssh <host> 'sudo -n journalctl -fu sources-deploy-portal'
```

演练：`deploy.py --dry-run portal <镜像>`。它真实执行拉取、预检和启动检查（这些不改变任何东西），然后只打印创建、交接、切流和守护会执行的命令，不写状态，也不写历史。`--allow-public-health-failure` 与 `main` 含义相同：预检时公网健康失败只打印警告，守护仍要求切流后返回 200。

| 步骤 | 内容 | 失败时 |
| --- | --- | --- |
| 预检 | 已记录当前版本，其容器在运行且本机 `/health` 为 200；`nginx -T` 定义了 `upstream sources_portal` 并有 `proxy_pass http://sources_portal`；upstream 文件内容与工具为当前端口生成的完全一致；目标槽位容器没有在运行，目标端口空闲；env 文件存在且组和其他用户不可读；每个挂载源存在；公网健康返回 200。一次列出全部问题 | 退出，现场不变 |
| 启动检查 | 用新镜像、真实环境和挂载（全部强制只读）、不发布端口运行一次 `-check-config`，必须输出 `SOURCES_PORTAL_CONFIG_OK` | 退出，错误里带检查输出的那一行；旧 Portal 没被碰过。没有该参数的旧镜像会因拿不到锁而失败，同样在这里停下 |
| 创建 | 删除目标槽位上已停止的容器（上上个版本），创建新容器，重启策略 `no`，尚不启动 | 删除新容器，退出 |
| 交接（不可用开始） | 旧容器重启策略改为 `no`；如果它在运行，发送一次 SIGTERM 并等它退出（它已不在运行时直接跳过，例如当前 Portal 已经崩溃）；随后启动新容器，等 `/health` 返回 200（默认 60 秒，容器退出则立即失败） | 见下文“回退”。旧容器超过 `exit_timeout` 仍未退出：每 30 秒警告并继续等待；超过 `exit_abort_timeout`：见上文，需要人工接手 |
| 切流（不可用结束） | 重写 upstream 文件，`nginx -t`，通过后 reload；然后新容器重启策略改为 `unless-stopped`，在 `ready_timeout` 内等待公网健康返回 200 后再进入守护；等待期间检查新容器没有停止、重启或被 OOM 终止 | `nginx -t` 失败：恢复原文件，再回退；等待公网健康超时或容器失败：回退 |
| 守护 | 默认 60 秒、每 5 秒：新容器在运行且 `StartedAt`、重启次数不变、没有被 OOM 终止；本机 `/health` 为 200；公网健康连续 3 次失败算失败；Nginx 错误日志中连接新端口失败（`connect() failed`、`upstream timed out`）累计 5 次算失败 | 回退 |

成功后 `state.json` 的 `previous` 是旧版本、`current` 是新版本，`history.jsonl` 追加一行 `action` 为 `portal` 的记录（演练不写）。

reload 返回时旧 worker 可能仍在接受连接，所以切流阶段先等到公网健康返回 200，再开始完整的守护时长和连续失败计数。成功响应后还会按等待开始时的 `StartedAt` 和重启次数复核容器，并检查它仍在运行、未处于重启中且没有被 OOM 终止；即使探测返回 200，请求期间发生的重启也会触发回退。等待复用 `ready_timeout`，超时沿用回退流程；这段等待不把旧 worker 引起的短暂失败记入守护。进入守护后，公网健康连续失败的判定不变。

### 回退

交接开始后的任何失败都按顺序回退。命令超时或无法执行、以及在交接到守护之间按下 Ctrl-C（中断）也算失败：工具先回退，然后仍以错误结束本次运行（工具不安装信号处理器，回退过程中再次中断会直接终止）。回退顺序：新容器改为不自动重启，如果在运行就发一次 SIGTERM 并最多等 120 秒（它持有状态锁，旧容器在它退出前无法启动）；如果旧容器已收到信号但仍在排空（在运行但 `/health` 不返回 200），先等它退出（同样的两个超时），若它仍返回 200（信号没有送达）则不等待；然后恢复旧容器原来的重启策略并启动，等待 `/health`；如果 upstream 文件已经切到新端口，再切回旧端口。完成后报错说明旧 Portal 已重新服务，新容器停止并保留供排查。任何一步失败则报告 `FAILED AND NOT RESTORED` 并保留 `in_progress`，下一次运行会被拒绝，需要人工处理。交接之前的失败从不碰旧容器。

### 回滚和查看状态

```bash
ssh <host> 'sudo -n systemd-run --unit=sources-deploy-portal --collect /usr/bin/python3 /opt/sources-deploy/bin/deploy.py portal-rollback'
```

```bash
ssh <host> 'sudo -n /opt/sources-deploy/bin/deploy.py portal-status'
```

`portal-rollback` 要求记录了上一版本，且它的容器和镜像都还在；不做启动检查（上一版本的镜像可能还没有 `-check-config`），用同样的交接、切流、守护和回退流程反向切换，成功后交换 `current` 和 `previous`。当前容器已经不在运行（例如崩溃）时回滚照样可用：工具不向它发信号，直接启动上一版本。注意：新版本可能已经改写了状态目录里的数据，较旧的 Portal 有可能拒绝较新版本写下的状态；回滚失败时会自动回到当前版本。`portal-status` 不取锁，输出 `in_progress` 以及当前、上一版本的容器状态和重启次数，只有运行中的容器显示 `health`。发布进行中，`current`、`previous` 的 `label` 分别标为 `current before this release`、`previous before this release`，说明它们是本次发布之前的记录；目标容器在独立的 `target` 项中展示实时状态，守护阶段正在服务的是这个目标。查看状态不改写发布记录。

运行没有走完时（`portal-status` 里 `in_progress` 不为空），下一次 `portal` 或 `portal-rollback` 会拒绝执行。先用 `portal-status`、`docker ps -a` 和 `docker logs` 看清哪个 Portal 在运行、Nginx upstream 文件指向哪个端口，恢复服务后再把 Portal 的 `state.json` 中 `in_progress` 改为 `null`。创建步骤会先删除目标槽位上已停止的容器，所以重新运行是安全的。

### 首次接入

1. **记录现状**（只写文件，不动运行中的容器和 Nginx）：

   ```bash
   sudo -n /opt/sources-deploy/bin/deploy.py portal-adopt --container <运行中的 Portal 容器> \
     --slot-ports <A 端口>,<B 端口> --upstream-file /etc/nginx/conf.d/<portal-upstream>.conf \
     --public-health-url https://example.com/health
   ```

   它从运行中的容器生成只有 root 可读的 `<work_dir>/portal.env`（不含 `PATH`、`HOSTNAME`、`HOME`、`PORTAL_LISTEN`，不打印任何值）和 `portal.json`（网络、用户、资源限制、安全选项、日志选项和绑定挂载取自该容器），并把它记为当前版本（槽位 `legacy`）。`--work-dir` 默认 `/opt/sources-deploy/portal`，`--name-prefix` 默认 `sources-portal`，`--nginx-bin`、`--nginx-error-log`、`--lock-file` 的默认值与 Main 的 `adopt` 相同。配置或状态文件已存在、容器不在运行、或没有在 127.0.0.1 上发布端口时拒绝执行。工具从不删除 `legacy` 容器，确认不再需要后手动删除。
2. **准备 Nginx**：按工具生成的格式为当前端口手写 upstream 文件，把 Portal 的 location 改为 `proxy_pass http://sources_portal`，`nginx -t` 后 reload。预检正是核对这两项。upstream 文件之后由工具重写，不要手工编辑。
3. **第一次发布**：`deploy.py portal <镜像>`，镜像必须支持 `-check-config`。

### 与 Main 共用发布锁

`portal.json` 的 `lock_file` 应与 `main.json` 相同（`portal-adopt` 默认就是同一个文件），这样 Portal 和 Main 的发布不会同时进行；一方运行时另一方会立即报告锁被占用并退出，现场不变。

## 内容生效验证与收尾

镜像部署成功后，还要验证页面使用的持久内容。`home-default.json` 只用于没有首页状态的新安装；已有 Portal 会继续读取自己的草稿、已发布内容和历史。修改仓库默认内容不会覆盖已有首页，也不能通过删除状态目录让新默认值生效。

首页内容有变更时，从主站的首页内容菜单进入 `/admin/home`，编辑对应分区，保存草稿、预览，再发布。重新进入编辑器确认保存结果，并从公开 `/public/home` 和主站首页回读已发布内容；只保存草稿不算上线。具体文案、模型名称和环境配置记录在私有运维仓库。

首页价格区与创建密钥弹窗共用系统设置中的推荐分组。先在系统设置保存可用分组与标签，再检查 `/api/v1/settings/public` 的 `key_recommended_group_ids` 与 `key_recommended_label`，确认首页默认范围、显示全部分组切换及创建密钥弹窗一致；没有有效推荐分组时展示全部是预期降级。首页广场读取失败时会显示静态价格表，因此“首页能打开”不足以证明实时价格已接通。

完成标准包括：Main 与 Portal 各自健康、Main 版本正确、新页面资源实际加载、主站菜单可进入编辑器、发布内容回读一致、手机宽度与深色模式正常。运行记录中区分合成数据、模拟接口和真实环境，也区分未运行、失败与通过。

工具会排空并退役旧 Main serving，上一槽位和旧 Portal 保留供冷回滚；下次部署由工具复用目标槽位。不按版本号批量删除旧容器、镜像、静态资源或状态目录。额外清理前核对实际路由、内部调用和回退依赖，先保存私有运行证据。功能验收完成后再按[工作区规范](../../docs/sources/WORKSPACE.md#收尾与清理)收分支、工作区与本机预览服务。
