## Main 0.2.124 — 2026-12-22

本版打通管理员使用记录与连接诊断，方便从请求标识追踪一次调用。

### 新增功能

- 管理员可在使用记录顶部粘贴完整请求、客户端或上游标识，跨日期精确查找用量；单笔命中时直接展开明细。
- 连接诊断可按账号名称、编号和实际分组筛选。分组下拉支持搜索，沿用后台排序。
- 请求详情优先展示已核验的用户、账号、分组、输入输出、缓存及费用，支持直接查看对应使用记录。

### 优化改进

- 诊断列表显示上游账号名称与分组标签。返回诊断页面时恢复查询条件、页码与已打开的详情。
- 对缺失、过期或有歧义的关联不推断归属。未更改普通用户页面、采集范围、计费或数据库结构。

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
