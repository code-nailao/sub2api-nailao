# Sources 与原版的差异总表

本仓库基于 [Wei-Shaw/sub2api](https://github.com/Wei-Shaw/sub2api) 二次开发，许可证沿用原版的 LGPL-3.0。本文逐项说明相对原版改了什么、为什么改、代码在哪里，同时作为 LGPL 要求的修改说明。

后续升级、改页面或删代码前，先核对本表和逐文件清单，避免丢失已有能力。**“差异已登记”不等于“功能验收通过”；删除一项能力必须明确决定并说明迁移影响。**

## 对照基线与完整性

- 原版基线：[.upstream-sub2api](.upstream-sub2api) 记录固定的原版版本、提交和镜像摘要（当前为 v0.2.28）。本仓库版本见 `backend/cmd/server/VERSION`，变更记录见 [CHANGELOG.md](CHANGELOG.md)。
- 核心逐文件登记：[CORE-PATCHES.json](docs/sources/CORE-PATCHES.json) 列出 `backend/`、`frontend/`、`Dockerfile` 中每个相对原版有变化的文件、修改后的 sha256 和功能标签；说明见 [CORE-PATCHES.md](docs/sources/CORE-PATCHES.md)。不允许目录级豁免。
- 全仓路径对照方法见 [UPSTREAM-DIFF.md](docs/sources/UPSTREAM-DIFF.md)。
- 二开代码按位置分三类：原版文件上的小挂接（受上面的清单约束）、`backend/` 和 `frontend/` 中带 `sources` 前缀或位于 `features/sources/` 的新增文件、`extensions/` 下的独立模块。

## 二开能力

“入口”列给出查找起点，完整路径和标签以机器清单为准。原版已有的用户、Key、认证、调度和计费能力继续保留，不因不在下表而删除。

| 能力 | 相对原版的改动 | 入口 / 说明 |
| --- | --- | --- |
| 品牌、主题、首页 | Sources 品牌；8 套本地色板和深浅色，首页与控制台同源同步；独立首页与内容编辑器，顶部服务状态与文档链接可在后台配置并发布；价格区同源读取公开模型广场，直接复用主站的共享广场组件，首页默认推荐范围；广场未开启或请求失败时回退静态价格表；福利按钮只导航 | `extensions/sources-brand`、`extensions/sources-portal`、`extensions/sources-ui`、`frontend/src/features/sources/`；[主题偏好](docs/sources/THEME-PREFERENCES.md) |
| API 域名的主站提示 | 直接用浏览器打开 API 域名时，404 JSON 的错误信息里附带主站地址；状态码、类型和模型接口不变 | `deploy/nginx/sub2api-api-only-locations.conf` |
| 公开价格适配器 | 独立服务读取已有模型广场，只发布显式选择的模型与分组；支持多模型族文本报价，将价格转换为人民币并输出标准价格 JSON；可为同组已选择模型显式增加外部报价别名，保留原名且复用同一金额、缓存字段与分时规则，不改请求或主站模型目录；显式分时规则在本地按当前时段计算，报价版本在调价边界推进，源快照限时有效；不持有登录凭据、不参与主站计费 | [独立价格服务](extensions/sources-pricing-feed/README.md) |
| 上游账号余额 | 账号列表增加上游钱包余额列和配置抽屉；支持 New API 个人访问令牌和 Sub2API 钱包来源；Sub 默认复用账号 Key，也可配置独立查询 Key，复用原生 AES-GCM 加密存储，仅用于余额查询且不回传明文；独立模式下调用 Key 更换或删除不使查询身份失效；New API 凭据加密存于 Portal，Sub 独立查询 Key 加密存于主站受管配置；查询凭据、地址或代理变化需要重新确认关联；查询失败不显示为 0；只改模型映射等元数据时保留已验证的绑定和快照 | `account_wallet*`、`features/sources/balances`、Portal；[上游余额](docs/sources/UPSTREAM-BALANCE.md) |
| 余额自动刷新 | 持久化余额快照，成功后定时刷新，长查询与短轮询分离并限制并发 | `account_wallet*`、Portal |
| 共享钱包与提醒 | 管理员把多个账号关联到同一钱包、指定代表账号；低余额与恢复提醒按事件去重投递 | `wallet*`、Portal |
| 上游余额总览 | 只读汇总所有上游钱包：余额、近期消耗速度（自动或近 1/6/24/72 小时，汇总共享钱包成员用量）、预计可用时长、可独立选择的覆盖目标、可自定义的缺口目标（默认 6/12/24/48 小时）、最近查询时间与数据新鲜度；默认按「分组管理」的分组顺序分组展示，行内标出分组，统计与快捷筛选合为一行，可按单个分组包含、多个分组排除（原生平台图标，按分组管理顺序排列）与调用状态筛选（条件保存在本地，清除临时筛选保留排除名单），缺口目标在弹窗中调整并保存在本地，也可点表头按余额、速度、可用时长排序并一键回到分组顺序；余额名称可在总览内单独改名，不改账号名称、钱包成员、余额或提醒规则；标出同站未合并账号和旧命名；同站候选可打开独立合并任务视图（无其他设置页签，查询配置可往返并保留草稿），默认仅展示当前候选及已选渠道，同页选择和验证查询渠道，预选仍可合并的候选账号，确认共用余额后沿用原流程保存；点击余额复用账号管理的余额配置抽屉（紧凑摘要，查询与钱包保存入口分开，滚动区宽度稳定，配置加载失败时保留已知信息、暂停未知绑定的编辑并提供重试）；上游名称打开已配置的余额查询站点，未配置时进入查询设置，不以模型 API 地址推测站点；总览读取不主动查询上游，不改变余额或计费；成员合并须在钱包管理中显式确认 | `features/sources/balances/UpstreamBalancesView.vue`、`account_wallet_overview*`、`account_wallet_samples*`、`sources_account_wallet_samples` |
| V1 渠道监控 | 默认黄色 20 秒、总超时 60 秒且可热更新；管理员手动排序；覆盖请求为 stream 时按 SSE 终态判断；管理员列表附带探测 Key 当前所属计费分组 | `channel_monitor*` |
| V2 渠道卡片 | 按品牌分区的卡片，显示倍率、缓存率、可用率、首 Token 延迟和状态条；管理员可两级排序、覆盖分类、选择生图分组方式，配置与版本号同事务保存；分组卡片、筛选和矩阵仅展示启用且未删除的分组，平台和模型统计仍计入历史流量；普通用户只看授权展示的数据；V1 保留 | `features/sources/monitor-v2-cards`、`channel_monitor_v2_display_order*`、`channel_monitor_v2_repo.go`；本地预览见 [extensions/sources-monitor-local](extensions/sources-monitor-local/README.md) |
| 渠道状态设计预览 | 主站导航默认使用同源路径，有效的本地配置可指定主站源 | [渠道状态设计预览](extensions/sources-monitor-design/README.md) |
| 后台渠道列表默认分组顺序 | 管理员「渠道管理」列表默认按「分组管理」设置的分组顺序展示：启用渠道在前，同状态内有合格关联分组者按分组 `sort_order`、分组 `id`、渠道 `id` 升序，无合格关联分组者按渠道 `id` 排在该状态末尾；合格分组指启用且未软删除，一个渠道绑定多分组时取 `sort_order ASC, id ASC` 最前的一条。名称/状态/创建时间列仍可手动排序，工具栏「按分组顺序」恢复默认并回到第一页、清掉表头箭头；只改后台列表展示顺序，不改计费、调度、分组绑定，也不新增字段或迁移 | `channel_repo.go` 的 `group_order` 排序键、`ChannelsView.vue`、`DataTable.vue` 的 `clearSort` |
| 创建密钥推荐分组 | 管理员在「系统设置」的功能页签里挑选一批推荐分组，并可自定义切换标签（留空为内置文案「站长推荐」）；用户创建密钥时，弹窗在「厂商」行上方显示「推荐 / 全部分组」分段切换，默认进入推荐，厂商卡片的数量与禁用态、分组下拉都只按推荐分组计算，选择记在浏览器本地；推荐名单与用户可用分组求交集，已删除或无权使用的 ID 被静默忽略，没有交集时不显示切换；只缩小创建弹窗的展示范围，不授予任何权限，编辑密钥、密钥列表筛选、`/groups/available`、分组可见与绑定校验、网关和计费都不变；未配置时弹窗与原来一致，普通用户看不到任何编辑入口；设置以逗号分隔的分组 ID 字符串存储，公开接口只多出 ID 数组和标签文字，无数据库迁移 | `sources_key_recommended_groups.go`、`KeysView.vue`、`utils/recommendedGroups.ts`、`SettingsView.vue` |
| 密钥更多设置与缓存时长 | 创建与编辑密钥将工具注入、自定义密钥、IP、额度、速率和有效期收进「更多设置」；使用无外框折叠行，新建默认折叠，编辑已有配置时展开，校验失败展开对应输入。展开和收起有平滑过渡，快速切换时从当前画面继续，表单草稿保留；密钥弹窗预留滚动条空间，避免展开后内容横向收缩；系统开启减少动态效果时直接切换。Anthropic 分组使用现有 Select 组件选择跟随全局设置、关闭（不注入）、强制 5 分钟或 1 小时；新建弹窗默认跟随全局设置，已有密钥保留原值，API 省略字段时保留继承行为。仅在实际发往 Anthropic 账号时生效，密钥设置优先于账号和全局。显式时长只改写已有缓存断点，不新增缓存写入量；非 Anthropic 分组不改写已保存的缓存设置 | `features/sources/key-settings`、`sources_anthropic_cache_ttl.go`、Key API 与认证缓存；迁移 `274_sources_api_key_anthropic_cache_ttl_mode.sql` |
| 模型广场（模型视角） | 主站与首页直接复用同一个 `ModelPlaza`，共用平台与分组筛选、搜索、推荐范围切换、分组摘要，以及模型和工具价格。模型按平台和名称去重，搜索模型时只匹配模型名；未选单组时，取当前范围内首档输入实付价最低分组的一整套报价并标明分组。「可用分组」列出当前范围内提供该模型的分组与倍率。选中分组后，展示完整分组名、倍率和描述，以及该组价格（含高峰与生图独立倍率）、缓存价与阶梯。两处的「显示官方价格」开关均默认开启。主站默认展示全部可见分组，首页默认推荐范围；右下角的推荐切换与创建密钥弹窗使用同一后台名单和文案。从推荐切换到全部时保留仍有效的具体分组，只有清空分组或分组失效时才隐藏摘要。分组按钮在两行内能放下时全显，超出才折叠。两个页面各自负责请求加载和 Markdown 内容；主站通过插槽提供当前视图 CSV、全部可见分组 CSV、完整 Markdown/JSON 下载和公开 JSON 地址；完整下载不受页面筛选影响，包含模型、工具、缓存时长、图片、阶梯及条件规则。官方参考价独立声明币种，管理员可维护精确平台/模型的人民币或美元参考卡及来源，保存有并发版本保护；价格不同不再触发隐藏，参考卡不参与计费或权限。原版广场页保留，路由入口接入二开页面。国模说明文案与识别前缀由管理员在「系统设置 → 模型广场」维护并随公开接口下发，访客没有编辑入口；原「可用渠道」对用户下线并重定向到广场 | `features/sources/model-plaza`、`extensions/sources-ui/model-plaza/ModelPlaza.vue`、`router/index.ts`、`AppSidebar.vue` |
| 用量缓存列 | 管理员用量表的“性能”列改为缓存比例；缺失或零分母显示为未知；原生 TPS 保留 | `features/sources/usage` |
| Fast / Ultrafast 档位 | 分组档位策略、自定义价卡、倍率预设和不可变账单快照；显式开启的分组可按 Key 档位选择固定供应商账号，普通分组行为不变；覆盖 HTTP、SSE、WebSocket | `request_speed*`、`openai_group_service_tier*`、`features/sources/pricing` |
| Grok 内容拒绝费 | 可选的固定拒绝费：请求前预留余额和 Key 额度，每个请求只结算一次；已发送的同步请求结果未知时，超过持久化截止时间（30 分钟生命周期+10 分钟宽限，未知时缩短为 10 分钟）由后台释放固定费预留；从未知释放的迟到结果只记录不扣费，从已发送释放（进程推定已停止）后迟到的普通用量仍按普通路径扣一次，迟到拒绝不扣费；绑定任务的请求与升级前已在等待的历史冻结仍待人工核对；结果未知或免费释放的预留记录上游响应的状态码和请求标识（`X-Client-Request-ID`、`X-Request-ID`、`CF-Ray` 及账号指定的请求号头），超时释放后保留，只用于对账、不参与扣费；设置项 `upstream_rejection_deadline_release_paused` 可暂停后台超时释放；一次预留只覆盖一个上游请求，因此开启该策略的分组里 composer 模型不接受图片输入（原版会先为每张图另发一次描述请求），直接返回 400，不发出上游请求、预留立即释放，未开启的分组照常桥接；规范化 Grok 模型名 | `grok_media_rejection*`、`group_upstream_rejection_billing*`、`upstream_rejection_trace*`、`handler/upstream_rejection_*` |
| DeepSeek 工具 | 可选的联网搜索与抓取：分组售价、共享供应凭据、Key 级自动工具；在 Responses、Chat、Messages 三种协议中执行；保持真实流式；按确认的用量结算并可从检查点恢复；工具失败时降级为不联网回答；注入的工具名稳定，以利于前缀缓存；识别两族工具类型：`web_search*` / `web_fetch*` 与供应商风格的 `deepseek_web_search` / `deepseek_read_url`；托管循环不接手时（分组未开启工具或 `tool_choice` 为 `none`）转发前移除供应商风格的条目，避免供应商执行未计费的工具。关闭工具的分组收到 Chat 请求时，按联网工具家族的类型前缀过滤，客户端函数保留。固定 Chat 账号接收 Responses 形状的请求也走此过滤。入站查重同时记录工具与消息字段的字节范围，原始请求体直接复用这些范围，改写后的请求体重新扫描。`tools` 为数组时才严格解析两个工具字段的内部内容。没有联网条目时原样返回。需要追加不可用提示时写入最后一个 `messages`，固定 Chat 账号的 Responses 形状则写入 `input`。`tool_choice` 统一按目标名匹配，缺少名称时按类型匹配。显式命名的保留工具优先。还有工具时把失效选择改为 `auto`。工具删空时省略 `tools` 以及失效选择或字符串 `required`，保留 `auto` 和 `none`。本地校验拒绝及过滤期间的上下文取消或超时都不计入账号失败。同一分组发往 DeepSeek Chat 上游时，取得连接或写出请求后遇到传输错误会结束本次请求。此路径禁止 HTTP 客户端重放已写出的请求体，包括 HTTP/2 的 `REFUSED_STREAM` 重试。在缓存满、客户端获取失败、DNS 或拨号失败等场景，传输能确认请求尚未取得连接且未写出时仍可换号。未取得用量的失败请求不扣费。工具在准备阶段无法使用时请求按普通路径回答而不报错（客户端声明的联网工具被移除并附上不可用提示）；未使用的原生透传分支已删除。独立工具接口 `POST /v1/tools/{search,fetch,ocr,asr,tts}` 是单次转发：OCR 按确认页数、ASR 按秒（向上取整，按小时定价）、TTS 按输入字符（汉字计 2，按 1 万字符定价）计费，价格固定、不乘分组倍率，未定价的工具不提供；请求在发给供应商之前检查大小、格式和时长并预留预估金额；在本分组启用工具的账号中调度，只在供应商明确拒绝且尚未转发任何内容时换号，结果未知的请求不重发；失败、空结果和错误包体不计费（ASR 按时长计费，静音同样计费）；供应商采购价改为可选。模型广场从同一分组配置发布工具最终售价、人民币币种与计费单位，沿用分组可见性，不输出供应账号或采购成本；共享广场在对应平台区块内显示工具价格并跟随平台、分组与搜索筛选，不重复应用模型倍率；工具采用稳定英文 ID，广场显示独立端点及可展开的 cURL 示例。专用 DeepSeek 分组的普通和 Codex 模型目录排除 `deepseek-tools-{search,fetch,ocr,asr,tts}`；普通目录合并账号映射与可调度的无映射账号所支持的内置模型，再应用分组白名单。将这五个标签填入专用 DeepSeek 分组的 HTTP 对话请求 `model` 时，在调度和计费前按入口协议返回 404，并指向对应的 `POST /v1/tools/*`；其他模型别名、平台及 Composite 规则保持不变。完整 Markdown 下载为可见工具附上一份接入说明，JSON 提供结构化 `tool_integration`；CSV 与 JSON 价格行追加 `tool_method` 和 `tool_endpoint`，工具行保留 `model` 列中的英文 ID 以兼容旧格式。接入方式见 [DeepSeek 工具](docs/sources/DEEPSEEK-TOOLS.md)。后台五项工具售价支持小数输入，保留非负、必填及空价停用语义；创建和编辑 Key 时，「DeepSeek 工具注入」开关位于分组下方的「更多设置」内，未操作时保留既有继承状态，关闭仅停止自动注入搜索与抓取，客户端只声明搜索时不再附加抓取；显式工具、客户端函数或独立工具接口继续可用；分组未启用工具时开关显示不可用，并保留 Key 原有设置 | `deepseek*`、工具 journal |
| 工具上传准入与付费超时 | 独立工具在读取正文前检查计费资格并应用单工具大小限制，复用原版入站重复字段检查。独立工具、对话内托管工具、OpenAI 和 Grok 的联网搜索及媒体生成、`alpha/search` 等付费提交收到 HTTP 408 后按结果未知处理，停止自动重发。Responses、Chat 和 Messages 按实际转发的工具判断是否可能执行供应商检索，包括公网、文件、集合与连接器。强制已声明的客户端函数或 `allowed_tools` 明确只允许此类函数时，未选中的检索工具不影响重试。OpenAI 按函数名称和命名空间匹配。转发到原生 Anthropic 时，强制具名选择必须从 `tools` 数组中唯一匹配已声明的客户端工具，才允许在 408 后换号。`tools` 不是数组或无法匹配时，按结果未知停止。已开始的 Responses SSE 流以 `response.failed` 报告结果未知。OpenAI 兼容 Messages 的排队心跳在首次提交响应头时带上 `X-Should-Retry: false`；结果未知时以 SSE 错误结束。尚未开始流式响应时，结果未知仍返回 HTTP 408 和相同响应头。搜索模拟和管理端测试搜索可在确认请求尚未发送或收到明确的 HTTP 401 鉴权拒绝时换供应商。408、发出后的传输失败和其他结果不明的响应仍禁止换供应商。用量仍按已确认的结果结算 | `AdmitDeepSeekToolBody`、`openai_gateway_upstream_errors.go`、`openai_images*.go`、`openai_alpha_search.go`、`websearch/manager.go` |
| Responses 连接重置 | 原生 HTTP Responses 仅在传输层确认请求未发送、尚无上游响应且客户端仍可接收时，重新构建请求并在同一账号重试一次。请求可能已经发送、或收到上游响应头后 SSE 中断时，停止自动重试和换号；响应头尚可修改时返回 `X-Should-Retry: false`。HTTP 传输层不自动重播已写出的 POST | `openai_gateway_forward.go`、`openai_gateway_response_handling.go`、`openai_upstream_connection_reset.go` |
| 网关准入与搜索凭据 | 重复字段检查按原拼写比较用户自定义 `metadata` 键。Antigravity 在绑定 Claude 元数据时仍按大小写折叠规则比较 `user_id`。搜索模拟的 Exa 供应商只跟随同源重定向 | `requestmodel/conflict.go`、`websearch/exa.go` |
| 异步图片与独立工具准入审查 | 异步图片生成、编辑及独立工具没有选号后的补做审查，在受理时完成原有内容审查。其他路径启用账号豁免时仍按上游规则在选定账号后复查 | `security_audit_helper.go` |
| DeepSeek 强制工具调用 | 客户端强制 `tool_choice`（`required` 或指定函数）时对该请求关闭思考，避免上游以“思考模式不支持该 tool_choice”拒绝；其余请求不变 | `deepseek_forced_tool_choice.go` |
| DeepSeek Chat 工具消息配对 | 直连 DeepSeek 的原生 Chat（含自定义模型别名）参与配对。经 OpenCode Go/Zen 转发时，按映射后的 DeepSeek 模型判定。复用 ID 时，候选结果只取本次调用到下次复用之间的消息。先保护结果已经占满相邻位置的并行调用块。其余调用优先在相邻结果中选，缺少相邻结果才使用错位候选。同一优先级中优先选内容未在同 ID 的早先候选中出现的首条，早先落选的候选也参与比较。内容全部重复时保留该优先级的首条。完整相邻的调用块保留原顺序和字节，其他调用块按 `tool_calls` 顺序修复，丢弃孤立或多余结果，缺失结果补空字符串。同一条 assistant 消息的调用 ID 为空或重复时，整段历史跳过配对修复。托管联网保留输入消息的原始 JSON 并追加续轮消息。原生 Chat 托管联网在工具配对、推理占位等出站改写完成后按既有上限校验。最终请求体符合上限时保留结构空白，超限才压缩 JSON 结构空白，仍超限则拒绝发送。托管 Chat 转换到其他协议时仍在转换前校验组装后的请求体。原生 Chat 在相同上游范围内且最终 thinking 未关闭时补缺失的 `reasoning_content`。Responses 形状请求沿用原有转换 | `deepseek_chat_tool_pairing.go` |
| 同步图片结果确认 | API Key 图片生成与编辑在成功状态码下仍检查实际结果：错误包体、仅受理、空结果和畸形输出不进入计费，不自动换号或重放；非流式心跳提交响应头前声明禁止自动重试。正常无 Token 用量的图片仍按实际输出结算，流式中断前已完成图片沿用原有计费 | `sources_openai_image_result.go`、服务与处理器的 `openai_images.go` |
| 媒体引擎持久图片任务 | 专用分组的异步图片任务：冻结价格快照、唯一执行者、提交结果未知不重发、结算与释放互斥 | `extensions/sources-media-engine`、`sources_media_engine*.go`、`sources_image_ledger.go`；[媒体引擎实施](docs/sources/MEDIA-ENGINE.md) |
| 图片任务自动收尾 | 可选的恢复策略：有上游任务号只查询；超期且无成功证据时按原冻结释放客户余额，供应结果仍标为未知；不重新生成 | 媒体引擎恢复器、`features/sources/ImageTaskReview.vue` |
| USDT 支付保护与支付方式名称 | 原生 BEpusdt provider、主动查单、唯一付款凭证、旧订单配置版本、迟到与重复回调、跨实例读取配置。充值页使用简短的单行支付名称。金额输入在支付方式之前；支付宝与微信同排，USDT 网络在其下宽屏每行四个、窄屏每行两个，左右边界对齐，其他方式继续可见，窄屏自适应。后台可选择已有协议支持的 Ethereum（USDT-ERC20），收款地址仍由实例配置提供。Arbitrum、BSC、TRON 与 Ethereum 使用随构建打包的币安网络图标，兼容既有方式别名。手续费复用原版名称下方的小字展示，读取有效充值费率，当前服务端报价优先；零费率不显示。管理员可按实例编辑所支持的支付方式名称（Stripe 使用一个汇总名称，易支付自定义方式沿用原有名称字段）；多个可用实例配置同一种方式时，按实例排序选取首个非空名称，同序按实例 ID；未配置时沿用易支付自定义名称或默认名称。编辑名称不改变方式编码、支付路由或订单。后台订单可筛选全部 USDT 或指定网络，兼容历史网络编码，停用支付实例后仍可查询历史订单；筛选与分页总数由服务端统一计算 | 原支付服务与 provider、`sources_payment_method_names.go`、支付方式选择器与实例管理；[支付实施](docs/sources/PAYMENT-IMPLEMENTATION.md) |
| 按支付方式配置充值政策 | 按可见支付方式覆盖手续费、赠送或折扣及活动文案；默认继承旧配置。服务端统一报价、指纹确认和订单冻结明细，后台并发编辑使用版本比较；保持原余额、优惠及退款语义。EasyPay V1/V2 主动查单核验原商户、订单、方式和金额；V2 以实例配置显式启用 RSA 请求签名和平台成功响应、通知验签，检查时间戳，失败不降级；非成功响应只输出预设诊断，不能作为付款或未建单证据；可显式选择签名页面跳转，二维码和弹窗模式保持原路径，不自动切换或重建订单；既有实例默认 V1，V2 暂不开放退款。历史订单复用原绑定与唯一付款凭证；渠道启用、建单与查单共用 HTTPS 校验（本机测试除外）、拒绝歧义响应，无绑定原生旧单不补款，USDT 交易哈希规范化后去重 | `sources_payment_method_policy*`、`sources_payment_quote*`、`sources_payment_verification_binding.go`；前端 `features/sources/payment-policy`；[充值政策](docs/sources/PAYMENT-METHOD-POLICY.md) |
| 工作台 / Canvas 授权 | 内嵌会话恢复；为用户发放普通、可见、可撤销的 Key；原生“使用密钥”与“导入到 CCS”保留；登记的原生 Gemini 分组可用于工作台；管理员可在页面内在线登记原生分组；用户可用自己的 Key 建立自定义连接，选择管理员允许的本站 API 子域名；路径由系统推导，Antigravity 固定走主站，兼容旧连接。密钥换到平台不兼容的分组后，工作台和画布提示重新保存并提供设置入口 | 前端挂接、Portal；[Portal 说明](extensions/sources-portal/README.md) |
| Portal 启动校验 | 正常启动与只读检查共用配置校验，在打开状态前校验监听地址、配置文件类型和状态目录。正常启动绑定监听地址后才创建缺失的目录或执行启动恢复。只读检查要求状态目录已存在。只读检查对监听地址只验证格式。比较源时按协议、主机和端口比较，规范化 ASCII 大小写、标准默认端口和等价 IPv6 写法。工作台与画布必须使用独立的 HTTPS 源，可使用符合格式的私网与回环地址。登记文件须是可读普通文件，接受 `[]`，拒绝 `null` | `extensions/sources-portal/cmd/portal`；[Portal 说明](extensions/sources-portal/README.md) |
| 智商检测计划 | Portal 内的定时模型检测：管理员写、用户只读，可见性、排序、删除；兼容不限期、不限总额的 Key；Key 失效时可暂停计划 | `extensions/sources-portal` |
| serving / 唯一后台 | 进程分为接流（serving）和后台（background）两种角色，后台唯一性由文件锁保证；正常排空；`-migrate-only` 迁移入口；管理 MCP 与 OAuth 回调归后台；后台退出时等待在途 OAuth 刷新保存。管理入口复用 OpenAI OAuth 刷新锁及条件写入。受限 OpenAI 入口在 PostgreSQL 会话上先等待范围锁，再在独立时限内提交凭据条件写入。HTTP 取消和锁等待不会用掉保存时限；后台交接期间旧后台只读排空，停后台服务时仍应答管理读请求（写、MCP、WebSocket 升级返回 503），最后才关闭监听；探测类任务快速取消且不记假失败；启动致命错误直接写 stderr；发布用一次性命令 `-list-pending-migrations`、`-check-startup`、`-export-web-assets` | `internal/processrole`、`cmd/server/sources_*.go`；[发布与部署](docs/sources/DEPLOY.md) |
| Main 单实例接流 | 每槽只保留 serving 与唯一 background；发布、回滚和路由同步统一生成唯一 serving，无 Nginx backup。旧状态显式迁移至精确身份清单，迁移不改变容器；遗留容器默认仅排空停止，验收后另行显式删除。继续支持 A/B 版本回滚；应用请求超时与重试规则不变。 | [`deploy.py`](deploy/sources/deploy.py)、[`legacy_standby.py`](deploy/sources/legacy_standby.py)；[部署工具](deploy/sources/README.md) |
| Portal 退出交接 | 关闭时取消只读余额查询，包括同步刷新；退出取消不写假失败，余额记录、检查计划和告警状态保持原样；日志显示在途 HTTP 请求、后台等待、检测当前轮次与排空耗时；已接受的写入和已开始的检测提交或轮询保存完成后才释放状态目录文件锁，不强杀、不重放结果未知的付费请求 | `extensions/sources-portal/cmd/portal/lifecycle.go`、Portal Service；[Portal 说明](extensions/sources-portal/README.md) |
| 日志保留归属 | 外部日志保留归属开关（默认关闭）；开启后拒绝原生用量清理；管理员统计在明细删除后仍保留汇总 | `external_log_cleanup.go`、retention 统计；开关只表示归属，不会触发删除 |
| 备份时限与磁盘 | 备份总时限两小时，租约与截止时间隔离；完整 gzip 只生成一次，各分片按偏移直接从该文件上传，不再另存分片临时文件，避免两倍磁盘占用。发版和手动回滚的预检默认避开正在创建的定时备份，交接定期查询状态，失败后在当前等待期限内退避重试。已开始的创建沿用原执行期限，成功完成后保存记录。S3 连通性测试在 Endpoint 和 Access Key ID 匹配时可复用密钥。显式配置 Endpoint 时可以改变签名 Region，省略 Endpoint 时要求 Region 匹配。保持路径式寻址时可以换桶，其他情况要求桶名一致。根地址或路径式 Endpoint 允许增减一个等价的尾斜杠 | 原备份服务、[发布与部署](docs/sources/DEPLOY.md) |
| 依赖安全与协议兼容 | 已登记的安全依赖升级（含 DOMPurify 的直接和传递依赖）、图片解码修复和上游兼容修复 | 核心清单中的 `dependency_security`、`image_decoder_security`、`upstream_compatibility` 标签 |
| 切流前暂停 | Main 发布可在新 serving 就绪后暂停，旧版本继续承接正式流量和后台任务。维护者可查看暂停时长、候选就绪状态和预览新实例，复检健康后继续发布，或放弃并移除候选实例。状态和监测可识别发布进程异常退出后遗留的步骤 | [部署工具](deploy/sources/README.md)、[暂停发布](docs/sources/DEPLOY.md#暂停发布) |

## 已撤销的能力

- 自定义 OpenAI 会话粘性与 provenance 增强已整体撤销，恢复原版调度、粘性会话与历史恢复路径。不再恢复。
- 旧私有导入向导、订阅升级、邀请注册、站内签到奖励、私有调度与媒体包装没有迁入；相关历史数据保留。

## 不在本仓库的内容

工作台/Canvas 客户端、福利系统、支付商户服务、QQ 机器人等是独立项目。本仓库只包含与它们对接的适配代码，不能视为它们的完整实现。

## 如何更新本表

1. 改能力时更新对应行和单项文档；新增、改变、撤销分别写明，未验证的部分写清楚。
2. 上游同步先固定新基线，对比全部路径；每项核心差异要有结论：保留、移植、被原版替代或明确退出。更新机器清单必须经过源码审查。
3. 运行 `python3 scripts/sources_extensions/core_parity.py` 核对核心范围和哈希。
4. 对受影响功能做回归测试。计费、支付、身份和持久任务不能只测页面；差异清单不能代替测试。
5. 规则见 [AGENTS.md](AGENTS.md)，开发方式见 [DEV_GUIDE.md](DEV_GUIDE.md)，文档索引见 [docs/sources/README.md](docs/sources/README.md)。
