# 更新日志

条目用中文，按「新增功能 / 优化改进 / Bug 修复 / 破坏性变更」归类，写用户能感知的变化，格式与原版 sub2api 的发布说明一致。

## Main 与 Portal 0.2.159 — 2027-01-01

图片工作台增加聚合生图分组，并修复异步任务偶发的计费检查失败。

### 新增功能

- 在图片工作台选择已开放的聚合生图分组，查看各模型的单次预留上限，使用已有个人密钥或明确创建密钥。

### Bug 修复

- 原生异步生图在提交页面离开后仍能正常完成计费检查和生成。
- 持久生图任务遇到明确未受理的临时错误时，按账号的池模式配置重试。结果不明的请求仍只查询原任务，避免重复生成和扣费。

## Main 0.2.158 — 2027-01-01

本版改进了单个 API Key 的用量查询，并修正流式响应、用量写入和图片任务的状态反馈。

### 优化改进

- 同一用户同时查询同一 API Key 的用量时，可共享一次摘要读取。累计仍覆盖该密钥的全部在库明细，今日用量和近五分钟速率与累计值来自同一份数据快照。

### Bug 修复

- 使用 Responses 接口接收由 Chat 转换的流式回复时，连接提前结束或流内报错不会再误报完成。已确认的用量仍会保留，已受理的请求不会自动重发。
- 并发写入同一密钥下的同一条用量记录时，核对已有记录的行号和时间。暂时无法确认时返回明确错误，避免把缺失的回执当成写入成功。
- 开启图片任务自动收尾后，仍在自动确认的任务会返回恢复状态和预计处理时限，客户端可以继续查询。需要人工核验的任务仍保留原提示。

## Main 0.2.157 — 2026-12-31

### 新增功能

- 个人和管理员可按完整请求 ID 定位已结算记录，查看命中依据。能够确认归属时，还可通过响应 ID 或消息 ID 查找。历史覆盖受记录留存和证据范围限制。
- 实时用量展示等待、输出和结算进度。连接诊断可直接跳转到对应使用记录。检测到实时数据缺失或覆盖不完整时显示提示。

### 优化改进

- 使用记录按页读取展示字段和关联名称，优化精确查询和同一身份下重叠的模型筛选。保留明细、统计及完整导出，修正导出条件和窄屏查询提示。
- 优化流式转发和透传，在同一次上游尝试内复用已核验的相同标识。保留冲突、失败和中断判断，完善托管搜索的用量凭证。
- 管理端按身份隔离实时读取，避免旧式管理密钥继承其他查询的等待时间。

## Main 0.2.156 — 2026-12-31

### 优化改进

- 管理员可在探针记录中查看独立的用量明细，缺少可靠计量时保留原判题结果。账号编辑页可以根据已有响应提示可用的请求标识头，保存后才会更新配置。
- 按账号配置保存计价时使用的请求标识，遇到重复头或敏感值时省略。新增按结束日期汇总用量并提示统计缺口的只读核对命令。
- 工具用量恢复改用有序分页，减少队列扫描，保留待核隔离和退避规则。

### 问题修复

- 日志检索与手工清理统一按照输入文字匹配，外部接管日志清理后阻止重复执行。

## Main 0.2.155 — 2026-12-31

### 优化改进

- 工具用量恢复时，会将归属冲突或凭证不足的记录单独保留待核。即使收到迟到回执，也须经授权复核后才能继续处理同一版记录。
- 遇到临时存储故障或锁等待超时，失败记录按间隔退避，其他正常记录继续处理。只复核已有计量，不重复调用外部工具。

## Main 0.2.154 — 2026-12-31

### 优化改进

- 恢复顶栏「模型广场」入口。桌面端在文档左侧显示名称，窄屏保留图标，入口继续遵循站点开关和访问权限。
- 管理端在独立网页抓取失败时显示已确认的上游 HTTP 404，便于区分本地拒绝和上游返回的错误。

### Bug 修复

- 修复工具用量恢复时异常记录阻塞后续正常记录的问题。到期空占位和已有计量的记录分别处理。
- 接流和后台先支持识别已有的待核决定，提交前再次核验。兼容阶段暂不创建新的隔离记录，恢复期间不重复发送模型或工具请求。

## Main 与 Portal 0.2.153 — 2026-12-31

### 新增功能

- 模型广场按已开放规格展示聚合模型的参考单价、本站额度换算和单次最高预留。展开明细可查看不同分辨率、音轨和参考素材的计价方式。导出文件同步保留分档报价。
- 支持目录明确提供的智能时长、多模态参考和跟随参考画幅。聚合请求可按上游声明处理参考素材，未声明数量上限时不另设固定数量限制。

### 优化改进

- 对可核算的视频请求，按本次规格计算预留。无法确认档位时沿用已核价上限，最终仍按实际回执和提交时的有效倍率结算。

## Main 0.2.152 — 2026-12-31

### Bug 修复

- 修复聚合图片生成成功后，因回执缺少尺寸而无法写入使用记录的问题。缺少实测尺寸时沿用默认档并注明来源，费用仍按原回执结算。
- 修复图片查账时未识别完成标记的问题。管理员可按原任务核对费用，无需重新生成。状态冲突的回执继续待核验。

## Main 与 Portal 0.2.151 — 2026-12-31

### 新增功能

- 密钥管理的「其他」分类支持聚合分组。个人单组密钥可使用已上架的图像、视频、语音合成与转写、决策、向量和重排模型。通用文本默认关闭。
- 模型广场展示分组可用的模型和单次预留上限。主站按任务提交时的有效倍率和实际费用统一结算，可在使用记录中查看。
- 无限画布可在同一分组选择图片、视频和语音合成模型。视频任务支持刷新后继续查询，成片由浏览器本地保存。

### 优化改进

- 管理员可以按能力核价、启停模型和核验未决任务。费用待核实时保留预留，避免重复提交和扣费。

## Main 0.2.150 — 2026-12-30

### Bug 修复

- 修复模型探针收到网关状态提示后提前报错的问题。探针会继续等待正式回答，状态提示不计入首字延迟或判分。

## Main 0.2.149 — 2026-12-30

### Bug 修复

- 定时模型探针确认请求未发出时，本轮不重试，计划在下次到期时继续。可能已发送的中断仍需核对，已有暂停记录保持不变。
- 探针历史明确区分未发送和传输中断，不足一毫秒的总耗时显示为小于一毫秒。

## Main 与 Portal 0.2.148 — 2026-12-29

图片生成和编辑支持按画质和请求尺寸设置每张单价。模型广场会显示已配置的条件价。

### 优化改进

- 主站保留已结算用量的计价依据，便于核查使用记录。
- 管理员可以在上游钱包查看业务密钥范围的分日消费和核对状态。
- 管理员可按身份显示独立管理台入口，普通用户的菜单保持不变。

### Bug 修复

- 图片画质与文本思考等级分别计价。大图与画质同时命中时只采用大图价格，已有价卡未配置新条件时保持原价。

## Main 0.2.147 — 2026-12-29

### 优化改进

- 提高上游计费倍率定时探测的并行度，缩短账号较多时的排队等待。已有探测间隔和手动批量操作上限保持不变。

## Main 与 Portal 0.2.146 — 2026-12-29

### 新增功能

- 图片工作台和无限画布提供分组与密钥选择引导。优先复用已有密钥，新建操作需要明确确认。
- 画布支持同时选择生图、视频和文本分组。节点独立选择模型与分组，支持在新标签页进入画布。
- 管理员可独立配置创作分组推荐、排序、展示说明和画布文本分组范围。

### 优化改进

- 刷新列表保留可用选择。工作台和画布的新交互需要配套版本的客户端。

## Main 0.2.145 — 2026-12-29

USDT 充值现在可以在下单前查看预计支付数量，管理员可以自定义转账提示。

### 新增功能

- 支持公开参考汇率的 USDT 网络会在充值明细中展示汇率、获取时间、来源链接及预计支付数量。预估按折扣和手续费后的应付金额换算，实际转账数量以收银台为准。
- 系统设置的支付页可编辑并预览 USDT 转账提示。用 `{minutes}` 自动填入订单有效期，清空后恢复默认提示。

## Main 0.2.144 — 2026-12-28

### 修复

- 修复无状态 Responses 在原生透传模式下因携带 `previous_response_id`、`conversation` 或 `store: true` 而返回 400 的问题。单平台分组须全部可调度账号启用该模式。服务端不保存或读取对话，多轮请求请在 `input` 中传入所需历史。

## Main 0.2.143 — 2026-12-28

### 修复

- 修复个人余额请求在未决记录较多时重复扫描历史、导致计费校验超时的问题。转入及退款仍核验全部在途记录。
- 修复并发余额检查将同一次数据库读取失败重复计入熔断器、影响其他用户的问题。

## Main 0.2.142 — 2026-12-28

### 优化改进

- API 密钥分组选择器恢复小写 `x` 和自然数字间距。调价提示保留原有配色，放大箭头和差额文字，悬停或轻触即可查看调整前后的倍率与时间。

## Main 0.2.141 — 2026-12-28

### 优化改进

- 缩短 Responses 转 Chat 的推理缓存保留时间，降低长会话持续占用内存的风险。仅保留推理条目标识的客户端超过 12 小时后续聊时，较早的推理内容可能已过期。

## Main 0.2.140 — 2026-12-27

### 新增功能

- DeepSeek 独立搜索接口支持以文搜图、通过图片链接或 Base64 以图搜图，以及加上辅助文字或指定图片区域搜索。图片沿用现有搜索价格，返回多张图片只计一次，空结果不收费。

### 优化改进

- 独立搜索的搜索词与原始问题上限提高至 10000 个字符，支持显式指定文本搜索。对话工具和其他接口的参数保持不变。

## Main 0.2.139 — 2026-12-26

账号管理页可以切换指标统计周期，排查近期波动时无需反复读取全天数据。

### 新增功能

- 在分组筛选后选择近 1、3、6、12 或 24 小时，默认近 6 小时。浏览器按管理员记住上次选择，短时错误率仍看最近 5 分钟。

### 优化改进

- 数据量大的账号单独查询，减少慢查询对其他账号的影响。失败时可以只重试该行，沿用旧数据时会显示采样时间。

## Main 0.2.138 — 2026-12-26

模型探针能在收到客户端心跳后继续读取完整回答。

### Bug 修复

- 修复部分账号在手动或定时检测时，因 Responses 流中的纯心跳事件被误报为「收到未支持的流事件」的问题。心跳不计入回答，首字延迟按首个可见文字的到达时间计算。

## Main 0.2.137 — 2026-12-26

启用联网工具后，长回答和多轮检索可以持续输出。

### Bug 修复

- 修复仅声明搜索或抓取工具时，长篇推理和正文因累计流量达到固定阈值而提前中断的问题。
- 修复托管工具流中途失败时错误信息被统一覆盖的问题。Responses 客户端可收到与原回答标识一致的失败终态，已确认的用量按原规则保留。

## Main 0.2.136 — 2026-12-26

### Bug 修复

- 修复账号管理中的模型探针误拒同一条回答的多个文本块。探针会逐块核对完整回答，保留块间空白，并记录首个可见文本的延迟。

## Main 与 Portal 0.2.135 — 2026-12-26

