# Claude 分组的 OpenAI 前缀缓存

客户端用现有分组 Key 调用 `POST /v1/chat/completions` 或 `POST /v1/responses`，网关向 Anthropic Messages 上游提交可复用的提示前缀。同步和流式沿用同一套转换和计费。缓存由上游管理，每轮都会发送模型请求，网关不存储或复用模型回答。

## 启用和退出

在 `gateway.claude_openai_cache_group_ids` 中填写需要启用的分组 ID，使用 YAML 正整数列表。环境变量 `GATEWAY_CLAUDE_OPENAI_CACHE_GROUP_IDS` 接受逗号分隔的十进制正整数，非空时覆盖文件。空列表是默认值。移除环境覆盖并恢复空列表，重新加载服务后恢复原有行为。

要求 Key 的绑定分组和本次调度分组相同，且在启用名单内。分组和实际账号均为 Anthropic，账号类型为 API Key，按映射后的 Claude 模型判定。共用账号的其他分组不受影响。原生 Messages 仍使用原有缓存策略。试点以外的 Chat 保留原有顶层自动缓存，Responses 保留原样。

普通公开分组也可以启用。原有分组绑定、访问权限、模型白名单和控制台可见性不变，无需数据库迁移。仅预热请求（`prompt_cache_options.prewarm` 为 `true`）在本增强路径返回 400，避免误发普通生成请求。

## 缓存与费用

- 保持工具声明、系统提示和历史内容的顺序及文本稳定。网关通常在最后一个可缓存工具、系统提示末尾、倒数第二条用户消息和当前可缓存消息末尾设置断点。跳过空白文本、空媒体、思考块和延迟工具。通过命名空间、`additional_tools` 和 `tool_search_output` 加入的工具也适用。总数最多四个。
- 首轮采用长系统模板，只有一个简短的纯文本问题且没有显式断点时，网关仅在系统提示末尾标记。这样缓存前缀包含工具和固定模板，替换问题不会改变它。此规则要求系统文本至少 16 KiB，问题至多 2 KiB，均按解码后的 UTF-8 字节数判断。实际缓存门槛和命中由上游决定。
- 请求顶层 `cache_control` 为 `false`、`null` 或兼容选项 `prompt_cache_options.enabled` 为 `false` 时，整个请求关闭缓存。关闭优先于其他标记和 Key 强制时长。显式 `ephemeral` 顶层标记代替末尾自动断点。消息、内容块或工具显式指定 `cache_control` 为 `false` 或 `null` 时停止自动补点，保留其他显式位置。断点作用于整个前缀。如需禁止写入整个请求，应使用顶层关闭选项。
- `prompt_cache_options.mode` 为 `explicit` 时只使用显式断点。`prompt_cache_breakpoint.mode` 为 `explicit` 时，保留系统和开发者文本、用户输入、Chat 助手文本及 Responses 助手 `input_text` 上的有效断点。工具结果仅能在整个结果末尾标记，转换后放在外层 `tool_result`。支持工具定义、消息、内容块、工具调用和工具结果上的 `cache_control` 对象，类型为 `ephemeral`。显式位置优先占用断点名额，超限沿用 Messages 原有裁剪顺序。
- 默认时长为 `5m`。客户端可用 `prompt_cache_options.ttl` 或优先级更高的顶层 `cache_control.ttl` 指定 `5m` 或 `1h`，单个断点可以指定时长。按工具、系统、消息顺序，较长时长必须在前，沿用现有顺序校正规则。Key 强制 `5m` 或 `1h` 时按已有优先级统一改写，Key 的「关闭（不注入）」只关闭自动注入，保留有效的客户端显式设置。OpenAI 的 `30m` 和 `12h` 不直接映射到 Claude 时长，使用默认 `5m` 或已指定的 Claude 时长。最终时长及实际命中由上游决定。
- 续轮需要带上先前的消息和回答。仅传 `previous_response_id` 无法在这里恢复历史。

## 用量与结算

| 客户端入口 | 上游缓存读取 | 上游缓存写入 |
| --- | --- | --- |
| Chat Completions | `usage.prompt_tokens_details.cached_tokens` | `usage.prompt_tokens_details.cache_creation_tokens` |
| Responses | `usage.input_tokens_details.cached_tokens` | `usage.cache_creation_input_tokens` |

流式请求读取终态用量。输入总数包含普通输入、缓存读取和缓存写入，结算按原有独立分项计价。首次写入可能产生费用。相同输入仍会逐次转发，缺失的缓存用量不按断点数或请求相似度推算。

两个入口继续使用原有的流结束判定和用量上报逻辑。上游在消息开始后提前断开时，向客户端报告失败，已确认用量沿用原有结算路径。客户端中途断开后，网关继续在原有限时内读取上游用量。流内明确错误按现有错误规则处理。缓存策略不增加重试。

## 离线验证

在 `backend/` 下使用已缓存的 Go 工具链和依赖运行定向单测。

```sh
GOPROXY=off go test -mod=readonly -tags=unit -p 3 ./internal/config ./internal/pkg/apicompat ./internal/service ./internal/handler ./internal/server/middleware -run 'ClaudeOpenAICache|ToAnthropicCacheBreakpoints|ChatToClaudeCacheBreakpoints|AnthropicKeyCacheTTL|GatewayCompatibilityHandlers|GroupModelAllowlist|UserCanBindGroup|GroupVisibility|FilterPlazaVisibleGroups'
```

测试检查实际转换后的出站请求体，使用合成 SSE 和内存仓库比对客户端用量、用量日志与余额扣费指令。覆盖固定模板换题、追加历史、重复请求下的写入、命中和未命中、稀疏用量、断流、报错和显式关闭。离线结果不能证明真实上游的命中率、节省比例或数据库持久化效果。
