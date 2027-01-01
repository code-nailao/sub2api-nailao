# 接入 DeepSeek 工具

`GET /v1/models` 用于发现可供客户端选择的模型，不再返回 `deepseek-tools-*` 工具条目。模型广场继续列出这些工具的英文 ID、实付单价和适用分组。下游应把它们当作独立的工具能力，不要放进模型选择器，也不要用作对话请求的 `model`。

## 分组模型定价

在管理员分组编辑器的「分组逐模型定价」中启用 DeepSeek 工具。搜索和抓取需同时填写。其他工具留空表示不提供，显式填零为免费。工具开关、自动注入和账号选择仍在 `deepseek_tools`。账号采购价只用于采购统计和供应账号配额。

每个工具在分组 `model_pricing` 中使用单独一行，`platform` 为 `deepseek`，`billing_mode` 为 `tool`，`models` 仅含一个下表列出的 ID。将 1× 基准价写入 `tool_price`，将对应单位写入 `tool_unit`。可选工具清空时移除该行。工具不继承普通模型通配符、渠道价格、分时或推理档位，不能在同一行混填 Token、按次、图片或阶梯价。普通分组模型定价和计费模式保持原义。

| ID | tool_unit | 结算数量 |
| --- | --- | --- |
| `deepseek-tools-search` | `per_1k_requests` | 成功搜索次数，按千次折算 |
| `deepseek-tools-fetch` | `per_1k_requests` | 成功抓取次数，按千次折算 |
| `deepseek-tools-ocr` | `per_1k_pages` | 确认的识别页数，按千页折算 |
| `deepseek-tools-asr` | `per_hour` | 确认时长逐次向上取整到秒，按小时折算 |
| `deepseek-tools-tts` | `per_10k_chars` | 输入的计费字符数，汉字计两个，按万字符折算 |

以本次实际选中的标准分组为准。智能路由已冻结的倍率优先，否则采用个人专属倍率，缺省取分组倍率。已有的零倍率也覆盖组倍率。分组默认倍率和个人专属倍率写入同一种 `NUMERIC(10,4)` 字段。新设或修改时只接受 0.0001 至 999999.9999，最多四位有效小数，末尾多余的零不影响结果。不可精确存储的值会返回 HTTP 400，整批拒绝。工具单价另按计量单位填写，仍允许显式为零。标准组不使用订阅高峰。对话内搜索和抓取共用该倍率及本次基准价，独立接口无需传对话模型。团队工具权限保持关闭。

分组编辑时省略 `rate_multiplier` 即保留原值。编辑用户时，省略 `group_rates` 保留原配置，单项 `null` 清除该组专属倍率，空对象清除该用户全部专属倍率。用户资料、授权与倍率共同更新时，同一事务提交。整组替换时未列出的用户恢复继承，保留旧零倍率可提交含 `user_id` 和 `keep_existing: true` 的条目并省略倍率。该条目只保留当前数据库值，不会写入零或恢复已删除的覆盖。清除倍率保留单独配置的 RPM 限制。

普通直连密钥在已启用工具的分组认证时，会用一次主库查询核对当前绑定、分组版本和个人专属倍率。此时尚未解析请求正文，因此该组未使用工具的请求也有这次查询。已核准的倍率仅保留在当前请求内。主库无法核对时停止认证。缓存失效通知丢失时，已启用的直连组仍会核对新价。若写入方完全无法连接共享缓存，另一实例仍缓存旧的关闭状态，重新启用的工具可能暂时不可用，直到失效补偿或缓存过期。

智能路由的对话按本次实际选中组取价。独立工具没有对话模型，读取上传内容前只核对数据库当前主组的绑定、授权、配置和倍率。改绑后即使原主组仍获授权，独立调用也不能沿用该组。主组不可用时不会转到其他候选组。

普通直连与智能独立工具都在同一份有效绑定、授权与报价核实后冻结，已冻结的在途请求沿用原值。只读到缓存或部分配置时还未冻结。发现版本或绑定冲突时，最多完整重读一次并复核，仍无法确认就停止派发。此重读发生在工具执行前，不重发已提交的请求。

工具实付为各项基准价按确认数量折算后的合计乘一次倍率，再按原计费精度舍入。对话 Token 沿用模型计价，单独合计。独立接口预留估算量，明确拒绝后换号仍沿用本次倍率。对话内在成功用量基础上预留下一项的差额。失败或未知结果不新增工具费用，恢复只结算已确认的检查点。新快照 `deepseek_tools.rate_multiplier` 和 `actual_cost` 分别记录工具倍率和工具实付。搜索和抓取的新快照保留千次原价，按十进制乘数量和倍率，按千次折算后对工具合计舍入。兼容字段仍显示每次价格。其他工具按表内单位记录。旧快照缺少倍率时，价格已经是固定实付价。