工具价格支持按分组设置，模型广场可直接查看适用单价和调用方式。

### 新增功能

- 管理员可为搜索、网页抓取、文档识别、语音识别和语音合成设置基准价。个人专属倍率优先于分组倍率，已有固定价仅在主动转换并保存后切换。

### 优化改进

- 主站与首页的模型广场分开说明调用方式和计费规则。点开「工具 ID」旁的问号可查看填写提示，下载的价目说明同步更新。
- 用量明细展示按倍率计费的工具实付和适用倍率。请求开始时确认的报价在多轮对话和结算恢复时保持不变。

### Bug 修复

- 独立网页抓取返回 HTTP 404 时停止重试和换号，失败的抓取不收费。对话中明确抓取失败后，同一请求不会重复抓取该地址，仍可搜索或抓取其他地址。

## Main 与 Portal 0.2.134 — 2026-12-25

「智商在线」支持按分组选择检测模型，方便对照同一分组中不同模型的历史表现。

### 新增功能

- 管理员可为每个分组选择 `gpt-6.3-astra` 或 `gpt-6-astra`。新建计划默认选择 `gpt-6.3-astra`，已有计划保留原模型。
- 可按模型筛选历史记录。糖果测试通过率按模型分别统计，绘图结果会标明评估是否仅供参考。

### 优化改进

- 切换模型时保留检测间隔、启用状态、限额和历史记录。已排队的检测继续使用原模型，后续手动和自动检测使用新选择。
- 限额变更需要核对时，页面显示检测已暂停。核对后由所属管理员单独恢复。若主站确认原密钥已删除，计划保持停用，待在途任务处理完毕后可归档。

## Main 0.2.133 — 2026-12-25

本次更新加入团队协作和账号运营功能，方便按请求查用量，也让账号切组更快。

### 新增功能

- 团队可邀请成员、分配角色和周期额度，使用团队密钥与共享钱包，并单独查看和导出团队用量。
- 用户和管理员可按完整请求 ID 或前缀查找用量，管理员还可从诊断详情直达关联记录。
- 管理员可登记站点与资产、配置账号通知、设置分组自动化策略并巡检凭证健康。自动操作默认关闭，原有余额入口保留。

### 优化改进

- 同步上游 v0.2.32，更新模型预设和别名价格匹配，账号连接测试会检查实际文本和最终状态。
- 切换分组后先显示账号列表，探针摘要与运行指标分别加载、独立重试。隐藏指标列后不再查询指标。
- 账号通知页切换页签时保留滚动位置，搜索分组和题库时选择面板高度更稳定。

### Bug 修复

- 修复保存通行密钥（Passkey）设置时可能覆盖其他登录策略的问题。若设置已保存但刷新失败，页面只重新读取。

## Main 0.2.132 — 2026-12-25

### Bug 修复

- 修复模型探针遇到特定静音排队占位时误报异常的问题。只有后续文本回答完整、标识一致时才会判题，排队占位不计作首字输出。

## Main 0.2.131 — 2026-12-25

### Bug 修复

- 模型探针的本地超时和 HTTP 408、504 可与答错一起累计连续失败，达到条件时触发自动隔离。超时单独标记，不重试，已启用的定时检测继续按计划执行。
- 账号限流、过载或临时冷却时，定时探针延后至最晚的限制截止时间再检查，不额外等待一个检测间隔，也不补跑错过的轮次。

## Main 0.2.130 — 2026-12-24

### Bug 修复

- 修复模型探针在独立空白消息结束时提前判定回答结束的问题。占位消息与后续回答可明确区分且最终结果一致时，可正常判分。
- 管理员单个或批量关闭账号调度时同步停用定时探针。重新开启调度后仍需手动启用计划，已有设置和检测记录保留。

## Main 0.2.129 — 2026-12-24

### 新增功能

- 管理员可按分组多选、勾选账号或全部 OpenAI 账号批量维护模型探针，支持单独调整检测间隔、启停和自动隔离。跨组账号自动去重，应用前可预览范围与预计用量。
- 可按分组分别排除探针或隐藏账号指标。保留已有计划及待核对入口，不会自动停止检测或改变调度。

### 优化改进

- 账号速度按成功文本流的总输出与总耗时计算，包含首字等待。改善指标加载与数据时效提示。
- 精简探针操作的重复确认。混选其他平台账号时不再显示批量设置探针入口。

### Bug 修复

- 修复额外计时事件、空音频结束标记、空白占位行及答案首尾不可见字符导致的探针误判。
- 明确的上游报错和无法判分的格式异常显示具体原因，不计答错，不再暂停检测。提交后超时或断流未收到可信结果时仍暂停待核对，不自动重发。历史待核对记录保留。

## Main 0.2.128 — 2026-12-24

管理员可在账号列表查看实际运行指标，按需启用模型探针，识别连续答错的账号并保留分组可用线路。

### 新增功能

- OpenAI 账号新增平均输出速度、缓存占比、近 5 分钟与 24 小时错误率、疑似集中输出等指标。点击名称下的最近检测结果，可查看题目、实测回答和耗时。
- 支持自建题库、手动检测和定时计划。多选题库时轮换题库、库内随机抽题，每次只发一道题，标准答案由本站比对。检测计划默认关闭。
- 可选自动隔离：连续答错两次后仅作组内保底，连续答对三次后恢复优先调度。请求异常不算答错，结果不明时暂停待核对，不自动重发。

### 优化改进

- 系统设置支持配置模型探针默认值。批量设置可先预览再一次确认，大批量自动拆分，中断后可单独核对剩余账号；已有计划只调整间隔，保留模型、题库与启停状态。

### Bug 修复

- 修复 Claude Opus 5.6 和 Sonnet 5.6 账号连接测试因携带不支持的采样参数而失败的问题，不改变用户请求。

## Main 0.2.127 — 2026-12-23

创建密钥时更容易切换分组，选择前就能看到近期的倍率变化。

### 新增功能

- 新建分组在 24 小时内标记为 NEW。基础倍率调整后，48 小时内显示最近一次涨跌差额，悬停或轻触可查看调整前后的倍率和时间。只记录升级后的真实调价，专属倍率和订阅分组不展示基础调价。
- 新建或编辑 MiniMax API Key 账号时可开启「透传请求体」。默认关闭。开启后，同协议请求保留显式模型参数和输出上限；跨协议仍会转换，上游不支持的参数可能被拒绝。

### 优化改进

- 创建密钥时，「推荐 / 全部分组」切换移到厂商说明下方、分组选择前。创建、编辑、智能路由和快捷换组统一显示组名与倍率，长名称在窄屏下自动换行。
- 刷新密钥列表时同步更新个人倍率。键盘选择分组时，列表滚动不再让静止的鼠标改变回车目标。

### Bug 修复

- DeepSeek 搜索、抓取、OCR、ASR 和 TTS 工具采购单价可输入并回显最多十位小数，保留空值与零的区别，不改变用户售价和结算精度。

## Main 0.2.126 — 2026-12-23

### 修复

- 修复启用内容拒绝计费时，使用 `grok-video-1.5` 创建视频后可能查不到任务的问题。兼容别名沿用视频模型族和创建时的价格，按任务结果结算，不重复生成或扣费。
- 更新前端依赖 axios 和 es-toolkit，修复依赖安全检查发现的问题。

## Main 0.2.125 — 2026-12-22

### 修复

- 工具分组新建时默认不自动附加联网工具，管理员可单独开启；保留已有分组设置、密钥覆盖、显式工具调用和独立工具接口。
- 修复托管 Chat 首轮参数校验失败时，客户端可能收到通用网关错误的问题。流已开始时只返回一次对应的流内错误，保留后续轮次的已确认用量。
- 原生 Chat 请求在适用平台保留客户端提交的温度参数，由上游按原始值校验；不改变其他平台和跨协议桥接行为。
- 更新主站前端依赖的 HTML 解析器，修复依赖安全检查发现的问题。

## Main 0.2.124 — 2026-12-22

本版打通管理员使用记录与连接诊断，方便从请求标识追踪一次调用。

### 新增功能

- 管理员可在使用记录顶部粘贴完整请求、客户端或上游标识，跨日期精确查找用量；单笔命中时直接展开明细。
- 连接诊断可按账号名称、编号和实际分组筛选。分组下拉支持搜索，沿用后台排序。
- 请求详情优先展示已核验的用户、账号、分组、输入输出、缓存及费用，支持直接查看对应使用记录。

### 优化改进

- 诊断列表显示上游账号名称与分组标签。返回诊断页面时恢复查询条件、页码与已打开的详情。
- 对缺失、过期或有歧义的关联不推断归属。未更改普通用户页面、采集范围、计费或数据库结构。

## Main 与 Portal 0.2.123 — 2026-12-22

本版同步 Sub2API v0.2.31，改进慢请求排查、图片交付和报价同步。

### 新增功能

- 管理员可查看连接诊断的分段耗时、重试和结束状态。悬停或轻触颜色条可查看明细。支持优先保留慢首响应、按账号限时加采，并设置采样率、容量和保留时间。
- 账号能力验证增加音频、视频、工具回执和持续模式检查。发起多轮验证前提示最多调用轮数。
- 原生异步图片任务生成成功但转存异常时，可用原密钥核验并尝试恢复交付。只恢复可确认的已有结果，不重新生成或重复扣费。

### 优化改进

- 连接诊断区分完整计时、部分计时和仅用量记录。缺少网关样本时只展示可核实的数据。
- 余额查询可显式配置公网 IP 和端口。使用明文 HTTP 时会提示风险，建议优先使用 HTTPS。
- 同一来源分组可以使用不同的公开报价名称，并分别选择模型与别名。分组定价支持设置 8K 生图价格。

### Bug 修复

- 修复按 Token 计费且启用独立生图倍率时，文本和图片未分别应用对应倍率的问题。
- 修复公开目录下架模型后旧报价或别名仍可能显示的问题。读取失败与明确下架分开处理。
- 修复更新后部分静态资源可能无法读取的问题，保留旧页面所需的已有资源。

## Main 0.2.122 — 2026-12-21

### 新增功能

- 工单和发票管理支持查看申请人的用户名、用户 ID、注册邮箱、总充值和累计实际消费，可复制邮箱或直接打开对应的用户资料。
- 发票可标记为已交财务，支持先登记号码再交付原件。已交付的发票可填写原因后重新处理，保留交付历史，沿用原有扣费和已占用的订单额度。
- 发票原件支持逐份下载、全部下载和 ZIP 打包。管理员可另附最多三张 JPG 或 PNG 图片，每张不超过 25 MiB。图片不能代替 PDF、OFD 或 XML 原件。

### 优化改进

- 发票申请人可查看当前进度。重新处理后，旧版附件仅供管理员查阅，补充图片不会重复触发交付通知。
- 工单和发票列表支持按申请人资料查找。较大的发票图片在打开预览时加载，减少详情页初次打开时的流量。

## Main 0.2.121 — 2026-12-20

### 新增功能

- API 密钥可开启智能路由。支持跨平台多选余额分组、拖动和键盘排序。优先匹配原模型，仅在不可用时考虑明确配置的精确别名。已有会话优先复用健康分组，按实际使用的分组计费。
- 管理员可按总充值和累计实际消费排序。累计消费包含今天和全部可查历史，补算未汇总区间，避免明细与归档重复计入。
- 账号测试窗口新增手动能力验证入口。部分图片、音频和工具调用可单项验证，未测项目单独标明。

