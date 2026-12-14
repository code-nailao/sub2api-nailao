## Main 0.2.111 — 2026-12-15

本次更新修复 Codex 在命令执行后中断的问题，并保留 GPT-6.3 Astra 持续模式的原始请求参数。

### Bug 修复

- 修复上游整轮未提供响应 ID 时，Codex 可能在命令执行后提示 `failed to parse ResponseCompleted: missing field id` 的问题。对于明确关闭存储的 Codex 请求，网关核对已完成的文本、函数或自定义工具调用后，允许客户端携带完整历史继续，下一轮输入可能增加。
- 修复响应 ID 冲突或输出不完整时，Codex 可能重复提交同一轮的问题。网关明确报告无法确认的结果，不代替客户端重放。
- 修复 WebSocket 转 HTTP 时，Codex 的空输入连接预热可能触发额外生成请求和重连的问题。
- 修复 GPT-6.3 Astra 持续模式下自动替换 `disabled`、添加时钟工具导致的兼容问题。保留分组限制，只有明确收到执行前拒绝并能安全改派时才尝试同组兼容账号，否则提示当前线路不支持。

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
