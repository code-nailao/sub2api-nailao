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
