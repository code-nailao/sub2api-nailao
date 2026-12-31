# 原版核心文件的补丁说明

原版基线见 [.upstream-sub2api](../../.upstream-sub2api)，能力总表见 [SOURCES](../../SOURCES.md)。本文按功能分组说明对原版 `backend/`、`frontend/` 和 `Dockerfile` 中文件的改动；逐文件的路径、sha256 和功能标签在机器清单 [CORE-PATCHES.json](CORE-PATCHES.json) 中。

## 登记规则

- 相对原版基线有变化（修改或新增）的每个核心文件都必须单独登记，不接受目录级豁免。
- 登记的哈希是审查后的文件内容。不得为通过检查而只刷新哈希；上游同步时，未变化的登记沿用原哈希，只有逐项审查过的文件才更新。
- 文件被新的原版版本完整覆盖（字节相同）后，从清单中移除。
- 校验：

```sh
python3 scripts/sources_extensions/fetch_baseline.py
python3 scripts/sources_extensions/core_parity.py
python3 scripts/sources_extensions/check_boundaries.py
```

`core_parity.py` 要求核心范围内的差异集合与清单完全相等，并逐个核对哈希。它只证明“没有未登记的差异”，不代替功能测试。

## 上游同步

当前固定基线为 [Wei-Shaw/sub2api v0.2.32](https://github.com/Wei-Shaw/sub2api/tree/998890b2d8841464191cea06a297b27d39adb2f6)。按固定标签间的增量同步，保留 LGPL-3.0 归属、本仓库版本和既有迁移。核心清单的 `upstream_0232_*` 标签标出本次适配，未变的文件沿用已有登记。

- **计费**保留本站分组、渠道、图片和国模兜底策略。Claude 5.6 复用原版模型能力及独立价卡，补足带提供方前缀的思考档查价。详见[计价边界](GATEWAY-RELIABILITY.md#模型别名与兜底计费)。
- **网关**把原版混合分组选路错误接到已有错误分类之后。透传逐次记录实际模型，保留智能选路、用量核对、付费超时和显式缓存的保护。保留原版 MiniMax 配额和图片声明识别，远程图片以引用转发。
- **界面**将 OpenCode 预设、分页下界和错误规则提示移入已有的独立指南、分页组件和语言包。账号资料刷新继续支持主动取消，并按会话和成功顺序处理响应。依赖只合入原版 parse5 修正和对应锁文件变动。
- **回归**账号连接和工具兼容场景见[协议说明](GATEWAY-RELIABILITY.md#工具声明与账号连接测试)。独立 PostgreSQL 的账号权限测试夹具补齐已有档位字段，业务 schema 保持不变。

`upstream_0232_tool_limit` 标记工具上限的精确拒绝检查和多账号回归。兼容重试、会话恢复和切号共用请求级保护。即使允许去掉上限重试，也持续检查流式和缓冲响应，在工具转换前按空行确认完整 SSE 事件，合并多行数据并校正冲突的失败事件名。失败或截断时只将已确认的部分用量交回原有计量入口。WebSocket 转 HTTP 保留每轮原始工具上限标记。首个语义输出之前的缓冲超限不会再切号，受保护的中断用量经原有回调提交一次。`upstream_0232_pricing` 延续对历史价卡的保护，另外区分扩展的 5.6 资源名称和旧 Opus 5 家族。详情见[网关边界](GATEWAY-RELIABILITY.md#工具声明与账号连接测试)。

### v0.2.31 延续的差异

- **计费与存储**：原版按 Token 的图片独立倍率拆分与 8K 分组价进入原有标准结算，保留智能分组冻结倍率、视频与拒绝费预留。认证快照版本在本地已有路由字段上递增。迁移按完整文件名校验；同编号的已有扩展迁移不改名、不改字节。
- **网关**：保留预热和显式缓存边界、计量后不重试、持续模式和账号级非流式限制。组合目录合并原版的账号归属和端点作用域，智能密钥继续使用精确别名。原生异步图片保留条件写入和归属，结果时长按原版配置。详见[兼容边界](GATEWAY-RELIABILITY.md)。
- **界面**：迁移上游分组、账号、渠道、搜索和风控变更到本仓库的拆分页签和语言包；保留原有局部保存、侧栏排序及主题。简易模式的可用渠道入口使用已存在的嵌入式模型广场路由。
- **运行角色**：保留 [固定槽位](DEPLOY.md#进程角色与唯一后台)、原有文件锁及分阶段清理。没有给本分支的服务单元新增热重载信号，不替换发行版本、品牌说明或赞助素材。

同步一个新的原版版本时：先固定新基线，再把原版增量应用到本仓库；与已登记文件重叠的路径逐个审查、合并，保留二开语义；原版新增的迁移保持原字节，并通过 `migration_lint.py`（例外登记在 `deploy/sources/migration-allow.txt`）。本仓库的 `VERSION` 不跟随原版。

## 分组说明

### 账号运营

[账号运营](ACCOUNT-OPERATIONS.md) 复用管理员路由、钱包总览和后台任务。账号创建、探针声明、正常用量写入与候选分层各有独立挂接点。迁移 311 至 314 和 316 增加模块数据和共享暂停归属。

### 账号指标与模型探针

- `account_quality_probes` 仅在管理端提供只读业务指标、合成题库与按账号检测。调度侧读取独立隔离快照，保持原账号状态、准入和最后可用候选。查看[判定、批量和回退边界](ACCOUNT-PROBES.md)。

### 原生图片交付恢复

- `image_delivery_recovery` 把原生异步结果转存、待核验和发布与生成请求分开。沿用用户及密钥归属校验、Redis 条件写入和原生计费。对象存储只在原目标核验，异常副本受配额和时限保护，唯一后台分批清理。见[交付与恢复](GATEWAY-RELIABILITY.md#交付与恢复)。

### 发票交付与申请人信息

- `invoice_delivery_workflow` 把财务交接、原件交付与更正轮次分开记录。原申请继续承担订单占用和开票费，重办不再走申请、驳回或退费路径。管理端与用户端按各自权限显示进度。复用已有站内消息与私有对象存储。
- `invoice_supplementary_pictures` 单独记录随票图片。交付、可下载通知和原件下载仍依赖已发布的原件。详见[交付和历史记录](SUPPORT.md#财务交接与重新处理)。
- `support_shared_ui` 共用管理员账号入口、注册邮箱复制、消费摘要与授权图片预览。在管理端按需读取申请人信息，保持用户端接口与财务复制内容分离。

### API 密钥智能路由

- `api_key_smart_routing` 支持搜索多选和手柄排序。主组与候选顺序原子保存。智能密钥优先使用请求模型，只有管理员配置的逐名别名允许改写。预选与实际转发检查映射，保持旧密钥兼容。按授权、适配性、价格、监控质量和已有会话，在提交前选择请求分组。复用原调度、授权、预留及用量管线。详见[智能路由](KEY-SMART-ROUTING.md)。

### 目录和网关可靠性

- `channel_model_catalog` 复用网关映射和价格索引，按授权组过滤广场、可用渠道、模型清单和详情。客户端缓存标记以最终可见内容为准。
- `chat_first_output_heartbeat` 保留首段内容缓冲和超时语义。心跳只维持传输连接，普通与混合池处理器同时核对有效输出和上游计量证据，避免在付费工作发生后重发请求。
- `channel_history_rollups` 依据连续分钟覆盖范围更新已结束的粗粒度统计，保存监控配置前隔离共享切片。
- `image_task_terminal_cas` 对网关执行、结果转存和终态提交做条件更新。继续使用既有用量管线。操作边界及回归方法见[可靠性说明](GATEWAY-RELIABILITY.md)。

### 个人账单、用量联动与请求诊断

- `balance_history` 和 `affiliate_records` 通过登录用户身份只读查询现有凭证，统一流水展示和被邀请人脱敏。日消费汇总沿用原版用户时间索引，保持原有扣费链路。
- `admin_cumulative_usage` 和 `admin_usage_navigation` 按当前页和显示列取数，保留筛选与请求 ID 上下文。管理员列表与排序共用真实用量、日和小时汇总以及归档重叠日缓存。后台每轮最多补算一个完整日，排序独立限时限并发。
- `api_key_dashboard_read` 在原鉴权之后合并同用户、同密钥及同日界线的并发摘要。有界读取使用同一数据库快照，保留全部在库历史。详见[单密钥网关用量摘要](USAGE-BILLING.md#单密钥网关用量摘要)。
- `usage_request_filter` 在个人和管理端明细筛选首项查找请求 ID，前缀使用独立字节序索引与受限日期窗口。沿用会话身份、原有管理员精确定位和诊断权限。
- `usage_lookup_read_performance` 为完整管理员默认排序的首页精确查找复用三种固定探测语句。仅在原连接池内复用，不缓存查询参数或结果。范围限制和验证见[首页精确查询](USAGE-BILLING.md#首页精确查询的语句复用)。
- `usage_message_digest` 在 HTTP Responses 终态和入账归属均可核验时，将单一助手消息的类型摘要和判断标记随用量行写入。仅旧诊断样本可为无判断标记和摘要的旧行补充消息关联。新样本按来源排除，避免重复请求串单。个人与完整管理员按授权范围直接查部分索引，未命中时兼查近期诊断。覆盖提示与迁移说明见[用量直查](USAGE-BILLING.md#已验证消息的用量直查)。
- `request_diagnostics` 通过 HTTP Responses 的小型采集点、短期样本表和只读查询提供请求阶段分析。计时不可用时不改变原响应。后台独占清理，接流进程退出时先排空队列。
- `console_history_access` 对齐路由、登录会话、角色和侧栏排序。数据保留、适用范围与回退见[专项说明](USAGE-BILLING.md)。

### MiniMax 同协议请求体

- `minimax_native_body` 只读取 MiniMax API Key 的显式布尔开关。调度快照保留开关，不修改平台、模型白名单或账号选择。复用三种 HTTP 转发和使用量记录；复合池 Messages 在该模式下使用与普通分组相同的原生出口。
- 无状态 HTTP Responses 在分组可调度账号均启用原生透传时，先将显式历史引用、会话和存储请求归一为无状态值，转发前复核所选账号。其他兼容字段修正仍由适配路径执行。原生请求不因参数错误删除字段重发，无法确认已执行与否时停止重放。范围及验证见[网关说明](GATEWAY-RELIABILITY.md#minimax-请求体透传)。

### Responses 音视频、时钟与显式缓存

标签：`responses_native_replay`、`responses_audio_compat`、`responses_prompt_cache`、`responses_capability_routing`、`astra_persistent_responses`。

- 视频回放参考原版待合并补丁 #9386（Mika-Maki，`a7cb0e86f`）。在本仓库的连接级历史预算内处理回放，保留普通函数、视频元数据、视频读取与时钟各自的配对语义。客户端已回送的完整历史不重复追加。
- 兼容转换只处理能保真的内联音频。不能表达的媒体在发送前交回已有账号选择器，耗尽时保留协议错误。计数预估不把结构化媒体编码当普通文字。
- 原生请求保留支持的缓存配置，保护仅预热语义、空输出及出站重试边界。桥接后的缓存计费复用原版时长分桶校验，缺失明细不从请求推算。详见[兼容范围和验证](RESPONSES-MEDIA-CACHE.md)。
- 参考[原版 #9447](https://github.com/Wei-Shaw/sub2api/pull/9447)，GPT-6.2、6.3 的 Codex OAuth 转发在补默认指令前识别客户端已有的开发者前缀。早期补值和后续转换共用同一判断，保留用户消息开头时的默认模板位置，不凭续轮 ID 推断已有前缀。
- GPT-6.3 Astra 的原生 API Key 请求把 Codex 持续模式转换成截止时间与时钟工具。OAuth 保留原协议。持续模式和普通时钟分开判断，换号时重新检查模型、协议和绑定状态。
- 原生 HTTP Responses 的普通和透传路径在发送前检查本地能力记录，在收到完整的结构化参数拒绝后核对入站与出站声明。复用现有兼容性错误和换号上限。逐项隔离媒体、工具与显式缓存，不为普通请求增加远程查询，不对已绑定请求或执行结果不明的请求启用这项换号。

### 网关并发拒绝日志聚合

标签：`gateway_capacity_reject_aggregation`。

只聚合网关明确标记的两类本地拒绝：`gateway_queue_full` 和 `gateway_concurrency_limit`（含等待并发槽达到上限的本地 429）。HTTP 和已有心跳的 SSE 保留各自的状态码、错误体和文案；不以响应的状态、文案或上游错误码推断本地拒绝。若此前已有上游错误，保留现有明细。普通鉴权、上游失败和非并发超时继续走各自的原有日志路径。

复用原生入站拒绝分钟聚合和定期批写。新增两个可空的结构化样本字段，和首末时间配对；每个样本保留本地并发范围（用户、账号或图片）与实际 HTTP 状态（含已发 SSE 心跳而保留的 200），可选保留 UUID 格式的请求编号。不保存任意相关头文本、模型、路径参数、正文或凭据。配合同一行的原因、入口和协议就能判断拒绝类型，无须依赖历史进程日志。

高基数溢出后分别保留两类容量拒绝的计数，不归入普通 `other`。写入失败保留已有待处理批次并重试；满队列实际丢弃才增加按原因的丢弃计数。`GET /api/v1/admin/ops/ingress-rejections` 可按原因查已落库历史，`/health` 的刷盘、溢出和丢弃是单进程当前计数，重启归零，不能当全站累计。已聚合的本地拒绝留在现有入站拒绝保留周期内，历史明细不回填。

运维监控的「全站容量拒绝」单列读取最近五个完整的已落库分钟桶，展示原因计数及末分钟平均拒绝速率。不套用时间、平台或分组筛选；批写可能滞后。现有总请求、QPS、业务限流、SLA 和上游错误不揉入这里的聚合量。单独的 `/capacity-summary` 接口只读已有聚合索引范围并有短超时，失败显示不可用，不阻塞原有看板。并发警告可以留在进程日志，但不另写系统日志索引。

### 模型广场参考价与完整下载

标签：`model_plaza_reference_prices`、`model_plaza_complete_price_export`。

参考价使用独立 settings 文档，完整管理员通过专用 GET/PUT 维护。服务层校验精确平台和模型、CNY/USD 币种、可空价格及连续阶梯；数据库条件更新与首次插入保护配合文档 revision，避免并发覆盖。公开处理器在原有可见性过滤之后整卡替换参考字段，实际金额保持原值并标为 CREDIT，不按模型名推断币种，不进入计费或调度。

系统设置只挂载独立编辑器，输入按每百万 Token 转换。共享展示保留参考价的独立币种、空值与缓存时长；参考阶梯只继承同名字段。完整 CSV、Markdown 和 JSON 使用已经授权的全部响应，不受推荐或页面筛选影响，保留条件价格及工具单位，不猜测接口未提供的服务档位价格。CSV 与 JSON 的价格行追加 `tool_method`、`tool_endpoint`；工具行仍以 `row_kind: tool` 标记，沿用 `model` 列保存英文工具 ID。完整 Markdown 对本次可见工具只生成一份去重的接入说明，各分组价格表保留工具接口；完整 JSON 在有工具时增加结构化 `tool_integration`，包含接口、请求格式、字段约束和示例。边界与操作说明见 [模型广场参考价与下载](MODEL-PLAZA-PRICING.md)。

### 进程角色、唯一后台与发布命令

标签：`native_process_lifecycle`、`live_instance_concurrency_preservation`、`media_engine_admission_isolation`、`release_handoff_p1`、`release_handoff_p2`、`native_startup077`、`release_validation`、`background_handoff_read_only`。

- `internal/processrole`：serving / background 角色、后台唯一文件锁、只读 serving 初始化、`/internal/sources/runtime` 与 `/drain` 接口；排空时让已有 HTTP、流式、图片和 WebSocket 请求完成，并保留活跃并发槽位。
- `-migrate-only`：只执行经审查的待执行迁移，复用原版校验与执行器，不实例化完整服务。
- 管理 MCP 与 OAuth 回调归后台；用户授权页留在 serving。支付 provider 与图片存储配置跨实例读取（图片存储使用短时缓存，配置变化才新建客户端）。
- `token_refresh_service.go`：停止时不再发起新的刷新轮次、重试和限速等待，但不取消已经在和供应商通信的刷新；该刷新使用与调用方解耦的上下文，仍受单次超时限制，完成后照常保存，超过宽限期才强制取消。降级路径在单次超时后一律不保存凭据。
- `channel_monitor_runner.go`、`channel_monitor_service.go`、`scheduled_test_runner_service.go`：停止时取消在途探测和测试；被调用方取消的探测不写历史，被中断的定时测试不保存结果、计划保持到期。
- `cmd/server`：`-list-pending-migrations`、`-check-startup`、`-export-web-assets` 三个一次性命令，`main.go` 只增加一处调用；启动阶段的致命错误直接写 stderr，不受日志级别过滤。设计见 [DEPLOY](DEPLOY.md)。
- 后台只读排空（`background_handoff_read_only`）：`processrole/handoff.go` 在 background 排空后只放行管理 `GET`/`HEAD`（会访问上游供应商的查询和媒体引擎审阅除外，清单逐项写明原因），其它方法、MCP、WebSocket 升级在处理器之前返回 503（原生错误信封、`Retry-After`）；统计 SIGTERM 前进入、排空期间会被拒绝的管理请求（升级连接除外）并可等待其结束；取消已升级管理连接的请求上下文；运行时状态报告 `admin_during_drain`、`active_admin_writes`、`stopping`。`cmd/server/sources_shutdown.go` 定义关闭顺序：serving、standalone 不变（排空、关监听、等在途请求、停其余服务）；background 先等写请求、停后台服务、关升级连接，最后才关监听。`wire.go`、`wire_gen.go` 的 `provideCleanup` 拆成“后台服务”和“其余”两段，各执行一次、顺序不变，后台服务每一步在停止期间计入 `stopping`。锁的取得与释放不变。

### V1 渠道监控

标签：`monitor_timing`、`monitor_v1_ordering`、`monitor_streaming`、`channel_monitor_usage_group`、`monitor_refresh_recovery`。

- `channel_monitor_timing.go` 统一参数校验与快照，复用原版 settings。默认黄色 20 秒、总超时 60 秒；黄色阈值 ≥1 且小于超时，超时 2–300 秒。单次探测使用不可变快照，在途请求与历史色条不重判；旧客户端省略字段时不覆盖已有设置。探测 Client 按请求浅拷贝超时，响应头和 Body 共用同一预算。设置页增加两个输入，无新表或迁移。
- 手动排序：列表按 `sort_order ASC, id ASC`，新建项追加，普通编辑不写排序字段；批量排序在同一事务中按稳定顺序加行锁保存，目标缺失时整批失败。迁移 `246_sources_channel_monitor_sort_order.sql` 只在列不存在时添加并回填。
- 覆盖请求的最终 Body 中 `stream` 为真时按 SSE 解析，分别校验完成事件、流内错误、断流和响应大小；支持 OpenAI 兼容的 Chat 与 Responses。
- 管理员列表附带探测 Key 当前所属的计费分组 ID：按本地 `api_keys` 的精确关系批量解析，不输出 Key；Key 或分组不存在时返回 null。
- `ChannelStatusV1View.vue` 在读取成功且有渠道时才向 `MonitorHero.vue` 提供总体状态。刷新失败时保留原卡片并显示错误，可用刷新按钮重试。

### V2 渠道卡片

标签：`channel_monitor_v2_cards`、`monitor_refresh_recovery`。

`ChannelStatusV2View.vue` 将诊断筛选与读取状态传给 `ChannelCardBoard.vue`，区分无数据、筛选无匹配、加载和失败。

原 V2 页面接入独立展示模块：用户看到卡片，管理员可展开原诊断。倍率沿用用户分组接口。展示排序写入独立的 settings 键，与原配置版本号在同一事务中保存，旧客户端省略时保留。公共统计只增加两个是否有数据的布尔值，区分“无数据”与“为零”而不暴露请求量。生图可集中在末尾分类或放回原品牌末尾，逐渠道分类覆盖优先。管理员降权后立即清除旧作用域并拒绝晚到的响应。V1、网关、账本和调度不变。

### 后台渠道列表默认分组顺序

标签：`admin_channel_list_group_order`。

- `repository/channel_repo.go`：渠道列表新增 `group_order` 排序键。方向固定升序，与 `sort_order` 请求值无关；JOIN 与 ORDER BY 两段片段都是代码常量，由排序键白名单选择，不拼接任何请求值。只有 `group_order` 追加一段 `LEFT JOIN LATERAL`，取每个渠道合格关联分组（启用且未软删除）中 `sort_order ASC, id ASC` 最前的一条，`LIMIT 1` 保证每渠道至多一行。排序为启用渠道在前、同状态内有合格分组者按分组 `sort_order`、分组 `id`、渠道 `id` 升序，无合格分组者按渠道 `id` 排在末尾。计数查询、`ListAll` 和其它排序键的文本逐字节不变。
- `components/common/DataTable.vue`：`defineExpose` 新增可选 `clearSort()`，清空当前列排序且不触发 `sort` 事件、不写入排序存储；其它属性、事件和各页默认行为不变。
- `views/admin/ChannelsView.vue`：列表默认 `group_order`（升序），去掉 `DataTable` 的默认排序列属性；工具栏新增「按分组顺序」入口，点击后回到第一页并经 `clearSort` 清掉表头箭头；名称、状态、创建时间列排序仍走原有 `handleSort`。
- 文案在 `i18n/locales/{zh,en}/admin/channels.ts`。测试见 `channel_repo_test.go`、`channel_repo_group_order_integration_test.go`、`DataTable.spec.ts`、`ChannelsView.groupOrder.spec.ts`。

### 密钥分组提示

- `key_group_signals`：密钥分组选项复用原有厂商配色，变化提示放在当前倍率前。保留后台默认布局、专属倍率和高峰窗口。选择框插槽区分键盘移动和默认高亮，自动滚动不会把焦点交给静止的鼠标。无可信事件不展示提示，见[适用范围](UI-V2.md#密钥分组选择器)。

### 密钥分组事件

- `key_group_rate_events`：增量迁移只新增分组基础倍率事件表、索引及记录触发器。只读查询限定已有可选范围，在同一语句中排除专属倍率。只有 `GET /groups/available` 拼接可选字段，不扩展共享分组快照。手动刷新并行读取可选分组与专属倍率，丢弃过期响应。边界与验证见[分组变化提示](KEY-SMART-ROUTING.md#分组变化提示)。

### 创建密钥推荐分组

标签：`key_recommended_groups`。

- `service/sources_key_recommended_groups.go`（新增）：推荐分组 ID 的解析与规整。英文逗号、中文逗号和空白都作分隔，去重保序，丢弃非正整数；结果恒为非 nil，公开设置在未配置时输出 `[]` 而不是 `null`。
- `service/domain_constants.go`、`setting_parse.go`、`settings_view.go`、`setting_update.go`、`setting_public.go`，`handler/dto/settings.go`、`handler/setting_handler.go`：沿用模型广场说明文案的设置通路新增两个键 `key_recommended_group_ids`（逗号分隔的 ID 字符串，空即关闭）和 `key_recommended_label`（空即前端内置文案）。公开设置只多出 ID 数组和标签字符串，不带分组名称或倍率；后端不校验分组是否存在或可见。
- `handler/admin/setting_handler.go`、`setting_handler_update.go`、`setting_handler_audit.go`：管理端以 `[]int64` 读写，更新请求用指针字段，缺省或 `null` 保持原值，空数组或空串清空；变更写入审计键。
- `server/api_contract_test.go`：管理端设置的 golden 增加两个字段。
- `frontend/src/features/sources/keys/KeyGroupFields.vue` 在创建弹窗的厂商说明下方、分组标题上方显示分段切换。按钮等宽，窄屏保留触控高度并允许标签换行，选中态过渡遵循系统的减少动态效果设置。厂商说明按当前宽度预留高度，切换范围触发厂商回退时控件位置保持稳定。范围仍用于厂商卡片计数和分组下拉，单分组模式下切换范围会清掉不在新范围内的已选分组。选择以 `keys.createGroupScope` 记在浏览器本地，读写都包 `try/catch`。编辑弹窗与列表筛选继续使用全部分组。
- `frontend/src/features/sources/keys/keyRouting.spec.ts` 和 `frontend/src/views/user/__tests__/KeysView.spec.ts` 覆盖切换控件的位置、厂商回退时的焦点、智能路由切换及无推荐和编辑场景。
- `frontend/src/utils/recommendedGroups.ts`（新增）：求交集、范围选择、范围外已选项清理和本地存储读写的纯函数。
- `frontend/src/views/admin/SettingsView.vue`：功能页签新增一张卡片，复用 `GroupSelector` 多选推荐分组并提供标签输入框，是唯一的编辑入口。
- `types/index.ts`、`stores/app.ts`、`api/admin/settings.ts`、`i18n/locales/{zh,en}/dashboard.ts`、`i18n/locales/{zh,en}/admin/settings.ts`：类型、默认值和文案。
- 不改 `/groups/available`、分组可见与授权、密钥绑定校验、网关和计费；无数据库迁移，不改 Ent。

### 品牌与账号主题

`brand_build`、`brand_palette`、`local_theme_preferences` 关联共享色板、浏览器缓存与同源同步。`console_appearance_preferences` 关联站点默认外观、普通用户个性化开关与登录用户偏好。`console_theme_presets` 关联主题预设、站点中性色和独立的深浅预览。预设复用站点主题色，额外保存中性色枚举，首屏和嵌入页面共用控制台的配色。管理员设置沿用原有权限、审计和公开设置注入。个人偏好复用已有用户鉴权，仅在独立新增的 `sources_user_appearance` 表按账号保存主题色与明暗模式。详见 [主题偏好](THEME-PREFERENCES.md)。

### 侧栏与搜索顺序

`console_sidebar_order` 关联用户和管理区的分组、内置菜单、自定义项与二级菜单排序。`SidebarOrderEditor.vue` 替代原账单排序弹窗，继续兼容原四项顺序。公开设置不包含管理区顺序。前端只对权限和开关过滤后留下的入口排序，搜索和侧栏使用同一结果。外观页只提交变动字段，复用已有自定义链接校验。详见 [侧边栏排序](THEME-PREFERENCES.md#侧边栏排序)。

### 控制台圆角

标签 `console_corner_radius` 关联管理员外观与导航设置、公开设置和 HTML 注入。`sources_console_corner_radius.go` 校验像素值，独立更新时仅写该设置。`ConsoleCornerRadius.vue` 提供局部预览，和布局共用 `consoleCornerSizes` 换算卡片、标准控件、紧凑控件与内层选项的圆角。`useConsoleCorners.ts` 在控制台内应用卡片、控件和内层圆角，福利入口通过原外观消息同步。详见 [控制台圆角](THEME-PREFERENCES.md#控制台圆角)。

### 管理端列表操作

`admin_list_toolbar` 关联列表菜单和批量工具栏。`useToolbarMenu.ts` 复用 `getFloatingPanelPosition`，处理视口边距、外部点击和 Escape。`AccountBulkActionsBar.vue` 保留勾选与筛选两套既有事件，`BulkEditAccountModal.vue` 按目标类型显示范围。`UsersView.vue` 在原工具栏区域切换批量操作。`TablePageLayout.vue` 在窄屏按卡片内容确定高度。

### Sources UI 2.0

标签：`sources_ui_v2`。主站的构建、样式及测试接入共用的 Nuxt UI Vue 配置和 Tailwind CSS 4。既有组件适配旧的表单、表格、消息和弹窗契约；路由与 API 仍由主站负责。设置、账号、分组和密钥入口负责组装领域组件，保留原有权限、字段和数据来源。页面级挂载推迟到原有合规确认不再阻塞之后。独立的组件实验室不是生产路由。逐文件登记记录实际受影响页面和测试，详见 [UI 架构与验证](UI-V2.md)。

### 控制台布局与统计区

标签：`user_console_navigation_and_keys`、`admin_console_navigation`、`console_metric_layout`、`user_dashboard_overview`。

`AppHeader.vue` 将账户菜单挂到 `AppSidebar.vue` 的底部，窄屏抽屉与桌面侧栏共用入口。`BalanceLights.vue` 为侧栏余额和顶栏钱包共用呼吸、沿边流光和切回标签页的迎宾光，站内切换沿用动效时间基准。路由即时定位新页面和历史坐标。`features/sources/console/metrics/` 提供统计网格和延迟占位，表格、账号用量和运维概览沿用相同的占位样式。用户使用记录恢复原版图表和明细布局，筛选始终显示，并保留按权限可见的错误请求。分布图按容器宽度排列图表与明细。管理员仪表盘保留费用悬停提示，运维筛选区分平台和分组。用户仪表盘活动点阵复用日趋势查询，按站点时区解释日期，历史浏览与年度摘要使用同一次读取。通用请求拦截器保留显式指定的统计时区。详见 [控制台外观与导航](THEME-PREFERENCES.md#控制台外观与导航)。

`admin_dashboard_activity` 关联管理员全站活动和消费排行。`GET /api/v1/admin/dashboard/activity` 沿用 `dashboard.read` 权限，以站点当天为截止日期，最多读取 `usage_dashboard_daily` 的 730 个日期桶。按日期缓存两分钟，并发读取合并，查询超时三秒。聚合关闭、缺表或查询失败时仅报告活动不可用，不回查明细或触发回填。模型消费和模型分布共用已加载的模型统计，切换至用户消费榜时才读取对应结果。排行榜继续使用原有按时间范围的统计与缓存。

`admin_sidebar_metrics` 关联搜索下方的全站统计卡与 `SidebarSummary.vue`。管理员仪表盘通过 Vue 注入共享概览，其余页面从原有统计接口读取两个计数。仅在侧栏展开且页面可见时定时刷新。用户余额卡与管理员卡共用高光，点击反馈按目标地址分别延续。

### 管理员用量缓存列

标签：`admin_cache_display`。

原“性能”列改为“缓存”：缓存读取 /（普通输入 + 创建 + 读取），缺失、非法或零分母显示短横线。原生 TPS 留在延迟列。组件在 `features/sources/usage/`，原表格只接一个插槽，旧的隐藏列偏好映射到缓存列。计费与导出逻辑不变。

原版的“使用密钥”和“导入到 CCS”入口保持原版字节，不属于补丁。

### 原生支付核验

- `usdt_recharge_reference` 只在可用渠道均采用同一公开参考价的 USDT 余额充值中试算，缓存与下单取价相互独立。`usdt_transfer_notice` 允许管理员修改明细底部纯文本和预览超时变量。两者均不参与支付确认、余额或历史凭证。

EasyPay V2 以 `apiVersion=v2` 在现有适配器入口选择协议，实现集中在 `easypay_v2*.go`。请求签名、成功响应与回调验签在提供商边界完成，主动查单仍走 `payment_verified.go` 的原订单和唯一凭证路径，不新增余额入口。`payment_config_providers.go` 保护协议与密钥、屏蔽敏感字段并限制未实现的 V2 退款；实例表单复用原配置组件，未配置版本的实例保持 V1。具体协议和填写方式见 [支付实施](PAYMENT-IMPLEMENTATION.md#easypay-v2rsa)。

标签：`verified_native_payment`、`cross_instance_payment_provider`、`mobile_payment_labels`。

这是有意保留的资金保护，支付核心不宣称与原版零差异：原生 BEpusdt provider、集中的付款证据事务、配置版本与收据存储、原履约与持久 post-commit 补偿、待核验订单状态；移动端显示完整链名。详见 [PAYMENT-IMPLEMENTATION](PAYMENT-IMPLEMENTATION.md)。

### 媒体引擎与任务核验

标签：`media_engine_native_boundary`。

最小的异步 handler 与 Wire 钩子、可选的原生资金 ledger、外置 SQLite 模块依赖、对象引用换签、CORS `Idempotency-Key` 和管理员核验界面。普通 OpenAI/Grok 处理保持原版。共享结算增加“已持久冻结余额，不再扣减余额缓存”的选项，默认关闭，不影响普通请求。定价、调度和平台额度复用原生方法。详见 [MEDIA-ENGINE](MEDIA-ENGINE.md)。

### 上游余额与钱包

标签：`account_upstream_balance`、`account_wallet_refresh`、`account_wallet_management`、`wallet_metadata_edit`。

- 原生账号表挂接余额列、批量刷新和右侧抽屉；逻辑集中在 `features/sources/balances`，复用原登录刷新。管理员只读接口对最多 100 个账号 ID 返回 HMAC 身份标记，不返回凭据。
- 独立 Sub 余额查询地址的窄范围配置接口、HMAC 测试凭证和配置子树 CAS。
- 余额快照、自动刷新租约、共享钱包成员和提醒。
- 只把 `model_mapping`、`compact_model_mapping`、`openai_capabilities` 视为与余额查询无关的元数据：保存账号时在事务内读取加锁的旧值，用完整身份哈希 CAS 续接钱包成员和快照。Key、URL、代理、协议、请求头或账号代次变化时不续接。快照领取与账号编辑使用同一行锁，防止晚到的旧请求清空刚续接的快照。

### Fast / Ultrafast 档位与 Key 分流

标签：`group_service_tier_pricing`、`upstream_022_request_speed_*`、`astra_group_fast_policy`。

分组档位策略与倍率、不可变账单快照；显式开启的分组可让 Key 选择档位并固定到对应的供应商账号，选路、重试和恢复只在所选档位内进行，覆盖 HTTP、SSE 和 WebSocket；普通分组保持原行为。原生 Key、分组、账号的档位配置在同一事务中保存。按 Key 选定的固定档位不随上游回显改变。GPT-6.3 Astra 使用原版模型识别规则，接受 Fast 并记录账单快照，不接受强制 Ultrafast。对普通自定义中转账号，管理员可显式启用原版的“忽略上游 default 档位降级”。原版的显式 flex 降级规则仍生效。

分组选择「强制使用标准」时，OpenAI 请求显式发送 `service_tier=default`。客户端的 Fast / Ultrafast、旧加速开关、全局升档或过滤字段规则均不会改变该决定；全局对最终标准请求的明确拒绝仍生效。此约束不依赖可选的分组加速策略开关，与按 Key 选择固定档位互斥，已登记为固定加速档的凭据不参与标准请求。复用最终出站档位计费，不改标准价格、分组倍率或既有更低档位响应的降价规则；已有 WebSocket 会话需重连。

新值通过增量迁移放宽原字段的 CHECK，旧数据不改写。先完成新版发布与旧接流退役，再在管理页启用。已启用此策略后若需回滚到不识别它的旧版本，须先用新版管理 API 恢复相关分组原策略及旧档位开关，并确认认证缓存失效，不能仅回滚二进制。

GPT-6.2 价卡的 Ultrafast 倍率留空时，按本仓库既有售价固定为 6 倍（`keepSourcesGPT62CardUltrafastDefault`），不采用原版 2027-03-01 前 3 倍、之后 6 倍的默认值；需要原版口径时在价卡上填写 Ultrafast 倍率，价卡值始终优先。没有价卡的 GPT-6.2 请求按原版目录价和原版默认倍率计费。原版对自带强制标志的 Pro 套餐检查保持原样，不扩展到本仓库的显式 Ultrafast 策略和 Key 档位。

### Grok 拒绝费与模型目录

标签：`grok_content_rejection_billing`、`content_rejection_public_disclosure`、`grok_canonical_model_catalog`。

可选的固定内容拒绝费：请求前预留余额和 Key 额度，每个请求只结算一次；已发送的同步请求结果未知时，按持久化的截止时间由后台释放，绑定任务的请求由任务终态结算；面向用户的说明不暴露供应商细节。导入规范的 Grok 模型名。

- `openai_plugin_transport.go`、`grok_media.go`：在实际发出请求的位置各加一行，记下上游响应的状态码和请求标识（`X-Client-Request-ID`、`X-Request-ID`、`CF-Ray` 及账号的 `upstream_request_id_header`）。
- `upstream_rejection_trace.go`、`openai_gateway_rejection_billing.go`：把这些标识写入账本证据。结果未知、免费释放和收取固定费的预留都带上；超时释放时保留释放前记下的标识。记录的状态码是上游响应实际携带的，网关自己合成的错误码不写入。它们只用于与供应商账单逐笔核对，不参与任何扣费判断。
- 三个固定标识只保留可见 ASCII、最长 128 字节，不符合的整个丢弃。账号声明的请求号在所有结算路径上（含 `grok_media_rejection.go` 的视频任务核对）先确认数据库能存：含控制字符或非法 UTF-8 时丢弃，超过用量表列宽时按用量行的方式截断。响应头的内容不会让任何一次结算失败。
- `upstream_rejection_recovery.go`：设置项 `upstream_rejection_deadline_release_paused` 为 `true` 时跳过超时释放并保留预留；不存在或为 `false` 时照常执行；其他取值（含空值）或读不到时按暂停处理。每次释放前都重新读取，设置后正在进行的一轮也立即停下。释放汇总和暂停状态的变化以 warn 级记录，只记 warn 及以上的部署也能看到；有释放失败的一轮记为 error。
- `openai_gateway_grok.go`、`openai_gateway_chat_completions_raw.go`：原版为 composer 模型的每张输入图片先发一次描述请求，再发正式请求。一次预留只覆盖一个上游请求，所以请求带着预留时，桥接在发出第一个描述请求之前返回，直转入口据此回 400（该分组下此模型不支持图片输入）。此时没有任何上游请求，预留按“未发送”立即释放、不收费。没有预留的请求（未开启该策略的分组）桥接行为不变。判断与错误定义在 `upstream_rejection_gateway.go`。

### DeepSeek 联网工具

标签：`deepseek_tools`、`deepseek_builtin_tools`、`deepseek_tool_compat`、`deepseek_tool_endpoints`、`deepseek_in_chat_tool_types`、`deepseek_tool_discovery`、`deepseek_group_tool_pricing`。

托管工具执行器：保留客户端 `stream`，复用现有协议事件转换器实时转发公开文本，内部工具调用留在执行器内；首字在有效内容写出后记录。工具名在请求之间保持稳定。明确的 Fetch 目标失败会以固定工具错误回传，其他工具故障沿用原有降级规则。逐轮确认用量，预留、结算和去重沿用原有路径，客户端断开后不再启动新工具。

可选工具不拖垮普通请求（`deepseek_tools_hosted.go` 入口；`tryForwardDeepSeekTools` 不接手时把要走普通路径的请求体交还 `openai_gateway_forward.go`、`openai_gateway_chat_completions.go`、`openai_gateway_messages.go` 的调用点）：

- 识别两族联网工具类型：`web_search`、`web_search_preview`、`web_search_20*`、`web_fetch`、`web_fetch_20*`，以及供应商风格的 `deepseek_web_search`（等同搜索）和 `deepseek_read_url`（等同抓取）。工具可用时两族都由托管循环执行并计费，三种协议一致；强制选择供应商风格工具与强制 `web_search` 相同。
- 托管循环不接手（分组未开启工具，或 `tool_choice` 为 `none`）时，转发前移除供应商风格的条目：普通路径会把它们原样发给供应商，由供应商执行按次收费的工具，而这类请求只按 token 计费。`tool_choice` 不是 `none` 时附上联网不可用提示。除关闭工具分组的 Chat 请求外，`web_search*` / `web_fetch*` 沿用现有处理（Messages 路径之后还有原版的搜索模拟）。移除是对请求体的就地编辑，其余字节保持客户端原样。
- 准备阶段失败（后台请求、没有可用的工具账号、价格未配置、请求形态不支持、用量日志不可写）时尚未向上游发送或预留任何内容，并记一条警告：只有网关自动附加的工具时，请求按客户端原样转发；客户端自己声明了联网工具时，移除两族的全部条目和 `max_tool_calls`，附上不可用提示，按普通请求转发和计费，不再返回错误。
- 沿用既有降级路径时，`tool_choice` 若强制的正是被移除的工具，改为不强制。`tools` 为空时连同 `tool_choice` 一起删除。提示文案与托管循环降级时使用的是同一条。
- 关闭工具的分组收到 Chat 请求时，由 `deepseek_request_json.go` 一次定位顶层字段。非函数工具按 `web_search`、`web_fetch`、`deepseek_web_search`、`deepseek_read_url` 类型前缀匹配。客户端函数可以与联网工具同名。无联网条目时保留原请求字节。移除时一次拼接，保留无关字段和剩余工具的原始字节。沿用联网不可用提示，选择为 `none` 时不附加提示。
- 此 Chat 过滤路径把 `tool_choice` 归一成目标类型和目标名。优先取顶层 `name`，再取 `function.name`。显式目标名命中保留条目时原样转发。函数取 `function.name`，扁平声明可用顶层 `name`，其他条目按 `name` 和 `type` 匹配。若目标名仅命中已移除条目的名称、类型或家族前缀，选择视为失效。没有目标名时，裸 `tool`、`function` 和匹配已移除条目的类型或别名同样视为失效。还有工具时把失效选择改成 `auto`。工具删空时省略 `tools`，同时省略失效选择或字符串 `required`。字符串 `auto` 和 `none` 以及未命中移除条目的其他选择保持原样。
- 顶层不得重复声明 `tools` 或 `tool_choice`。只有 `tools` 是数组时，才检查两个工具字段内部的重复键、容器深度和数组长度。转义后同名也算重复。容器深度最多 128 层（含根对象），每个数组最多 32768 项。重复键拒绝仅适用于两个工具字段。需要添加联网不可用提示时，将提示追加到最后一个 `messages`，使按最后同名字段解码的上游能读到它。校验失败会在转发和计费前返回 `400 invalid_request_error`，也不会给账号记一次失败。队列已发送心跳时，HTTP 状态已经提交为 200，客户端通过现有 Chat SSE 错误帧收到校验失败原因。扫描、解码和拼接均检查上下文取消。过滤器遇到取消或超时时会返回原始上下文错误，调度器不记录账号失败样本。固定 Chat 账号收到含 `input` 且无 `messages` 的 Responses 形状时也执行过滤，联网不可用提示写入 `input`。发往原生 Responses 上游的请求沿用既有处理。
- 原生透传分支已删除：原来在账号开启 `deepseek_native_tools_enabled` 且使用原生 Responses 协议时把工具交给供应商执行并按其计数结算（原 `deepseek_tools_native.go`），并在共用的 `openai_gateway_response_handling.go` 中挂接了 SSE 观察。账号上已保存的 `deepseek_native_tools_enabled` 仍可通过校验，但不再有任何行为依赖它，账号表单上的开关也已移除。

独立工具接口（`deepseek_tool_requests.go`、`deepseek_tool_endpoints.go`，路由在 `routes/gateway.go`，入口 `handler/openai_deepseek_tools.go`，标签 `deepseek_tool_endpoints`）：`POST /v1/tools/search|fetch|ocr|asr|tts` 按原版独立工具端点（`gateway_web_search.go`）的做法实现为单次转发，不进入网关工具循环。

- 准入沿用已开启工具的 DeepSeek 标准分组和原有权限。分组 `model_pricing` 中的 `tool` 行必须使用单个保留 ID、对应单位和非负 1× 单价。按选中组冻结倍率或个人专属倍率预留和结算，用量记录区分原价和实付。旧配置保存固定价，显式转换时同次清除旧价格。详见[工具计费与回退](DEEPSEEK-TOOLS.md#分组模型定价)。
- 请求检查在任何供应商调用之前：每个工具有请求体上限（Search/Fetch 1 MiB、TTS 64 KiB、ASR 9 MiB、OCR 101 MiB）；OCR 与 ASR 必须是只含文档所列字段的 multipart，按文件签名识别类型，ASR 只接受 16 位 PCM WAV 或 Ogg Opus 并读取时长（≤120 秒）；独立 Search 放行合法的 `ori_question`、`localization`、`need_content`，对话内搜索仍只接受 `query`、`count`；TTS 只接受 `text`、`voice_id`、`format` 和布尔 `filter_markdown`，计费字符 ≤1 万。Search 查询和原始问题、Fetch 地址和 TTS 文本经过内容审核。计费准入在读取请求体之前完成。
- 计费：只按供应商成功响应确认的单位结算——OCR 为 `page_count`（至少一页结果，最多 1000），ASR 为供应商返回的 `ceil(duration_ms/1000)` 秒（按音频时长计费，`text` 为字符串即可，静音得到的空文本同样计费；`text` 缺失或不是字符串不计费；文件声明的时长只用于发送前检查，不决定扣费；上限按文件大小推出，每 16 字节最多 1 秒（对按不连续传输编码的静音也成立），只用于挡住离谱的返回值），TTS 为请求文本的计费字符（汉字计 2）。失败、空结果（ASR 除外，见上）和错误包体不计费。五个工具共用 `DeepSeekToolUsage` 快照与 journal；旧配置的快照和账单指纹保持原样。分组模型价快照保留实际倍率与工具实付合计，去重指纹包含该倍率和原始千次单价。具备确认用量和成功出站证据的最终检查点私下保存本次登记、序号与计量摘要。同步结算和后台恢复在同一事务核对归属、记录用量和去重。未确认用量和后续未知出站继续受保护。倍率缓存以继承标记表示无专属值，编辑或清空专属倍率会失效相关缓存。分组与个人倍率按数据库精度校验，用户与倍率写入失败共同回滚，清空倍率保留 RPM。供应商采购价（含三个新工具）改为可选，缺失按 0 计入利润统计。
- 认证缓存采用 v35 快照。认证并发读取按本机和共享版本隔离，失效时原子更新共享版本，旧读取只能按版本条件回填。已开启工具的普通直连密钥每次认证增加一次主库查询，核对用户、密钥、分组、更新时间、行版本与专属倍率。行版本仅在快照寿命内比较是否相等。个人倍率仅冻结在请求副本。未开启工具的直连 DeepSeek 组在一级缓存命中时查询共享版本。缓存读失败时直接回源，写端完全断连时另一实例的旧关闭状态可能延迟重新启用。智能对话沿用实时选组。智能密钥的独立工具只查当前主组，同一语句核对绑定、授权、工具行和个人覆盖。直连和智能独立工具均在核验通过后冻结报价，冲突时最多绕过旧缓存完整重读一次，仍不能确认即停止派发。直连合并查询的后续请求须分别核验自己的报价。
- 预留：按请求预估金额（1 次；ASR 120 秒；TTS 实际字符；OCR 只有签名校验过的单帧图片（PNG、JPEG、简单 WebP、头部一致的 BMP）按 1 页，PDF、Office、TIFF、GIF 等可能多页的文件一律按 1000 页）做固定费准入与在途预留，请求结束时释放一次。OCR 的预留因此是扣费上限。
- Fetch 的 HTTP 404 独立处理。独立端点保留 404 并设置 `x-should-retry: false`，无论错误原因都不换号。沿用个人出站检查的错误正文判定，预读中断或出站结果未知时不得仅凭缓冲字节重新判定。仅在完整、无重复字段、无用量或成功信号的标准 JSON 错误中匹配 `error.type=not_found_error` 和 `error.message=failed to fetch URL`。路由等其他 404 返回通用固定错误，读失败或超过 64 KiB 时明确结果未知。托管对话只在本次请求内按规范化参数摘要复用失败结果，省略失败项的地址。公开结果和私有续轮中成对替换失败调用的 ID，内部仍按原 ID 检测冲突，成功项保留原 ID。明确的目标错误不影响搜索和其他地址。失败释放预留，不增加抓取用量。后续发送仍须通过原有出站状态检查。
- 账号：在本分组可调度、启用了工具的 DeepSeek API Key 账号中用原生调度器选择，`account_id` 仍可固定。列表来自调度快照的精简投影，是否提供工具按每个账号的完整记录判断。只有供应商在转发任何内容之前明确拒绝（401、402、403、非 Fetch 的 404、405、429、500、503 或请求无法构建；一个账号开关同时启用五个工具，上游缺少某个工具时返回 404/405）才换下一个账号，每次尝试使用独立的 journal 条目，账号槽位在每次尝试结束时释放；发出后连接失败、502、504，以及 200 之后响应体被截断、过大或无法解析，都视为结果可能已完成，不重发、不计费并告知客户端不要自动重试。对话内托管工具的选号不变：不固定账号时只使用自身提供工具的模型账号，否则工具不可用（走已有的放行逻辑）。
- 超时与断开：Search/Fetch 60 秒，ASR 5 分钟，OCR 10 分钟，TTS 15 分钟；OCR 与 ASR 在客户端断开后让供应商调用完成并计费，用户并发槽位也持有到处理结束，不随断开释放；TTS 随客户端断开取消上游。OCR 在等待期间转发供应商发送的前导空白以保持连接，并在结算后再发送结果；TTS 音频直接流式转发（音频长度只随音频本身发出），开始收到音频后客户端断开或网关自己的截止时间到达仍按输入字符计费，只有供应商中途中断不计费。
- 未扣费结束的 journal 条目（换账号、被拒、失败）保持 pending，到截止时间后由后台恢复任务按“无用量”关闭，与现有失败路径相同；现有接口不能在不写用量行的情况下提前关闭它们。

工具发现与对话入口（`deepseek_models.go`、`gateway_handler.go`、`gateway_service.go`、`group_model_allowlist.go`）：专用 DeepSeek 分组的普通模型目录和 Codex 清单不返回五个独立工具标签 `deepseek-tools-{search,fetch,ocr,asr,tts}`，普通模型详情也不返回这些标签。普通目录合并可调度账号的映射和无映射账号所支持的内置模型，再应用分组白名单；白名单不能通过通配映射重新引入这些标签。HTTP 对话与相关 token 计数入口发现这些 `model` 值时，在调度和计费前按入口协议返回 404，提示对应的 `POST /v1/tools/*`，不受白名单开关影响。标签匹配忽略大小写与首尾空白，不占用其他 DeepSeek 别名；其他平台及 Composite 仍使用原有目录与入口规则。

广场工具行保留英文 ID、实付单价与适用分组，显示独立调用端点和可展开的 cURL，无实际凭据；表格上方分别说明调用方式与计费规则，工具 ID 说明使用共享表头问号，按倍率计费的行另列基准价和生效倍率。接入说明和个人用量只显示面向调用者的信息，旧价转换仍在管理端。对话内联网等完整接入说明见下载文档和 [DeepSeek 工具](DEEPSEEK-TOOLS.md)。

强制工具调用（`deepseek_forced_tool_choice.go`，在 `openai_gateway_cc_pipeline.go` 的 Chat Completions 共用出站点调用一次）：DeepSeek 默认开启思考，并在思考开启时拒绝强制的 `tool_choice`（`required` 或指定函数）。对这类请求关闭思考并去掉 `reasoning_effort`，保留客户端要求的工具调用；`auto`、`none`、未设置以及其他上游的请求字节不变。三种入站协议都经过这个出站点。

### 付费请求的连接重置与准入审查

标签：`paid_submission_no_replay`、`admission_only_content_moderation`。

原生 HTTP Responses 复用出站传输跟踪。连接重置时，只允许在明确未发送且没有上游响应、没有提交客户端结果的情况下，以新请求在同一账号重试一次。关闭传输层对已写出 POST 正文的自动重播。对可能已送达的请求和已经取得上游响应头但未完整结束的 SSE，停止同账号重试与换号；响应头仍可写时返回 `X-Should-Retry: false`。这不改变对明确上游拒绝的既有处理，也不改变既有计费规则。

启用账号审查豁免时，普通网关请求仍使用上游的选号后审查。异步图片生成、编辑和独立工具在受理路径没有选号后补查，有效的内容审查在创建任务、预留和工具调用前完成。

### 工作台、Canvas 与智商检测嵌入

标签：`embedded_session_recovery`、`canvas_embedded058`、`studio_compact_host_shell`、`studio_conditional_key_name`、`studio_release056`、`intelligence_embed`。

主站只增加精确同源路径的无凭据链接、外观消息和既有会话续期挂接。业务逻辑在 Portal 和独立客户端中。

### 日志保留与备份

标签：`external_log_cleanup_owner`、`admin_history_retention`、`backup_execution_deadline`、`backup_bounded_disk`、`scheduled_backup_handoff`、`backup_connection_credentials`。

- 外部日志保留归属开关，默认关闭；开启后拒绝原生用量清理。管理员历史统计在明细删除后保留紧凑汇总。
- 备份总时限两小时，租约与截止时间分离。完整 gzip 只生成一次，分片按偏移从该文件上传，不再另存分片临时文件。
- 已开始的定时备份创建沿用原执行期限，旧后台在创建结束前保留依赖。内部运行状态让发布工具避开备份并校准交接等待。
- S3 连通性测试在 Endpoint 和 Access Key ID 与已保存设置匹配时可复用密钥。显式配置 Endpoint 时可以改变签名 Region，省略 Endpoint 时要求 Region 匹配。已保存设置和试连都使用路径式寻址时可以换桶，其他情况要求桶名一致。根地址或路径式寻址的 Endpoint 允许增减一个等价的尾斜杠。虚拟主机式寻址使用带路径的 Endpoint 时，路径必须一致。

### 窄屏日期范围弹层

标签：`date_range_picker_viewport_fit`。

共享日期范围选择器在打开和调整窗口尺寸时约束弹层的宽度及水平位置；空间足够时保持原有按钮对齐，不改变预设、自定义日期和提交规则。

### 依赖安全与兼容

标签：`dependency_security*`、`image_decoder_security`、`upstream_compatibility`。

只批准依赖版本与校验和的变化（例如升级 `golang.org/x/image` 修复 WebP 解码漏洞），保留原有解码与尺寸检查。 前端将 DOMPurify 的直接依赖和传递依赖最低版本升到 3.5.1，修复 `GHSA-hrxw-jjj6-2g2j`，不改变应用的 HTML 清洗调用。

## 回退

回退到原版基线会恢复原版的监测默认值；新增的 settings 键可以留存，不需要恢复旧数据库或重算历史。余额相关回退保留来源和关联文件，不改变 Sub 账本；Portal 同时承载首页和工作台，不能为退出余额功能而停止整个 Portal。