### 优化改进

- 模型广场、可用渠道、模型详情和客户端清单统一应用分组与渠道限制。首页价格区收到有效的空目录时显示空状态。
- 优化长请求等待首段内容时的流式保活。稳定跨轮次的提示缓存键，兼容入口的前缀缓存可按组启用。
- 优化持续模式的续期、等待和推理强度记录。保留兼容的 HTTP 会话绑定。

### Bug 修复

- 修复部分历史监控汇总缺失、窄屏账号弹窗控件溢出和支付撤单核验未决提示。
- 保护异步图片任务终态，避免重复执行或覆盖已完成结果。Chat 已收到计量证据后不自动重发。音频能力拒绝含义不明时不扩大重试。
- 修复无关连接的远端端口与监听端口相同时，旧实例排空可能被误判的问题。

## Main 0.2.120 — 2026-12-18

### 新增功能

- 「我的订单」新增余额流水，按日汇总余额消费，分列充值、赠送、返利转入、开票费及退回，支持查看关联记录。
- 「邀请返利」支持逐笔查询，也可从邀请记录查看特定被邀请人的返利明细。
- 管理员用户列表显示总充值与累计实际消费。点击用户名可直接查看该用户的使用记录。
- 管理员可从使用记录、运维错误详情或「运营中心 → 请求诊断 → 连接诊断」查看已有用量、错误事件和抽样计时。详细采样覆盖 HTTP Responses，包含零输出信号，缺失阶段标记为未采集。

### 优化改进

- 管理员侧栏保留核心管理，按运营中心、商业与计费、安全与生态、我的账户组织其余入口。
- 修复订单记录切换时的滚动回弹和窄屏工具栏跳动。调整金额展示精度，计费规则不变。

## Main 0.2.119 — 2026-12-18

开票前可以查看本次申请的最低金额，合并多笔订单也能达到门槛。

### 新增功能

- 管理员可在「开票设置 → 开票规则」调整或关闭最低开票金额，原有费率不变。
- 按本次申请合计判断，达到下限即可提交。金额不足时会显示差额，可继续合并订单。已提交的申请不受影响。

### 兼容性与体验

- 同步原版 v0.2.30，改善非流式断连结算、调度兼容性、拒答事件转换和用量筛选，修正支付结果页标题。
- 保留本站请求档位和计费约束。视频读取桥接默认关闭。
- 常规部署检查在 Linux 运行，原生容器测试按改动范围触发。

## Main 0.2.118 — 2026-12-18

开票时可以自填本次金额，未使用的额度保留到下次。

### 新增功能

- 支持合并多笔订单和分次开票。提交前可以展开关联订单，核对每笔分配金额和申请后剩余额度。赠送部分不计入可开票本金。
- 发票管理新增「订单额度」，支持按订单号或用户邮箱查询每笔实收、已开、待审与剩余金额。
- 同一开票项目支持多档费率。管理员可以复制规则增加选项，也可设置单档普票是否展示票面税率。

### 优化改进

- 推荐普票排在首位。开票预览同步展示本次费用和扣后余额，驳回仅释放本次占用并退回对应费用。
- 开票设置切换页签时保留草稿和滚动位置，展开关联订单时保持表单宽度稳定。

## Main 0.2.117 — 2026-12-17

### Bug 修复

- 修复普通 Responses 流可能因上游响应标识缺失或冲突而被网关替换为失败事件的问题。额外的结束标识校验和修复仅用于 GPT-6.3 Astra 持续模式。
- 按实际转发模型及每轮生效的推理配置判断，切回普通档位后立即恢复常规转发。普通流保留原有完成事件，冲突的标识不用于本地续接。

### 更新提示

- 本次仅更新主站，无新增数据库迁移，无需修改客户端参数。

## Main 0.2.116 — 2026-12-17

### 新增功能

- 发票和工单可分别开启、暂停受理或关闭用户入口。暂停期间，用户仍可查看已有开票记录、下载原件和继续工单对话。
- 开票管理支持配置主体类型、项目、票种、税率和独立扣费率，提供费用试算。用户可在预览中切换和编辑常用抬头，接收邮箱可选。
- 开票按核验的实收本金计算，赠送部分不计入。开票费单独列示，用户确认后才从余额扣除，驳回原额退回。余额明细可查看对应扣退记录。

### 优化改进

- 精简模型、分组和端点分布表。个人使用记录直接显示名称，管理端使用记录保留明细展开操作。
- 对已收费的待审申请提供账号删除保护。缺少退费回执时提示核对，避免误报退款成功。

### Bug 修复

- 修复无响应标识的无状态流在工具名称还原、命名空间转换或并行调用乱序时可能误报失败的问题。
- 流结束校验能区分网关校验失败和上游实际响应状态。继续拦截真实内容冲突，保留已有计量及多轮续接规则。

### 更新提示

- 本版仅发布主站。保留现有开票记录和支持入口，未配置规则时沿用普通发票流程，不收开票费。
- 启用收费前需核对实际交易及收费条件。若需回退，先暂停相关写入并核对待处理申请与扣退记录。

## Main 0.2.115 — 2026-12-17

### 新增功能

- 工单可选填联系方式，并按问题分类补充时间、模型或订单信息。新建和公开回复支持选择、粘贴和拖放图片，管理员内部备注与公开对话分开。
- 工单与渠道状态页共用厂商官方状态看板。管理员可配置链接、同步方式、排序和可见性，同一平台支持多个独立入口。

### 优化改进

- 工单主题和分类分行展示，长描述支持展开全文。上传失败保留草稿，重试相同带图提交会复用原提交标识。
- 状态页编辑与确认弹窗使用统一过渡，支持键盘和减少动态效果。

### 更新提示

- 本版仅发布主站。新增工单扩展字段、附件和提交回执表，兼容历史工单。
- 工单图片复用私有对象存储，未配置时仍支持文字工单。厂商状态页需要管理员配置并启用，本站渠道监控独立运行。

## Main / Portal 0.2.114 — 2026-12-16

### 新增功能

- 工单支持认领、公开回复、内部备注、已读和重开。管理员可设置每人每天的新建上限。
- 通知分为站点公告和站内消息。管理员可查看待处理工单和开票申请，用户可跟进回复和发票进度。
- 发票中心支持复用抬头、合并申请和下载本人发票原件。管理员线下开具后，可登记发票号码并上传 PDF、OFD 或 XML 文件。
- 管理员加余额时可同时标明赠送部分。开票额度按已核实的实收计算，赠送不计入。已申请或已开票的在线订单受退款互斥保护。
- 站长推荐可单独关闭，原有分组和标签配置会保留。

### 优化改进

- 主站与 Portal 共用主题和组件，保留现有首页和熟悉的侧栏图标。控制台切页时保留侧栏与顶栏，按需加载语言资源和设置页签。
- 个人仪表盘概览和活动日历复用历史统计，回访时先展示已有结果。加载失败的区块可单独重试。
- 优化渠道监控的卡片间距、窄屏表单、弹窗过渡和列表选择，减少切换时的页面跳动。
- 企业抬头直接展示全部资料，注册地址可换行，保存抬头时邮箱选填。

### 更新提示

- 本版只新增表和索引。个人用量历史由后台分批汇总，未覆盖时段仍读取明细。回退前需核对在途开票申请和退款。
- 发票原件和归档使用已有私有对象存储的独立前缀。启用前请核对存储配置。本版未接入自动开票、邮件投递或红冲。

## Main 0.2.113 — 2026-12-16

本次更新改善原生 HTTP Responses 流式接口对较大前导事件的支持，并让客户端能识别响应超限。

### 优化改进

- 普通流在首次有效输出前可接收 15 MiB 的单行数据，累计暂存上限提高至 16 MiB。此后单行和单个事件最多 128 MiB，已有更小限制继续生效。请求体、透传和 WebSocket 的大小规则不变。

### Bug 修复

- 响应超限时停止自动重发，保留已确认的用量。客户端可通过 `response_too_large` 识别原因，已开始的流使用 `response.failed` 结束。

## Main 0.2.112 — 2026-12-15

### Bug 修复

- 修复普通 SDK 使用 Responses 流式接口时，已经收到完整回答却在结束时提示 `Upstream response ID missing or inconsistent` 的问题。HTTP 和 WebSocket 都会核对本轮已交付的文本或工具调用、完成状态和用量。
- 当上游整轮未提供响应 ID 时，明确关闭存储的无状态请求可在核验通过后正常结束。普通 SDK 省略存储选项时，终态必须明确关闭存储。此时响应 ID 为空字符串，下一轮请携带完整历史。需要存储或绑定会话、ID 冲突及输出无法核验的请求仍会报告错误。

## Main 0.2.111 — 2026-12-15

本次更新修复 Codex 在命令执行后中断的问题，并保留 GPT-6.3 Astra 持续模式的原始请求参数。

### Bug 修复

- 修复上游整轮未提供响应 ID 时，Codex 可能在命令执行后提示 `failed to parse ResponseCompleted: missing field id` 的问题。对于明确关闭存储的 Codex 请求，网关核对已完成的文本、函数或自定义工具调用后，允许客户端携带完整历史继续，下一轮输入可能增加。
- 修复响应 ID 冲突或输出不完整时，Codex 可能重复提交同一轮的问题。网关明确报告无法确认的结果，不代替客户端重放。
- 修复 WebSocket 转 HTTP 时，Codex 的空输入连接预热可能触发额外生成请求和重连的问题。
- 修复 GPT-6.3 Astra 持续模式下自动替换 `disabled`、添加时钟工具导致的兼容问题。保留分组限制，只有明确收到执行前拒绝并能安全改派时才尝试同组兼容账号，否则提示当前线路不支持。

## Main 0.2.110 — 2026-12-14

本次更新修复 Codex 流式响应结束时的断连问题，适配 GPT-6.3 Astra 持续模式，并改进音视频、时钟和缓存请求的账号选择。

### 优化改进

- 原生 Responses 遇到明确的执行前能力拒绝时，可将无绑定的首轮请求转给同组兼容账号。HTTP 网关分别记住账号对视频读取工具、视频引用、音频输入、普通时钟、缓存选项和显式断点的限制，5 分钟后重新判断。视频不可用时，仍能使用音频和普通文本。
- 支持在兼容的接口间传递 WAV、MP3 音频，原生 Responses 保留 PCM 的采样率。换号时保留所需工具和显式缓存设置。

### Bug 修复

- 修复 HTTP 流式响应和 WebSocket 在结束事件缺少 `response.id` 时出现的 `missing field id` 报错。只用本轮已确认的响应 ID 补齐。无法确认或存在冲突时，明确返回失败，避免后续对话接错上下文。
- 修复 GPT-6.3 Astra 持续模式在部分接口触发的 `invalid requested reasoning effort`。API Key 请求将 `disabled` 转为持续推理参数并补齐时钟工具，Codex OAuth 保留原协议。遵守分组的思考强度限制。上游明确拒绝持续模式且无法安全换号时，提示用户选择支持的线路。
- 修复多轮对话中视频读取、时钟调用与回执关联错误，以及部分 OAuth 请求重复添加默认指令的问题。
- 修复显式缓存断点或写入时长丢失的问题。仅预热请求不会降级为普通生成，也不会因成功响应没有正文而重发。

