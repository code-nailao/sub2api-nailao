## Main / Portal 0.2.159 — 2027-01-01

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
