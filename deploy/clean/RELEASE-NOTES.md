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