## Main 0.2.109 — 2026-12-14

本次更新让仪表盘中的 Token 用量更易读，并恢复管理员钱包的边缘动效。

### 优化改进

- 用户和管理员查看活动日历时，单日 Token 达到千位后，同时显示保留两位小数的 K、M、B 或 T 缩写和完整数值。较小的数值只显示一次。

### Bug 修复

- 修复管理员右上角钱包缺少流光、呼吸和返回标签页时迎宾光的问题。钱包仍为只读，不跳转充值页。

## Main / Portal 0.2.108 — 2026-12-14

本次更新增加站点主题和导航设置，支持跨浏览器同步个人外观，并完善管理仪表盘和使用记录。

### 新增功能

- 管理员可在「外观与导航」中选择五套主题预设，单独调整主题色、中性色和默认明暗模式，预览后再保存。
- 登录用户可跨浏览器同步主题色和明暗偏好，也可恢复站点默认。选择「跟随系统」后，每台设备使用自己的系统外观。
- 用户区和管理区可分别调整侧栏分组、内置菜单、自定义链接和子菜单的顺序，搜索同步显示。
- 管理员侧栏显示今日 Token 和 RPM。仪表盘新增全站活动点阵和模型消费榜，可切换查看用户消费榜和模型分布。

### 优化改进

- 使用记录恢复图表、筛选和明细同页展示，打开页面即可使用筛选项，保留原有列偏好。
- 管理员可直接查看 Token 使用趋势明细。全站活动按需加载，切换 Token、请求与消费时复用同一份统计。

## Main / Portal 0.2.107 — 2026-12-13

本次更新统一了控制台内嵌页面的配色，并简化了密钥创建流程。

### 优化改进

- 搜索面板打开和关闭时轻移淡入淡出，文字保持原尺寸。开启系统的「减少动态效果」后可即时开关。
- 创建 API 密钥后，显示一次成功提示并刷新列表。可从列表复制密钥或打开客户端配置。

### Bug 修复

- 修复智商在线和渠道状态的指标卡片仍使用旧版配色的问题。检测结果和健康状态保留各自的提示色。
- 修复图片工作台和无限画布打开及重试时背景与控制台外观不一致的问题。

## Main / Portal 0.2.106 — 2026-12-13

### 新增功能

- 控制台可用快捷键搜索有权限的页面、切换外观。侧栏底部的账户菜单可调整配色、深浅模式和语言。
- 新增潮汐蓝和墨黑配色。管理员可预览并设置站点圆角，调整「充值与账单」的菜单顺序。

### 优化改进

- 仪表盘联动用量趋势和模型排行，活动点阵随可用宽度展示。用户使用记录默认打开明细，图表集中在「用量分析」。
- 优化密钥接入、订单查询和移动端模型广场。模型名称、复制按钮、价格和分组可在同一张卡片查看。
- 账号管理区分「更新所选」与「按筛选更新」。移动端收起次要操作，批量编辑弹窗提示更新范围。

### Bug 修复

- 修复侧栏搜索开关和批量选择引起的页面跳动、窄屏菜单越界，以及部分深色主题下选中标记难以辨认的问题。
- 修复无监控数据时显示正常状态的问题。优化现有首页刷新时的加载占位，加载失败后可重试。

## Main 0.2.105 — 2026-12-12

主站同步原版 Sub2API v0.2.29，新增 GPT-6.3 Astra 支持，优化高并发请求、流式输出和后台统计。

### 新增功能

- 支持 GPT-6.3 Astra 的模型预设、定价与推理强度设置。分组可使用标准档或 Fast 档。
- 使用自定义中转地址的 OpenAI API Key 账号可选择忽略上游返回的 `default` 档位降级，按实际出站档位计费。该选项默认关闭，显式 `flex` 降级仍生效。
- OpenAI OAuth 账号可分别选择 5 小时和 7 天用量窗口来触发自动使用重置卡，已有配置默认选中两个窗口。

### 优化改进

- 减少并发请求的等待和流式输出的内存开销，简化非流式请求排队后的账号与分组复查。
- 优化渠道监控重复汇总和管理员仪表盘的用户趋势、消费排行查询。
- 新模型和自定义模型默认保留 `max` 推理强度。分组的推理上限也适用于 GPT-6.3 持久推理。

### Bug 修复

- 修复模型映射或透传时，实际转发模型的冷却状态可能未在后续选号时生效的问题。

## Main / Portal 0.2.104 — 2026-12-12

侧栏底部的外观设置更紧凑，切换主题时更容易辨认当前模式。

### 优化改进

- 主题色和外观改为并排图标，悬停可查看说明。侧栏收起后图标纵向排列，仍可用键盘选择颜色和模式。

### Bug 修复

- 修复深色模式下月亮图标可能出现方形底色的问题。

## Main / Portal 0.2.103 — 2026-12-12

首页和控制台可以跟随系统外观，管理员批量生成兑换码时可以提前核对总面值。

### 新增功能

- 外观菜单提供浅色、深色和跟随系统。切换主题色或外观时，已打开的福利中心保留当前页面。
- 管理员单次最多生成 1,000 个兑换码，批量生成余额码时显示总面值。

### 优化改进

- 整批生成兑换码，写入失败时不会留下部分结果。成功后数量恢复为 1，减少下次误操作。

## Main 0.2.102 — 2026-12-11

分组和账号可按需限制非流式请求，默认保持支持。

### 新增功能

- 分组与账号新增默认关闭的「不支持非流式请求」开关。分组开启后直接拒绝非流式请求；分组未限制时，自动跳过不支持的账号，在同组选择其他合适账号。
- 无支持账号时返回「当前分组暂无支持非流式请求的账号」；分组主动限制时返回「当前分组不支持非流式请求」。流式请求不受影响，支持账号暂时忙碌时仍返回原有可重试错误。

### 使用说明

- 现有和新建分组默认支持非流式，不需要批量调整；省略 `stream` 与 `stream=false` 均按非流式处理。
- 完成新版发布及旧接流实例退役后，再对需要限制的分组或账号开启开关。普通上游报错不会自动改变能力配置或新增重试。

## Main 0.2.101 — 2026-12-11

分组可强制使用标准档位，避免客户端的加速参数改变请求档位和费用。

### 新增功能

- 分组的「上游服务档位策略」新增「强制使用标准」，新建和编辑分组均可设置。选择后，新请求固定使用标准档，不受客户端 Fast / Ultrafast、旧强制开关或全局升档规则影响；全局对标准请求的拒绝规则仍生效。
- 强制标准与按 Key 选择加速档互斥，已登记为固定加速档的上游凭据不参与标准请求。标准价格和分组倍率保持不变，账单记录实际转发档位。

### 使用说明

- 已有分组设置保持不变。保存后新请求生效，已建立的 WebSocket 会话需重连。
- 先完成新版发布与旧接流退役，再启用此选项；回滚到不支持此策略的旧版前，应先恢复相关分组原策略及旧档位开关。

## Main / Portal 0.2.100 — 2026-12-11

管理仪表盘减少重复统计，渠道状态页直接显示数据覆盖时间，Portal 的智商检测不再因上游限流被误暂停。

### 新增功能

- Portal：新增可选的主站入口热切换，默认关闭。开启后，运维可在不重启 Portal 的情况下切换到已配置的主站入口；切换前已开始的请求继续完成。

### 优化改进

- Main：仪表盘的模型分布、用户趋势和消费排行共享同一筛选的并发查询结果，成功后缓存 5 分钟。模型分布和消费排行只在打开对应页签时加载；页面显示数据更新时间，刷新失败时保留该筛选上一次成功的结果。
- Main：渠道状态页保留「数据覆盖至」时间，去掉单独的统计延迟标签；数据覆盖不完整时仍有提示。
- Main：队列满和并发超限的本地拒绝合并记录，可在「运维监控 → 全站容量拒绝」查看。V2 渠道的请求量、RPM 和可用率不再纳入这部分新汇总数据；旧明细仍按原口径统计，切换前后不宜直接比较。

### Bug 修复

- Main：修复仪表盘和用量页面在窄屏下日期范围弹层超出屏幕的问题。
- Portal：上游短暂限流不再误暂停智商检测计划。主站确认密钥失效或总额度用完时才暂停，周期额度用完则等待额度窗口重置。

## Main 0.2.99 — 2026-12-10

修复管理首页的仪表盘空白问题，补齐用户请求的缓存比例，支持在账号列表直接调整负载因子。

### 新增功能

- 账号列表在优先级左侧显示负载因子，可直接输入或用加减按钮调整；清空可恢复跟随并发。

### 优化改进

- 优化仪表盘的模型分布、用户趋势和消费排行查询，保留原有用量统计口径。较重的统计请求单次可等待最多 2 分钟，概览独立加载。
- 启用延迟退役时，主站切流后会保留仍被旧连接依赖的实例，待核验后再退役。

### Bug 修复

- 慢图表不再阻塞管理首页概览；加载失败的区块可单独重试，切换日期后不会显示上一个范围的结果。
- 普通用户的请求列表默认显示缓存比例，可在列设置中隐藏或恢复。

## Main 0.2.98 — 2026-12-08

修复渠道状态页面刷新停滞，并明确显示统计数据的时效。

### Bug 修复

- 首次加载失败后自动重试，切回页面时立即刷新，避免一直停留在旧数据。
- 页面每分钟读取已聚合统计，数据明显延迟时显示提示，顶部时间与当前视图保持一致。

## Main 0.2.97 — 2026-12-08

上游余额支持分组视图，筛选结果只显示匹配的渠道。

### 新增功能

- 新增钱包视图与分组视图切换，按分组顺序直接查看渠道，分组标题展示原生容量及今日、昨日、累计用量。

### 优化改进

- 视图切换与状态筛选合并为一行，保留原生分页和横向滚动，记住展示偏好。
- 分组容量和用量独立刷新，离开页面暂停读取，返回后更新数据。

### Bug 修复

- 分组和调用条件逐渠道匹配，不再带出共享钱包中不符合条件的渠道。
- 已启用调用仅展示当前可调度的渠道，修正限流或冷却渠道仍出现在筛选结果中的问题。
- 筛选隐藏查询代表时，余额、配置入口和合并操作仍使用完整钱包，避免改变共享关系。

## Main 0.2.96 — 2026-12-08

整理钱包选择和名称维护，修正多分组筛选，支持安全清理闲置历史配置。

### 优化改进

- 钱包下拉列表隐藏已无有效渠道的历史钱包，历史记录保留。
- 上游余额分页支持原生每页数量选择，默认跟随系统设置，共享钱包的渠道保持同页。
- 钱包名称可单独修改，不影响余额采样、渠道关联和提醒；并发打开的旧表单不会覆盖新名称。
- 管理员可显式清理仅关联已删除渠道、且无进行中查询或待处理通知的历史 Sub 钱包配置，保留账号与余额历史。

### Bug 修复

- 排除某个分组后，同时属于其他未排除分组的渠道仍然可见，按剩余分组顺序展示，共享余额不重复。

