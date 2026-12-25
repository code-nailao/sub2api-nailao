## Main 0.2.133 — 2026-12-25

本次更新加入团队协作和账号运营功能，方便按请求查用量，也让账号切组更快。

### 新增功能

- 团队可邀请成员、分配角色和周期额度，使用团队密钥与共享钱包，并单独查看和导出团队用量。
- 用户和管理员可按完整请求 ID 或前缀查找用量，管理员还可从诊断详情直达关联记录。
- 管理员可登记站点与资产、配置账号通知、设置分组自动化策略并巡检凭证健康。自动操作默认关闭，原有余额入口保留。

### 优化改进

- 同步上游 v0.2.32，更新模型预设和别名价格匹配，账号连接测试会检查实际文本和最终状态。
- 切换分组后先显示账号列表，探针摘要与运行指标分别加载、独立重试。隐藏指标列后不再查询指标。
- 账号通知页切换页签时保留滚动位置，搜索分组和题库时选择面板高度更稳定。

### Bug 修复

- 修复保存通行密钥（Passkey）设置时可能覆盖其他登录策略的问题。若设置已保存但刷新失败，页面只重新读取。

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
