# 接入 DeepSeek 工具

`GET /v1/models` 用于发现可供客户端选择的模型，不再返回 `deepseek-tools-*` 工具条目。模型广场继续列出这些工具的英文 ID、固定价格和适用分组。下游应把它们当作独立的工具能力，不要放进模型选择器，也不要用作对话请求的 `model`。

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

## 直接调用工具接口

需要工具结果本身时，直接 `POST /v1/tools/*`，不传 `model`。使用模型广场所列分组的 API Key，发送 `Authorization: Bearer ...`。以下示例中的 `YOUR_MAIN_ORIGIN` 是站点地址，不带 `/v1`，`YOUR_API_KEY` 是该分组的 Key；先把它们设为本地环境变量。独立接口的使用权限取决于 Key 所属分组是否实际提供该工具；广场报价不代表当前 Key 有权限。

| 广场工具 ID | 接口 | 请求字段 |
| --- | --- | --- |
| `deepseek-tools-search` | `POST /v1/tools/search` | JSON：`query`（1–128 字符）；可选 `count`（1–50，默认 10）、`ori_question`（原始问题，1–128 字符，`null` 视为省略）、`localization`（本地化 IPv4/IPv6 地址，空字符串表示不指定）、`need_content`（布尔值，是否包含网页正文，默认 `false`） |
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

网页抓取：将 `YOUR_PUBLIC_PAGE` 换成要抓取的公网地址（保留 `https://` 或使用 `http://`）。

```sh
curl -X POST "$YOUR_MAIN_ORIGIN/v1/tools/fetch" \
  -H "Authorization: Bearer $YOUR_API_KEY" \
  -H 'Content-Type: application/json' \
  -d '{"url":"https://YOUR_PUBLIC_PAGE"}'
```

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