## Main / Portal 0.2.95 — 2026-12-08

上游余额直接展示各渠道容量与用量，完善余额预测和共享钱包管理。

### 新增功能

- 上游余额页面直接展示渠道容量、请求数、Token、账号统计成本与用户扣费，无需展开查看。

### 优化改进

- 页面随窗口铺满宽度，渠道与用量保持单行，窄窗口支持横向滚动；缺口目标按可用空间排列。
- 上游名称打开余额查询站点，点击余额进入配置；显示名独立保存，配置抽屉与总览操作保持一致。
- 分组筛选、搜索防抖和刷新更稳定，金额与速度按币种分别排序。

### Bug 修复

- 消耗速度只使用有效的余额实测，修正覆盖目标临界点的浮点误差，换算比例变化不再被当成扣款。
- 修复共享钱包合并后的旧查询计划可能阻塞后续刷新，以及同名不同站点被误归为候选的问题。
- 修复旧配置保存覆盖新显示名、中文名称校验不一致，以及保存成功后读取失败被误报为保存失败的问题。
- 过期余额明确标记历史状态，离开页面后停止轮询。

### 兼容性说明

- 保留已有余额和配置。缺少换算来源标识的旧 Portal 历史不参与预测，待新样本达到门槛后恢复；余额查询仍可正常使用。

## Main 0.2.94 — 2026-12-08

修复上游余额总览的改名等待和可用时长计算口径。

### Bug 修复

- 修改显示名不再等待整页用量统计，保存过程提供明确反馈。
- 本站账号统计成本仅作参考；预计可用、覆盖缺口和相关提示只使用同一钱包的新鲜实测余额，避免把不同计价口径混用。
- 共享钱包严格读取已确认的余额来源；短时实测窗口、历史余额及来源读取异常按实际状态展示。

## Main / Portal 0.2.93 — 2026-12-07

本版补齐上游钱包的查看与管理，完善支付停收和旧单核验，并同步 Sub2API v0.2.28。

### 新增功能

- 管理后台新增上游余额总览。支持按分组和调用状态筛选、设置消耗统计时段及缺口目标，并在总览中修改显示名、管理共享钱包。Sub 余额可使用独立查询 Key，不影响模型调用配置。
- 后台订单支持按全部 USDT 或指定网络筛选，停收后仍可查询历史订单。
- 支持暂停支付实例或单条 USDT 网络接收新单。收银台、报价和建单采用同一停收规则，旧单继续按原配置核验和履约。

### 优化改进

- 首页内容编辑器说明报价的取数、分组筛选和备用价格表行为。
- 发布监控按实际路由和容器端点核对状态，减少已退役实例和旧探测记录的重复告警，并明确提示未确认的路由及共享别名冲突。

### Bug 修复

- 独立搜索和语音合成支持合法可选字段，按请求保留显式关闭选项。
- 修复工作台和画布重载后，上一轮迟到响应可能覆盖当前连接结果的问题。
- 修复账号列表在缺少路由上下文时无法打开深链接的问题，并升级前端国际化依赖。
- 修复切流前暂停、预备失败和手动回滚中断时可能丢失恢复状态或覆盖诊断的问题；保护可回滚实例，避免将容器内部的 Web 服务进程误判为宿主退役阻塞。

### 兼容性说明

- 同步上游 v0.2.28。自定义 Key 格式错误或冲突统一返回 `400 API_KEY_UNAVAILABLE`；WebSocket 无法恢复的历史链路将明确报错，客户端需提供完整上下文。
- Chat Completions 转 Anthropic API Key 默认采用上游自动缓存；客户端可传 `cache_control: false` 或 `null` 关闭。本仓库的 Key「关闭（不注入）」设置继续阻止默认注入，显式客户端缓存设置保留。
- 普通支付流程允许确认支付成功的过期订单恢复；严格核验的支付渠道仍保留原凭证核验和迟到款审核，不扩大自动入账范围。
- 上游模型或支付结果未知时不自动重放；历史余额、权益、任务与账本保持兼容。

## Main / Portal 0.2.92 — 2026-12-05

本版升级首页首屏与每日签到卡片的视觉表现。

### 优化改进

- 重做首页每日签到卡片的翻页、盖章和纸屑动效；签到入口仍只跳转福利中心。
- 首页首屏收敛为单一主视觉，徽标、标题下划线和卖点行更紧凑；社群卡没有账号信息时只显示名称。
- 移动端主标题拆成两行，价格表增加左右滑动提示。

## Main / Portal 0.2.91 — 2026-12-04

本版更新余额充值和付款核验，同步 Sub2API v0.2.27。

### 新增功能

- 支持按支付方式分别设置充值手续费、赠送或折扣。未单独设置时沿用原规则；用户可在付款前查看实付和预计到账。
- 易支付支持 V2（RSA）和平台收银台跳转。已有 V1 实例保持原协议，本版暂不支持 V2 退款。
- USDT 充值支持配置 Ethereum（ERC20）网络，启用后才对用户显示。

### 优化改进

- 充值页先选金额，再选支付方式；支付宝、微信与 USDT 网络分区展示，订单详情保留付款时确认的金额。
- 同步原版 v0.2.27 的账号管理、内容审查和用量展示改进。
- 主站部署工具每个槽位只管理接流和后台两个容器；旧 standby 状态显式迁移，停用和删除分别验收。

### Bug 修复

- 易支付和原生 USDT 首次到账前由服务器查询原支付网关并校验付款凭证。重复通知或查询不会重复加余额；支付结果未知时保留原订单待核验。
- 主站改为单实例接流，避免慢请求触发被动摘除；保留 A/B 发布与版本回滚。

## Main / Portal 0.2.90 — 2026-11-30

### 优化改进

- 首页和模型广场的独立工具报价补充调用接口、请求示例与简洁的计费说明；下载文档同步提供接入指引。

### Bug 修复

- 修复 DeepSeek 专用模型目录误列独立工具标识的问题；将工具标识误作模型调用时，提示正确的接口与调用方式。
- 修复图片接口把成功状态码中的错误、仅受理或空结果误当作出图并扣费的问题；结果未确认时不扣费，也不自动重发。
- 保持无 Token 用量的正常图片按实际输出结算，以及流式中断前已完成图片的既有计费行为。

## Main / Portal 0.2.89 — 2026-11-30

### 新增功能

- 管理员可维护独立的人民币或美元官方参考价，支持缓存时长、图片 Token、上下文阶梯、来源和核验日期；不影响实际扣费。
- 模型广场支持下载全部可见分组的完整 Markdown 价目说明与 JSON 数据，并补全 CSV 的模型、工具、缓存、图片及条件价格。

### 优化改进

- 首页与模型广场区分站内余额计价和官方参考币种，官方参考不再因与渠道价格不同而隐藏。
- 完整下载不受推荐范围、搜索或分组筛选影响；参考阶梯与实际阶梯不同也能分别展示。
- 独立价格接口支持显式模型报价别名，沿用同一价格与分时规则并保留原模型名。

### Bug 修复

- 修复不同上下文阶梯导致参考价漏显，以及普通缓存写入价格错误填入官方长时缓存参考价的问题。
- 参考价保存增加并发版本保护，避免多人编辑互相覆盖。

## Main / Portal 0.2.88 — 2026-11-29

### 新增功能

- 模型广场可查看分组已配置的工具价格及计费单位；工具使用英文标识，普通模型列表同时提供已配置工具的独立接口信息。
- Anthropic 密钥可选择跟随全局、关闭缓存时长改写、强制 5 分钟或 1 小时。设置只对实际 Anthropic 上游生效，请求与缓存计费使用同一有效时长。
- 后台支付服务商支持自定义支付方式名称，留空使用默认短名称。

### 优化改进

- 首页和主站共用完整模型广场，统一筛选、搜索、分组信息和工具报价；两处均支持「显示官方价格」开关。
- 密钥高级选项收进无外框的「更多设置」，展开收起平滑过渡；编辑已有配置和校验错误时自动展开。
- DeepSeek 工具注入开关只控制自动添加工具，关闭后仍可显式调用工具；工具售价输入支持小数。
- 充值页采用图标与短名称横向排列，支付方式名称保持单行。

### Bug 修复

- 修复密钥更多设置展开后滚动条导致内容宽度变化。
- 修复首页价格区缺少完整分组名和描述，以及切换推荐范围时有效分组选择丢失。
- 修复客户端只声明搜索时仍可能自动附加抓取工具。
- 修复原生 USDT 实例已启用网络却无法从后台编辑。

## Main / Portal 0.2.87 — 2026-11-29

### 新增功能

- 公开首页的价格区接入站内真实模型广场，按模型展示价格，支持平台与分组筛选、模型名搜索，涵盖文本、生图和视频模型。配置推荐分组后默认展示其中的模型，可一键切换全部分组；未配置时展示全部；广场未开启或读取失败时回退原来的静态价格表。

### 优化改进

- 首页顶部的「服务状态」和「文档」链接可在「首页内容 → 基础信息」配置，保存草稿并发布后生效；价格区移除重复的价格说明。
- 首页与模型广场统一使用同一套模型表格：同一平台下的同名模型只显示一行；未选单组时展示当前范围内首档输入价最低分组的完整报价，选中分组后展示该组报价。官方参考价默认显示，首页可关闭；缓存价、阶梯与倍率的展示保持一致。
- 首页与模型广场的推荐分组切换统一放在筛选区右下角，共用后台名单与自定义文案；模型广场默认保留全部分组，点击推荐后筛选。
- 首页与模型广场的分组筛选按实际宽度折叠，两行能放下时直接显示全部，减少不必要的展开操作。
- 创建密钥弹窗支持管理员在后台设置「推荐分组」：新用户默认只看到站长推荐的分组，需要时可一键切换到「全部分组」，切换标签文字也可在系统设置里修改；未设置推荐分组时弹窗保持不变。
- 后台「首页内容」页改为分区导航的卡片式编辑器，支持拖拽排序、未保存提示和草稿预览。首页去掉手填的展示数据与介绍标题。

## Main 0.2.86 — 2026-11-29

### 优化改进

- 后台「渠道管理」列表默认按「分组管理」里设置的分组顺序展示渠道；名称、状态、创建时间列仍可手动排序，工具栏「按分组顺序」可随时恢复默认顺序。

## Main 0.2.85 — 2026-11-28

### 优化改进

- 模型广场的分组顺序跟随分组管理里设置的排序，不再按倍率从低到高排列。

## Main 0.2.84 — 2026-11-28

### 新增功能

- 模型广场改为按模型展示：同一模型只出现一次，一行列出提供它的分组和各自倍率；可按平台筛选、按名称搜索、复制模型 ID，并导出当前视图或全部分组的 CSV / JSON。
- 平台选择改为一条带数量的分段控件。OpenAI 接口下整组都是国产模型的分组（DeepSeek、GLM、Kimi、MiniMax 等）合并为「国模集合」，原生供应商分组保持独立，不并入其中。
- 模型广场的分组说明和「国产模型识别前缀」由管理员在「系统设置 → 模型广场」维护。说明显示在每个只含国产模型的区块标题旁，前缀决定哪些模型算国产、进入国模集合。新增国产模型只需加前缀，不需要改代码；访客只看到文案，没有编辑入口。
- Main 发布可以在新版本的主备实例就绪后暂停。旧版本继续服务，维护者可先验证新实例，再恢复切流或放弃本次发布。

