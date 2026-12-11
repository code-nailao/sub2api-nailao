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