独立工具和托管对话在最终检查点保留可验证的个人登记、出站序号与计量摘要。同步和后台恢复均以此关联结算，即使实付为零或只有模型 Token 也适用。独立工具需确认实际单位，托管对话还需当前步骤已完成。旧账没有可靠归属证据时不按当前请求补推。零额不产生余额扣减。金额为零、空结果或未核实响应本身不能放行退款与团队转入。普通用量接口沿用顶层 `account_id` 字段，独立工具的值可能与实际供应账号编号相同。个人工具收据不包含供应账号对象、采购价或供应商字段。

### 用量恢复

唯一后台每 30 秒串行扫描两类记录。已就绪的最终检查点按保存时间、到期的中间检查点按请求截止时间共同排队，最多取 32 条，限时 10 秒。到期空占位独立取最多 256 条，限时 5 秒。单笔结算限时 2 秒。两类扫描各自按到期时间、请求标识和密钥编号翻页。每次遍历固定数据库时间上限，下一页从最后尝试的记录之后开始。重启后游标从头扫描，按持久化的复核和退避状态筛选后再分页。

迁移 `324_sources_deepseek_usage_recovery_notx.sql` 为未结算记录并发建立分页索引。等待旧快照超出锁时限后，索引可能已接收写入，但仍不可供查询使用。用量恢复查询仍按原有资格和游标读取。下一次发布先经 `-migrate-only` 核对已批准的待执行集合与账本校验，才允许清理这项迁移留下的无效索引。

清理只处理定义一致、没有依赖且仍在迁移账本之外的索引。它在原迁移互斥锁内锁定账本和日志表，并核对表所有权和索引对象编号。日志表的独占锁只用于短事务清理，不能立即取得锁就退出。待阻塞事务自然结束后，可用同一已批准计划重试。并发构建继续遵守部署连接的锁和语句时限。索引缺失时创建，有效且就绪的索引可直接登记，定义冲突或已登记迁移的索引漂移时退出并报告相应原因。异常采用固定分类。

分页查询按到期顺序逐项核对恢复资格，跳过受保护的记录，直到满页或扫描完当前范围。查询在同一语句快照内读取复核表中事件摘要的最小值和最大值。复核表为空或候选摘要超出范围时，这一事件没有对应的调度记录。范围内的候选仍按完整摘要和检查点版本核对待核、退避和复核请求。摘要范围只用于查找，分页顺序和时间上限不变。

扫描只读取标识、版本与时间，结算在原事务行锁内重新核对最新状态。只有到期、仍为 `pending`、版本为零且 `command` 和 `usage_log` 都是 SQL NULL 的原始占位才可无账收尾。缺失任一载荷的检查点保留待核验。已有计量仍按原凭据和去重规则结算，不重发模型或工具请求。

即使提交结果恰好在单笔或分页截止时返回，提交后的认证、余额和密钥限速缓存失效仍使用独立的 1 秒上下文，后台停止时一同取消。已结算回读仍可清缓存，只有首次实际结算才执行原扣费后处理。缓存操作超时不触发再次结算。

### 跨版本交接

本版本启用失败登记。升级前先运行兼容版本，让接流和唯一后台均识别已有待核、退避和提交保护。确认该版本可接管并作为回退目标后，再升级到本版本。出现新的待核决定后，回退只能选择继续识别这些决定的版本。不得通过删除待核记录、授予复核或补写回执完成升级。

### 失败隔离和授权复核

同一计费事件的失败登记和最终提交由短事务锁串行化。登记方不等待用量行锁，取得事件锁后重读状态和版本。结算方提交前再次核验待核标记；等待期间出现未获授权的同版待核时，余额、用量、去重和调度变化一起回滚。过时的退避不随成功结算保留。