### 优化改进

- 模型广场按所选分组的倍率计算实付价，与官方参考价同格小字对比；配置价高于官方目录价时隐去官方参考价，避免误导。国模区块标注人民币定价。
- 原「可用渠道」入口对用户下线，访问时重定向到模型广场。
- 升级 `gorilla/websocket` 到修复 GO-2026-6278 的版本。

### Bug 修复

- 发布工具在写路由前只使用刚探测过的实例状态，回退时不再清理仍在接流的槽位。备用实例迟迟未就绪、`nginx -t` 超时或 reload 没有回执时按「可能已生效」处理，不再把路由留在错误的一侧。
- 渠道状态的分组卡片、筛选下拉和分组矩阵会在刷新后隐藏已删除或停用的分组。它们在所选窗口内的历史流量仍计入平台和模型统计。
- 发布或清理进程异常退出后，Main 的状态和监测会提示尚未完成的步骤，方便维护者核对现场。
- Main 的暂停状态显示候选主备的健康和就绪结果，并提示处理未就绪的实例。

## Main / Portal 0.2.83 — 2026-11-21

### 新增功能

- 网页搜索模拟支持 Exa，兼容接口可在搜索结果中返回来源信息。
- OAuth 账号支持窗口费用估算，模型广场可复制模型 ID。连续手动刷新同一账号令牌时会提示轮换风险，仍可继续刷新。

### 优化改进

- 网关复用预读请求体，减少协议转换中的重复校验和用量写入对原始请求体的持有。Claude Code 上下文压缩按五分钟缓存 TTL 写入。
- 改进账号用量刷新、账号批量编辑和套餐档位说明。保留本仓库价卡的 Ultra Fast 计费规则。
- Portal 排空期间，已接收的写入和在途检测仍完成并保存。
- 后台交接时，旧后台先排空在途管理请求，再停止后台服务和关闭监听。

### Bug 修复

- 工作台和画布收到“自定义连接需要重新保存”的 409 时，提示用户重新保存，并提供打开自定义连接设置的按钮；其它错误的提示不变。
- Portal 先绑定监听地址，再恢复状态。地址无效或端口已被占用时，启动失败会保留状态目录中的文件和任务状态。
- Portal 的普通启动和只读检查对指向文件等非目录的路径给出相同错误，包括文件路径带尾斜杠的情况。工作台登记配置必须是可读普通文件，指向命名管道时会立即报错。
- 渠道状态设计预览默认在新标签页打开同源路径。配置有效的主站源后，入口会打开对应的主站页面。
- 关闭联网工具的 DeepSeek 分组在转发前移除 `web_search`、`web_fetch`、`deepseek_web_search`、`deepseek_read_url` 家族的条目，包括带版本或 preview 后缀的写法，也覆盖发送到固定 Chat 账号的 Responses 形状请求。显式指定仍然存在的工具的选择保留；指向被移除工具的选择（含只写 `tool` 或 `function` 的写法）在还有工具时改为 `auto`，工具删空时连同 `tools` 一起移除，`required` 一并删除，`auto` 和 `none` 保持不变。需要提示时写进最后一个 `messages`，Responses 形状写进 `input`。不含这些工具的请求保持原字节；工具字段的重复键和超限在转发前拒绝。关闭工具的 Chat 过滤复用入站查重记录的字段位置，仍校验工具字段和解析上限。
- Portal 独立入口接受规范写法的私网和回环地址。登记文件支持空数组并拒绝 `null`。
- 修正网关模型白名单对带 BOM 或误标 multipart 的 JSON 的处理，确保纯文本入口先应用正文大小限制。独立工具继续在读取上传前校验资格和限制大小。
- 修复 Antigravity 429 冷却、普通 OpenAI 请求的 408 换号、Grok 搜索计费和多图编辑、图片用量 SSE 及协议转换。工具和图片提交遇到结果未知的 408 时停止自动重发，已确认的用量继续按原规则结算。
- OAuth 轮换在锁内有条件地保存新凭据。后台退出等待在途刷新保存，并发重新授权后的新凭据不会被旧刷新覆盖。
- DeepSeek 工具准备失败时重置已失效的强制选择。显式关闭工具时不插入联网不可用提示。已删除的原生 Responses 工具分支仍兼容旧配置。
- 后台退出中断运行状态响应时，发布工具按无响应处理。
- 修复原生 Chat 的工具历史。直连 DeepSeek 的模型和自定义别名均可配对，经 OpenCode Go/Zen 转发时按映射后的 DeepSeek 模型判定。已完整相邻的并行调用块在候选择优前保留原顺序和字节。复用 ID 的其余调用优先选择相邻结果，同一优先级内优先选同 ID 从未出现过的候选。只重排需要修复的块，移除孤立或多余结果，缺失结果补空字符串。原生 Chat 托管联网在工具配对和补推理字段等出站改写结束后检查最终请求体。符合既有上限时保留结构空白，超限才压缩 JSON 结构空白，仍超限则拒绝发送。原生 Chat 在相同上游范围内且 thinking 未关闭时补缺失的 `reasoning_content`。Responses 形状的请求沿用原有转换。
- 关闭工具的 DeepSeek 分组中，Chat 请求已取得上游连接或已写出时，如果传输失败且未收到 HTTP 状态，网关会结束本次请求，避免换号重发和重复扣费。HTTP/2 返回 `REFUSED_STREAM` 时，HTTP 客户端也不会自动重发该 POST。上游客户端缓存满、客户端获取失败和拨号前 DNS 失败时，仍可换号。
- 独立搜索、Responses / Chat / Messages 的供应商检索工具及 Grok 媒体生成收到上游 408 时，按结果未知处理，禁止换号重发。强制或仅允许已声明的客户端函数时，未选中的检索工具不影响重试。转发到原生 Anthropic 时，若强制指定工具，但 `tools` 不是数组或没有匹配的声明，收到 408 后停止换号。Responses 流先写过心跳时，通过 `response.failed` 让客户端收到结果未知错误。OpenAI 兼容 Messages 发送排队心跳前就写入 `X-Should-Retry: false`，让客户端能在首个响应头中读到。网页搜索模拟和管理端测试搜索会在确认未发送或收到 HTTP 401 鉴权拒绝后尝试后备供应商；结果未知时停止。未确认的工作不计费。
- 管理员手动刷新已保存的 OpenAI OAuth 账号时复用后台刷新锁，并检查旧凭据仍匹配才写入。并发重新授权的新凭据会保留。受限 OpenAI OAuth 刷新先在事务外取得范围锁。轮换凭据在独立时限内条件写入并提交，写入后才释放刷新锁。
- 用户自定义 `metadata` 键按原拼写比较。原生 Responses 接受同时提供 `user_id` 和 `USER_ID`，同名键仍会被拒绝。Antigravity 绑定 Claude 元数据时仍拒绝重复声明 `user_id` 的大小写变体。
- 搜索模拟的 Exa 供应商只跟随同源重定向，防止接口凭据被转发到其他源。
- 发版和手动回滚前发现正在创建定时备份时，默认暂停。若显式继续，或备份在预检后启动，旧后台会让这次备份按原执行期限结束，避免停机等待超时把备份取消。首次从不支持这项保护的版本升级时，仍应避开定时备份窗口。
- 后台交接超时后，状态复查、恢复启动和 serving 清理共用一个截止时间。切流失败和守护失败的回退也沿用该期限。守护回退无法确认新 serving 的容器状态时会留下清理失败记录。工具为记录失败预留时间。切流前确认旧后台退出后，会按原重启策略恢复旧后台。Ctrl-C 不会打断恢复启动。
- 自动回退时，管理入口继续指向仍在应答的后台，等它持锁并就绪后才切换；两边都不应答时明确报告管理入口不可用和恢复目标，不再把管理流量留在已停止的端口上。Ctrl-C 中断的恢复同样会记录失败原因。
- 对象存储试连时，根地址和路径式寻址的 Endpoint 可增减一个等价的尾斜杠。虚拟主机式寻址的 Endpoint 带路径时，改动路径需要重新填写密钥。同一个路径式 Endpoint 换桶时可以复用已保存的密钥。Endpoint 和桶都未改变时仍可切换寻址模式并复用密钥。显式配置的 Endpoint 不变时，同一 Access Key ID 可以用已保存的密钥试连不同的签名 Region。

### 破坏性变更

- 网关拒绝 HTTP JSON 和 WebSocket 帧中的重复字段，包括重复声明相同值。Multipart 重复标量字段也会被拒绝。使用仍会发送重复键的客户端需要修正请求。参见 GHSA-p3r4-jcm3-2hph。

## Main / Portal 0.2.82 — 2026-11-20

发布期间管理后台不再整段不可用；DeepSeek 关闭联网工具时的请求处理改正；Portal 的配置校验和关闭流程更稳。

### 优化改进

- 发布时旧后台在排空期间继续提供管理页面和管理读接口，只拒绝写请求和少数需要访问上游的读请求，返回带原因的 503 和 `Retry-After`。管理接口只在旧后台退出到新后台就绪之间短暂不可用，不再整段排空期都不可用；`/health` 全程返回 200。此前打开着运维实时页会让旧后台一直退不出去。
- 发布工具在后台交接期间每 0.5 秒轮询一次，在发出停止信号前说明管理接口会变成只读还是不可用，并显示旧后台还在停止哪些服务。旧后台超出等待时间仍未退出时按失败结束，保留进行中状态、当前提供服务的槽位和人工处理说明；`status` 显示各容器的重启策略。
- Portal 在打开状态之前校验配置，普通启动和 `-check-config` 报告同一套配置错误；工作台和画布要求 HTTPS，来源按规范化后的协议、主机和端口比较，拒绝有歧义或旧式写法的地址。
- Portal 在关闭时取消只读的余额查询，并记录进行中的请求、待完成的后台任务、当前检测轮次和排空耗时。被关闭打断的读请求保留原有余额记录、计划与告警状态，不记为失败；慢的同步刷新不再拖住交接。
- DeepSeek 联网工具识别供应商自己的工具类型：`deepseek_web_search` 按 `web_search`、`deepseek_read_url` 按 `web_fetch` 处理，三种协议下都由网关执行并计费，包括 `tool_choice` 强制指定的情况。
- 移除 DeepSeek 账号在原生 Responses 协议上未使用的工具分支及其账号切换。

### Bug 修复

- 关闭联网工具的 DeepSeek 分组里，网关的工具循环不接管请求时，供应商自己的两个工具类型在转发前移除并附上实时信息不可用的提示。此前上游会执行没有计费的付费工具调用。其余字段按原始字节转发。
- 客户端自己声明联网工具的请求，在工具无法建立时不再被直接拒绝：移除联网工具和工具调用上限，告诉模型无法核对实时信息，按普通请求回答和计费。

## Main / Portal 0.2.81 — 2026-11-20

