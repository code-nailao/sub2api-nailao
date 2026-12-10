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
