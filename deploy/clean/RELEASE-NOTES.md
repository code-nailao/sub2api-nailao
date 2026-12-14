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

---

# Sub2API (nailao fork) release

This release is built from the tagged commit of [code-nailao/sub2api-nailao](https://github.com/code-nailao/sub2api-nailao), a fork of [Wei-Shaw/sub2api](https://github.com/Wei-Shaw/sub2api) distributed under the LGPL-3.0. Changes since the previous release are listed in the commit history between the two tags.

## Contents

- **Main image**: the Sub2API server binary and its resources, layered on the pinned upstream runtime image.
- **Portal image**: the companion portal service, published together with Main when it changed.
- **Release assets**:
  - `release-images.json`: for each image, the repository, tag, `sha256` digest, platform and source commit.
  - `build-manifest.json`: SHA-256 hashes of every build input and output, including the static web assets.
  - `core-source.tar.gz`: the complete source of the tagged commit.

Images are published only under a fixed version tag and are never promoted to a floating tag. This release is not marked Latest; publishing it does not deploy it anywhere.

## Verifying an image

Always pull and deploy by digest, never by tag:

```bash
gh release download <tag> --repo code-nailao/sub2api-nailao --pattern release-images.json
jq -r '.images[] | "\(.repository)@\(.digest)"' release-images.json
docker pull ghcr.io/<owner>/<image>@sha256:<digest>
docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' ghcr.io/<owner>/<image>@sha256:<digest>
```

The printed revision must equal `source_commit` in `release-images.json` and the commit the release tag points to. `sha256sum core-source.tar.gz` and the hashes in `build-manifest.json` let you compare the published artifacts with a local build of the same commit.