- Portal: administrators can register workbench and canvas groups from the page. Ticking a group fetches its models to pick from, and a saved change applies to the next request, with no edit of the registry file and no restart. Media engine groups are still configured only in the registry file.
- Portal: a user whose group is not registered can connect the workbench and the canvas with one of their own API keys. The host is always the site; the URL prefix can be changed and starts from the one served for the key's platform; models are fetched under it and picked. Only the key's ID is stored, and administrators can turn the feature off in the group settings.
- The release tool can deploy the Portal: `deploy.py portal <image>`, `portal-rollback`, `portal-status` and the one-time `portal-adopt`, with settings in `/opt/sources-deploy/portal.json` (Main commands keep their default config). Before the old Portal is signalled it checks the host, Nginx and files, runs the new image's read-only `-check-config` start-up check (new in the Portal; it validates the environment and on-disk state without taking the lock) and creates the new container. The old Portal then gets one SIGTERM and is never killed; the new one starts as soon as it has exited, and Nginx switches once its `/health` answers, so the pages are unavailable only for that short handover. An old Portal that takes longer than expected is waited for with a warning every 30 seconds after 420 seconds; only after an hour does the tool stop, without killing anything, and leave the restart to an operator. A failure after the signal, a command timeout or an interrupt stops the new container, restarts the old one and switches Nginx back; a guard watches the new Portal for 60 seconds. A rollback also works when the current Portal has crashed. Portal and Main releases share one release lock.

- DeepSeek groups can offer five standalone tool endpoints, `POST /v1/tools/search`, `/fetch`, `/ocr`, `/asr` and `/tts`, relayed to the tool account's supplier and billed from the balance at fixed unit prices that are not multiplied by the group rate: OCR per recognized page, ASR per second (rounded up, priced per hour), TTS per input character with a Han character counting as 2 (priced per 10,000). The three new prices live in the group's tool settings; a tool without a price is not offered, and existing Search/Fetch prices keep their meaning. No migration.
- Only units confirmed by a successful supplier answer are charged; a failed, empty or error answer is not. ASR is charged by the audio's length, so silent audio with an empty transcript is charged too. Size, type and length limits are checked and the estimate is reserved before anything is sent; for OCR anything but a single image is reserved at the 1,000-page maximum, and ASR is charged by the duration the supplier reports, not the one the file declares. A request moves to another tool account of the group only when the supplier refused it before anything was relayed; a request whose outcome is unknown is never sent again. OCR and ASR finish and are billed after a client disconnect; TTS stops with the client.
- The standalone tool endpoints choose among the group's tool-enabled DeepSeek accounts through the scheduler, and a pinned tool account still wins; in-chat tools keep using the model account or the pinned one. Supplier costs on tool accounts are optional and count as 0 in profit statistics when missing.

## Main / background 0.2.80 — 2026-11-20