迁移 `325_sources_deepseek_usage_review.sql` 新增恢复调度表。事件摘要沿用[逐笔计价依据](USAGE-BILLING.md#如何只读核对)的计算方式。表内保留检查点版本、固定原因、失败次数、最近失败时间、下次尝试时间和复核请求标记，不复制原始请求标识、账单、错误正文或出站凭据。

- 检查点缺失或损坏、归属不符、幂等指纹冲突、出站证据不足等情况进入待核验，`retry_at` 为空。同一版本不会因时间经过、重启或出站证据稍后补齐自动追扣。
- 锁超时和临时存储故障分别记为 `timeout` 和 `storage`。按数据库时间依次等待 1、2、4、8 分钟，之后每次最多等待 15 分钟。原请求写入更高版本时，旧版本的失败不阻塞新检查点。
- 每个非空页汇总列出、尝试、已结算、待核验、退避和记录失败的数量，不逐笔打印请求号。结算返回错误后，在本页剩余时间内另用最多 250 毫秒登记失败。登记失败或后台交接取消时保留原日志，未登记的记录可在后续扫描重新校验。失败表不能作为已扣费或未扣费的凭据。

不新增 HTTP 入口。只读核对角色只需调度表的 `SELECT`。仅经授权的复核角色另需该表的 `UPDATE (recheck_requested)`，不需要账务、原始日志或出站表的读写权限。迁移不授予业务角色复核权限。按事件摘要和版本核对后，可用以下参数化语句请求单笔复核。

```sql
SELECT encode(event_id, 'hex') AS event_id, revision, reason, attempts, failed_at, retry_at, recheck_requested
FROM sources_deepseek_usage_review
WHERE event_id = decode($1, 'hex');

UPDATE sources_deepseek_usage_review SET recheck_requested = TRUE
WHERE event_id = decode($1, 'hex') AND revision = $2 AND attempts = $3
  AND retry_at IS NULL AND NOT recheck_requested;
```

更新零行时重新只读核对。复核授权允许后台按原事务重新校验该笔，证据完整时可能正常结算。复核本身不接受金额、归属或成功指令。复核失败并登记后回到待核验，即使这次只遇到临时错误也不转为自动重试。未知占用继续保留。成功时在结算事务中清除对应调度记录。旧后台不识别这张表，回退前须核对待核验记录。

### 旧价转换与回退

只有写入端和首次结算的后台都支持个人出站归属、且证据完整时，恢复才能自动关联该次出站。旧后台可以按检查点中的扣费指令结算，但会忽略新增的归属字段，写入的用量明细也可能缺少工具倍率。新后台接手旧检查点时不会推断缺失的归属。两种情况下，已结算的请求都不会重复扣费或补写历史，缺少关联证据的个人出站仍保持待核验。计划回退时，先核对已就绪的检查点，让支持新格式的后台完成结算。紧急回退仍由原有守护执行，保留全部未决记录，不重放或补写。

没有 `tool` 行的旧分组继续读取 `search_price_per_1k` 和 `deepseek_tools` 内的 `fetch_price_per_1k`、`ocr_price_per_1k_pages`、`asr_price_per_hour`、`tts_price_per_10k_chars`。单独编辑倍率、复制分组或更新普通模型都保持旧固定价。无需改表或补写历史用量。

1. 转换前在私有环境保存旧分组的价格和工具策略。先让所有接流实例和管理端支持新格式，避免旧实例误读。用「转为 1× 基准价」按当前组倍率反算，核对各项预览后保存。专属倍率会开始生效。若反算为无限小数，须核对舍入结果。
2. 接口更新须完整提交 `model_pricing`，保留普通模型行，同时用 `search_price_per_1k: -1` 清空旧搜索列，提交保留策略和账号选择、清空价格的 `deepseek_tools`。同一组不接受两套非空价格。分组修改沿用认证缓存失效。倍率缓存只保存专属值或“继承”状态，只有本次选中组的配置决定继承值。修改或移除专属倍率后，本机立即更新缓存版本，并通过已有认证缓存失效通道通知其他进程。通用缓存漏收通知时沿用原有效期。智能选组按选中组和用户冻结当次有效值，已开始请求保留冻结值。
3. 回退应用前先通过支持新格式的管理 API 移除工具行，原样恢复旧价格和策略，复核报价。新组如无旧价，先关闭工具再移除工具行。等待在途请求与检查点结算，保留历史快照。单套固定价无法表达用户差异，回退前需确认对专属用户的影响。

## 对话中使用搜索和抓取

用对应 DeepSeek 分组的 API Key，选择该 Key 可用的真实模型，在 `tools` 中声明搜索（`web_search`）或抓取（`web_fetch`）。网关在 `/v1/chat/completions`、`/v1/responses` 和 `/v1/messages` 中处理这些联网工具；消息体使用各协议的格式。`deepseek_web_search` 和 `deepseek_read_url` 也是网关识别的工具类型。

例如，向 `POST /v1/chat/completions` 发送以下 JSON，并把 `YOUR_DEEPSEEK_MODEL_ID` 换成该 Key 可用的模型 ID：

```json
{
  "model": "YOUR_DEEPSEEK_MODEL_ID",
  "messages": [{"role": "user", "content": "查找 Vue 的官方文档"}],
  "tools": [{"type": "web_search"}]
}
```

Key 上的「DeepSeek 工具注入」开关只控制是否自动添加搜索和抓取。关闭后仍可显式声明联网工具，也可调用下方独立接口。两种用法都要求分组启用相应工具。对话中按工具用量和模型 Token 分别计费；工具不可用时，对话可能直接返回未联网的回答。

网页抓取失败时，如果工具明确返回 HTTP 404、`not_found_error` 和 `failed to fetch URL`，网关会把这条固定错误作为工具结果交给模型。它只说明抓取失败，不能据此断定网页不存在。同一对话请求内，模型再次请求相同地址时会复用失败结果，仍可搜索或抓取其他地址。失败的抓取不计费，已确认的模型用量和成功工具调用照常结算。

流式和非流式对话都沿用原协议。Chat 的 `server_tool_calls` 和 Responses 的 `web_search_call` 标出 `failed`，Messages 返回配对的 `server_tool_use` 和 `web_fetch_tool_result` 错误块。抓取 404 的失败项使用本次请求生成的调用 ID，不回显原始 ID、目标地址或上游原文。`error` 只包含固定的 `status`、`type` 和 `message`。

## 直接调用工具接口

需要工具结果本身时，直接 `POST /v1/tools/*`，不传 `model`。使用模型广场所列分组的 API Key，发送 `Authorization: Bearer ...`。以下示例中的 `YOUR_MAIN_ORIGIN` 是站点地址，不带 `/v1`，`YOUR_API_KEY` 是该分组的 Key；先把它们设为本地环境变量。独立接口的使用权限取决于 Key 所属分组是否实际提供该工具；广场报价不代表当前 Key 有权限。

| 广场工具 ID | 接口 | 请求字段 |
| --- | --- | --- |
| `deepseek-tools-search` | `POST /v1/tools/search` | JSON：`type` 默认 `text`，可选 `text_to_image` 或 `image_to_image`。`query` 为 1–10000 个 Unicode 字符，以图搜图时可省略；可选 `count`（1–50，默认 10）、`ori_question`（原始问题，1–10000 字符，`null` 视为省略）、`localization`（本地化 IPv4/IPv6 地址，空字符串表示不指定）、`need_content`（布尔值，是否包含网页正文，默认 `false`） |
| `deepseek-tools-fetch` | `POST /v1/tools/fetch` | JSON：`url`，不带凭据的公网 HTTP 或 HTTPS 地址，最多 8192 字节 |
| `deepseek-tools-ocr` | `POST /v1/tools/ocr` | multipart：`file`（最大 100 MiB）和 `purpose=text_recognition` |
| `deepseek-tools-asr` | `POST /v1/tools/asr` | multipart：`file`，16 位 PCM WAV 或 Ogg Opus，最长 120 秒，最大 8 MiB |
| `deepseek-tools-tts` | `POST /v1/tools/tts` | JSON：`text`（最多 10000 个计费字符）；可选 `format`（`wav` 或 `pcm`）、`voice_id`（非空白且最多 128 字节）、`filter_markdown`（布尔值，是否在朗读前去掉 Markdown 格式，默认 `true`） |

搜索：

```sh
curl -X POST "$YOUR_MAIN_ORIGIN/v1/tools/search" \
  -H "Authorization: Bearer $YOUR_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"query":"Vue documentation","count":3,"need_content":true}'
```

### 图片搜索

仍然调用 `POST /v1/tools/search`，不需要模型名、工具注入或额外开关。分组必须提供 Search。以文搜图必须传 `query`，不能传 `image`：

```sh
curl -X POST "$YOUR_MAIN_ORIGIN/v1/tools/search" \
  -H "Authorization: Bearer $YOUR_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"type":"text_to_image","query":"海边的灯塔","count":3,"need_content":true}'
```

以图搜图可以只传图片。把 `YOUR_PUBLIC_IMAGE_URL` 换成可公开访问、不带账号密码的 HTTP 或 HTTPS 图片地址（最多 8192 字符）。网关将图片参数交给搜索服务，不自行下载。示例中的辅助文字和局部区域均可省略：

```json
{
  "type": "image_to_image",
  "image": {
    "url": "YOUR_PUBLIC_IMAGE_URL",
    "region": {"x_min": 0.15, "y_min": 0.10, "x_max": 0.85, "y_max": 0.90}
  },
  "query": "同类建筑",
  "count": 3
}
```

- `image.url`、`image.base64` 二选一。直接传图时用 `"image":{"base64":"YOUR_IMAGE_BASE64"}`，使用标准 Base64，不含换行或 `data:` 前缀。支持 JPEG、PNG、GIF 和 WebP，单边 10–8192 像素，图片最大 32 MiB。Base64 流式校验编码、文件头和尺寸；远程图片和完整图像有效性由搜索服务核验。
- `region` 是相对坐标，范围 0–1；左上角默认 (0, 0)，右下角默认 (1, 1)，宽高必须为正。图片搜索 JSON 请求体上限 48 MiB，仍受网关及反代上限限制。普通网页搜索与 Fetch 仍为 1 MiB。对话托管搜索不接收图片参数。
- `results[].url` 是来源页，`image.url`、`image.thumbnail_url` 和 `image.originurl` 为图片地址，个别字段可能为空。设置 `need_content: true` 后，图片搜索的 `content` 是图文数组而非网页文本。不要向图片链接发送 API Key。
- 图片与文本共用 Search 价格。正常返回多张图片也只结算一次；空数组不收费。图片搜索要求返回类型匹配并有可用图片和来源页；上游退化为网页、回包不完整或结果不明时不按成功结算，不自动重放，收到 `x-should-retry: false` 后请勿自动重试。

### 网页抓取

将 `YOUR_PUBLIC_PAGE` 换成要抓取的公网地址（保留 `https://` 或使用 `http://`）。

```sh
curl -X POST "$YOUR_MAIN_ORIGIN/v1/tools/fetch" \
  -H "Authorization: Bearer $YOUR_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"url":"https://YOUR_PUBLIC_PAGE"}'
```

独立抓取收到任意 HTTP 404 都会返回 HTTP 404 和 `x-should-retry: false`，不换账号，不自动重试，不收抓取费。仅当错误类型和消息明确匹配上述抓取失败时，正文为

```json
{"error":{"type":"not_found_error","message":"failed to fetch URL"}}
```

其他 404（包括接口路径不存在、缺少错误字段、HTML）统一返回 `deepseek_tool_error`。正常的路由拒绝提示 `Fetch returned HTTP 404.`。读取中断、错误正文超限或出站检查无法确认结果时，固定消息会说明结果未知。客户端应停止自动重试。其他工具的 404 处理不变。

管理端的请求错误记录在 `upstream_status_code` 中保留抓取服务实际返回的 HTTP 404，`upstream_error_message` 只写固定分类。明确的抓取失败标为 `fetch_target_failed`，仍归入请求错误。其他 404（含正文不完整）标为 `fetch_http_404`，只确认抓取服务返回了 404，无法据此判断目标网页的状态。上游错误字段不包含目标地址、原始响应或凭据。本地拒绝和未收到 HTTP 响应时，上游状态留空。

OCR：替换为本地 PDF、Word、PowerPoint 或图片文件的路径。`curl -F` 会自动设置 multipart 的 `Content-Type` 和边界。

```sh
curl -X POST "$YOUR_MAIN_ORIGIN/v1/tools/ocr" \
  -H "Authorization: Bearer $YOUR_API_KEY" \
  -F 'file=@document.pdf' \
  -F 'purpose=text_recognition'
```

ASR：替换为本地音频路径。

```sh
curl -X POST "$YOUR_MAIN_ORIGIN/v1/tools/asr" \
  -H "Authorization: Bearer $YOUR_API_KEY" \
  -F 'file=@audio.wav'
```

TTS：成功响应为音频，示例保存为 `speech.wav`。

```sh
curl -X POST "$YOUR_MAIN_ORIGIN/v1/tools/tts" \
  -H "Authorization: Bearer $YOUR_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"text":"Hello","format":"wav","filter_markdown":false}' \
  --fail --output speech.wav
```

完整 Markdown 下载包含本次可见工具的接入说明和请求示例；完整 JSON 的 `tool_integration` 提供对应的接口、内容类型、字段、限制和示例，均不包含实际凭据。

下游做报价展示时，从 `/api/v1/model-plaza` 的各分组 `tool_pricing` 读取工具价格与单位。模型广场下载的 CSV 和 JSON `price_rows` 用 `row_kind: tool` 标识工具行；其中 `model` 列为兼容旧格式保留英文工具 ID，调用时使用 `tool_method` 与 `tool_endpoint`。价格口径见[模型广场参考价与下载](MODEL-PLAZA-PRICING.md)。