- Record the upstream response status and request identifiers (`X-Client-Request-ID`, `X-Request-ID`, `CF-Ray` and the header named by the account's `upstream_request_id_header`) in the content-rejection ledger for holds that end unknown or are released without charge, in addition to charged rejections, and keep them through the deadline release, so a hold can be matched to one supplier bill line. The recorded status is the one the response carried, never one the gateway made up for an error. They are evidence for reconciliation and never decide a charge. No migration; commands with nothing observed keep their earlier fingerprints.
- A response header can no longer make a rejection settlement fail: a request id with bytes PostgreSQL cannot store (a control character, invalid UTF-8) is dropped instead of failing the write. Before, such a value in the account's request-id header left a charged rejection uncaptured until its hold was released.
- Add the setting `upstream_rejection_deadline_release_paused`: `true` pauses the deadline release of content-rejection holds and keeps them frozen; a missing key or `false` keeps the 0.2.79 behaviour; any other value, an empty one included, pauses. It is read before every release, so setting it also stops a run that is under way. The release log line reports the longest overdue time of a run. The summary of a run and every change of the pause switch are logged as warnings, so they are kept by a deployment that logs at warn and above; a run in which a release failed is logged as an error.
- In a group that charges the content-rejection fee, a composer chat request with image input is refused with a 400 before anything is sent upstream, and its hold is released at once without charge. Before, the image-description request used up the one send a hold allows, so the request itself was never sent and the hold stayed frozen until its deadline. Groups that do not charge the fee still describe the images first.
- Turn DeepSeek thinking off for a request that forces a tool call (`tool_choice` `required` or a named function). DeepSeek rejects a forced choice while thinking is on, so these requests failed with 400; `auto`, `none` and requests without a `tool_choice` are forwarded unchanged.
- Keep DeepSeek requests working when the optional web tools cannot be used: a group with the tools off serves requests that carry a `web_search` or `web_fetch` tool on the ordinary path, and tools the gateway adds on its own no longer fail the request when the tool account is not ready. A request that names a server tool itself still gets the error.

- The release tool (`deploy/sources/deploy.py`) sends an explicit `User-Agent` with every request, and its preflight requests the public health endpoint exactly as the guard does, stopping with nothing changed when it does not answer 200 (also in `--dry-run`). Before, edge protection in front of the public endpoint rejected the default urllib identity, so the guard rolled back a healthy release. `main --allow-public-health-failure` turns the preflight check into a warning for rolling forward out of an outage; the guard still requires 200, `rollback` is never blocked by it, and a guard failure names the last status.
- A failed dry run of the release tool, or a failed dry-run rollback, no longer appends a `failed` record to `history.jsonl`.

## Main / background 0.2.79 — 2026-11-19

- Sync official Sub2API v0.2.23: GPT-6.2 Sol and Astra (aliases, Codex model metadata, catalogue prices and long-context rates), an optional Ultra Fast multiplier on channel price cards (migration 252 is idempotent with the existing column), cache-creation tokens derived from the 5m/1h breakdown when the total is missing, an OpenAI pre-output idle failover, and the related upstream fixes and tests.
- Keep the existing price of GPT-6.2 price cards whose Ultra Fast value is empty: 6x at every date instead of upstream's 3x before 2027-03-01 08:00 UTC. A value set on the card still wins; requests without a card follow upstream.
- Bill GPT-6.2 requests that have no price card at upstream's catalogue rates instead of recording zero cost.
- Show the channel Ultra Fast field only for OpenAI channels whose models all support Ultra Fast.
- The upstream baseline pin records v0.2.23 with its linux/amd64 image digest.

- Let the background process finish in-flight OAuth token refreshes and save the new credentials on shutdown instead of cancelling them; channel probes and scheduled tests stop at once without recording false failures.
- Add the one-shot commands `-list-pending-migrations`, `-check-startup` and `-export-web-assets` for the fixed-slot release tool in `deploy/sources/`.
- Reject destructive migrations in CI unless they are explicitly marked as `contract` migrations.
- Release content-rejection fee holds of synchronous requests whose outcome is still unknown after a durable deadline (migrations 272 and 273, the index built concurrently). A late rejection is recorded and never charged; a late ordinary bill is recorded and not charged after a release from `unknown`, and charged once through the ordinary path after a release from `sent`. Task-bound holds and holds already waiting before this change are unchanged.
- A dry run of the release tool (`deploy.py --dry-run main <image>`) skips the startup check while migrations are pending and says so, instead of reporting a failure a real run would not have: a dry run only prints the migration command.

## Main / background 0.2.78 — 2026-11-18

- Keep Fast and Ultrafast multiplier controls available for GPT-6.2 Sol/Astra, including mixed pricing entries with existing supported models.
- Align model aliases, price-card validation, request-tier selection and billing defaults; preserve standard input/output/cache prices, explicit overrides and empty-value inheritance.
- Cover native group form saves, clearing overrides, HTTP/WebSocket tier handling and billing with targeted regressions; no schema or upstream baseline change.

## Main / background 0.2.77 — 2026-11-18

- Preserve atomic image settlement and release through the billing-lane wrapper so a nonempty media engine registry can initialize with the native provider wiring.
- Forward the user pending-rejection reader through the same wrapper, preserving original arguments, context and repository outcomes without entering the batch lane.
- Write fatal startup errors directly to stderr before exit, including when runtime logging is set to WARN.
- Cover configured media engine initialization and fatal-error visibility with targeted regressions. No new migration.

## Main / background 0.2.76 — 2026-11-17

- Integrate official Sub2API v0.2.22 while preserving Sources billing, wallets, image recovery, channel cards and private historical usage.
- Let administrators explicitly enable per-Key Fast / Ultrafast selection for a group and assign each fixed supplier account one tier; ordinary groups keep their existing behavior.
- Route, retry and resume only within the selected tier, reject stale queued/WebSocket configuration, and retain the selected tier in one immutable billing snapshot.
- Preserve private billing extensions through the native batch lane and shut down settlement after usage drains; keep archived totals with nonblocking rollups.
- Apply four additive migrations without rewriting prior migration checksums.

## Main / background 0.2.75 — 2026-11-17

- Show V2 channel health as responsive provider cards with status bars, user rates, cache rate, availability and first-token latency; preserve V1.
- Let administrators sort categories and channels, override display categories and choose separate or provider-based image groups with atomic, versioned settings.
- Keep diagnostic controls private to administrators, distinguish missing samples from zero values, and discard stale privileged data when the viewer changes.
- Preserve the official v0.2.21 baseline, existing billing and data; no database migration.

## Portal 0.2.74 — 2026-11-17

- Expose registered native Gemini image groups in Studio and Canvas with the generateContent protocol and supported image controls.
- Preserve ordinary group-key ownership and reuse, and retain the existing media engine asynchronous task contract.

## Portal 0.2.73 — 2026-11-16

- Accept existing intelligence-test keys with unlimited cumulative quota and no expiry while retaining a positive daily spending limit and native ownership checks.
- Refresh the key snapshot on ordinary plan saves, and allow pausing a plan after its key or group becomes unavailable.
- Preserve active submissions across pause and restart without resubmitting them; retain existing keys, usage and test history.

## Main / background 0.2.72 — 2026-11-13

- Update the official baseline from v0.2.19 to v0.2.21, including request-memory budgets, stream/failover fixes, MCP, model compatibility, and 30m/12h cache-write accounting.
- Preserve Sources wallets, image holds, DeepSeek recovery, fixed rejection fees, Fast/Ultrafast pricing, branding, and historical billing snapshots.
- Route management MCP to the sole background owner and drain usage before stopping balance notifications.

## Main 0.2.71 — 2026-11-11

- Continue answering without hosted web tools when Search/Fetch fails; preserve client functions and disclose unavailable live verification.
- Allow one tool-free attempt after a confirmed first-turn HTTP 500/502/503 rejection before output or usage, without replaying unknown transport outcomes or paid work.
- Preserve upstream diagnostics and distinguish model unavailability from interruption after confirmed usage.

## Main 0.2.70 — 2026-11-11

- Resolve current local API-key billing groups in the admin channel-monitor list so status clients automatically follow new monitors, key replacements and group changes.
- Return an explicit unavailable association for unbound/deleted keys or groups and lookup failures, without exposing credentials or changing usage accounting.

## Main 0.2.69 — 2026-11-09

- Preserve real streaming during DeepSeek hosted Search/Fetch across Chat, Responses and Messages. Forward content immediately while keeping private tool calls and intermediate terminals internal.
- Measure first output at the public stream writer and leave non-streaming first-token timing unset; retain confirmed multi-turn usage and stop new tools after disconnects.
- Keep pricing, ledger and database schema unchanged.

## Main 0.2.68 — 2026-11-09

- Preserve verified wallet bindings, balance configuration and snapshots when only model mappings or capability metadata change.
- Reject stale refresh claims without clearing the current snapshot; retain identity validation for credentials, URLs and proxies.
- No database migration.

## Main / Portal 0.2.67 — 2026-11-08

- Clarify missing New-Api-User guidance when saving upstream balance sources.
- Recover and close uncertain image tasks using their original holds and bounded policy, without replaying upstream generation.
- Preserve native settlement idempotency and expose image recovery in operations.

## Main 0.2.66 — 2026-11-07

- Keep injected DeepSeek Search/Fetch function names stable across requests so unchanged tool definitions preserve reusable prompt prefixes.
- Resolve customer tool-name collisions deterministically while retaining per-request ownership, confirmed-usage accounting and existing tool prices.
- Retain the 0.2.65 backup implementation.

## 0.2.64 — 2026-11-06

- Add opt-in DeepSeek Search and Fetch with group prices, shared account credentials and per-key automatic tool settings.
- Execute built-in tools through Responses, Chat Completions and Messages, and expose standalone Search/Fetch endpoints with separate successful-call fees.
- Preserve confirmed model/tool usage in durable checkpoints and settle balances, key budgets, supplier quotas and receipts atomically without replaying upstream work.
- Retain the native OpenAI routing restoration and decompression security fixes from 0.2.63. Compatibility tool streaming buffers the final answer; supported native Pro streaming remains live.

## Main 0.2.63 — 2026-11-06

- Remove the custom scoped OpenAI session affinity settings, bounded original-account queue and encrypted-history provenance layer.
- Restore the pre-enhancement native scheduling, sticky sessions and history recovery paths on the pinned Sub2API v0.2.19 baseline.
- Retain existing billing, wallets, account configuration and historical data; no database migration is added.
- Update Brotli to v1.2.7 and klauspost/compress to v1.20.2 to fix the reachable decompression allocation and panic vulnerabilities reported by the release security scan.

## Portal 0.2.64 — 2026-11-06

- Add administrator deletion of intelligence test plans with explicit confirmation and revision checks.
- Back up monitoring configuration before removal, retain native groups, keys and billing records, and protect unfinished tests and paid-request deduplication.
- Remove deleted plans from both test galleries and prevent stale scheduler snapshots from recreating them.

## 0.2.62 — 2026-11-05

- Synchronize the official Sub2API v0.2.19 baseline while retaining Sources billing, wallet and lifecycle boundaries.
- Add opt-in, explicitly scoped Codex/Responses session affinity with a maximum one-second original-account queue budget and atomic route ownership.
- Protect encrypted history across HTTP, SSE and WebSocket using tenant-, group- and upstream-identity-qualified provenance; preserve known usage when local tracking fails.
- Keep disabled and unselected groups on the existing routing and error-accounting paths.
- Expose observation targets and recorded cache statistics without changing token counts, pricing or balances.


## 0.2.61 — 2026-11-03

- Add optional fixed content-restriction fees for eligible Grok balance groups, independent of normal usage charges and pricing multipliers.
- Reserve balances and API key budgets before requests; settle each request once and retain unresolved charges for reconciliation across streaming and asynchronous media requests.
- Show concise fee disclosures and private pending-charge records without exposing provider details or internal billing rules.
- Import canonical Grok model names without prefixed aliases for compatible accounts.

## 0.2.60 — 2026-11-02

- Allow manual and scheduled database backups to complete within a two-hour total deadline, including dump, compression and multipart upload.
- Keep the scheduled backup lease and interrupted-backup cleanup window beyond the full deadline, while preserving the existing restore and record-update limits.
- Update affected HTML parsing, translation and URL dependencies to their minimum security-fixed versions.

## 0.2.46 — 2026-10-19

- Restore group Fast/Ultrafast multiplier controls by fixing the Vue parent-to-child prop binding; add a full group edit/save regression test.
- Hide the legacy force-Fast description when an explicit tier policy is selected. Backend pricing and Standard unit prices remain unchanged.

## 0.2.45 — 2026-10-19

- Reject older authentication snapshots that cannot preserve group tier policies or Ultrafast overrides during mixed-version rollout.
- Retain the scoped Fast and Ultrafast pricing, immutable billing evidence and unchanged Standard unit prices from 0.2.44.

## 0.2.44 — 2026-10-19 (superseded by 0.2.45)

- Preserve standard token prices while allowing group Fast/Ultrafast multipliers and API-credit or subscription-allowance retail presets; correct GPT-6.1 Sol Ultrafast to 6×.
- Add opt-in group tier selection with explicit rejection of unsupported or conflicting forced-Ultrafast requests across HTTP and WebSocket paths.
- Persist per-request tier and price evidence without recalculating historical charges; preserve free-Fast, upstream downgrade and duplicate-billing behavior.
- Preserve model price cards when copying groups.

## Portal 0.2.43 — 2026-10-18

- Default new intelligence plans to administrator-only visibility; protect both snapshots and result links and preserve existing shared plans during migration.
- Keep legacy audience fields private so older Portal readers cannot silently expose private tests on rollback.
- Reuse native exclusive groups and scoped keys, provide links to existing account/group configuration, and clarify record reset while preserving active tasks, limits and rotation.

## Portal 0.2.42 — 2026-10-18

- Allow authenticated read-only intelligence galleries with server-enforced administrator writes, explicit display fields and credential checks. Keep legacy private storage for safe rollback.
- Back up and clear selected terminal history while retaining live tasks, paid-request deduplication and original keys.
- Load artwork with six coalesced reads and a bounded cache, spread preview initialization across frames, and suspend hidden previews without capping animation frame rate or resolution.

## Portal 0.2.41 — 2026-10-17

- Open creative results in the same isolated, complete-canvas viewer as pelican results, including fit and native-size modes.

## Portal 0.2.40 — 2026-10-17

- Rotate each enabled drawing plan through four fixed pelican tests and one creative test, persisting its position without extra submissions or new keys.
- Label and filter both artwork types while retaining the existing cadence, limits and complete-canvas preview. Main and media artifacts are unchanged.

## 0.2.39 — 2026-10-17

- Add administrator-only intelligence monitoring in the existing Portal, with durable asynchronous candy and pelican tests, native scoped key limits and configurable schedules.
- Share Main appearance preferences without exposing credentials in embedded links; show complete artwork by default with optional native-size scrolling.


## 0.2.38 — 2026-10-16

- Restore background image generation and reference editing through the existing durable task queue and working native image endpoints; retain task lookup, original billing and legacy remote-task recovery.
- Align embedded Studio authorization with native session policy and keep provider details out of public image errors.


## 0.2.37 — 2026-10-16

- Preserve administrator historical usage, model distribution and user rankings when old usage details are removed. Add compact statistic sub-buckets with exact timezone-boundary checks; billing data and financial references remain protected.
- Add date-scoped, unarchived maintenance batches with atomic statistics and receipts and explicit manual scheduling.

## 0.2.36 — 2026-10-15

- Add a default-off external log-retention owner switch for usage records, operational logs and their retained statistics. Refuse controlled deletion when ownership cannot be verified.
- Reject competing native usage-cleanup requests while external maintenance owns retention. Preserve aggregation, billing deduplication, audit retention and other background maintenance.

## 0.2.35 — 2026-10-15

- Restore compact colored upstream balance badges and the legacy display precision: whole amounts at magnitude 100 or above, two decimals below. Keep exact balances available in the tooltip.
- Display “无限额度” for balances strictly above 1,000,000 without changing stored money or hiding historical-value and failed-query indicators.

## 0.2.34 — 2026-10-15

- Read upstream Sub2API wallet balances automatically with each account’s existing endpoint, API key, proxy and transport configuration. Keep existing manual balance sources unchanged and offer manual setup only for exceptional cases.
- Display only explicit wallet balances; subscription and API-key limits are not presented as account money. Preserve zero balances, exact decimals and same-account historical values on failures.
- Bound concurrent read-only queries and cache results; reject stale responses after account credentials change. No financial schema, model billing or background task changes.

## 0.2.33 — 2026-10-14

- Allow repeated media admission holds for independent background deployments. A new hold waits for in-flight submissions and refuses to hide an unfinished previous batch; stale release requests remain rejected.
- Keep serving instances controllable after the legacy origin is retired, using the existing durable journal and unique background ownership. No financial schema or billing changes.

## 0.2.32 — 2026-10-14

- Add an upstream wallet balance column and configuration drawer to account management, with shared sources, explicit currencies, successful-query timestamps and stale-value indicators.
- Reuse encrypted Portal sources and caching; add separate account associations and a bounded administrator identity API so changing calling credentials or endpoints requires reconfirmation.
- Refresh visible wallets once per source, retain successful values on query failure, and preserve native login renewal. Old balance links redirect to account management.
- Retain the official Use Key and CCS import restoration from 0.2.31. No Main financial schema, recharge or model billing changes.

## 0.2.31 — 2026-10-14

- Restore the upstream Use Key and Import to CC Switch entries, including the native client dialogs and the administrator's hide-CCS setting.
- Remove the private policy that incorrectly hid these upstream functions. Legacy private import wizards and protocols remain removed.

This patch does not change the gateway, billing, migrations or background ownership.

## 0.2.30 — 2026-10-14

- Separate Main request serving from unique background ownership; preserve live concurrency slots and let existing HTTP, streaming, image and WebSocket work finish during planned changes.
- Add a guarded first upgrade from 0.2.28, with durable media admission state, exact process identities and no return to a generation that has received TERM.
- Preserve Portal state ownership and accepted responses during handoff; recover embedded login sessions and provide a separate prefixed Canvas entry while retaining the existing Studio.
- Include the V1 monitor ordering, cache-only usage column and original palette accents from the immutable 0.2.29 artifacts.

## 0.2.29 — 2026-10-13

- Restore V1 channel monitor ordering with drag and move controls; admin and user lists share the saved order, and existing positions survive migration.
- Keep output TPS in the native latency column; simplify the separate performance column to cache hit rate.
- Restore original palette accents for usernames, selected usage tabs and icons, including the original golden yellow; keep readable primary button text.

## 0.2.28 — 2026-10-13

- Sync official Sub2API v0.2.16 at 01842576b3d5c1e2545b5a99ad555d36e28ed306, including Haiku 5.5, Gemini explicit cache billing and recovery, Vertex improvements and localized groups.
- Preserve audited media engine reservation/settlement, verified native USDT payments, full mobile network labels, eight themes and the accepted homepage colors.
- Bind builds, image verification and runtime comparisons to one immutable upstream identity; preserve historical migration checksums and fixed 0.2.27 artifacts.
- Verify cache recovery, media billing, old serving coexistence, graceful stream routing and 0.2.26 application rollback after new writes on an isolated restored database.

## 0.2.27 — 2026-10-13

- Rebase the product on fixed official Sub2API v0.2.15, preserving existing business data.
- Keep eight local theme palettes, the independent homepage/editor, welfare navigation, native-key image workbench, 20/60-second monitoring and performance column.
- Isolate media engine asynchronous tasks and upstream personal-token balance monitoring from the core database.
- Preserve native BEpusdt checkout with verified payments, unique receipts and durable reconciliation.
- Build releases from an immutable source tree with recorded CI evidence.
