## Main 0.2.157 — 2026-12-31

### 新增功能

- 个人和管理员可按完整请求 ID 定位已结算记录，查看命中依据。能够确认归属时，还可通过响应 ID 或消息 ID 查找。历史覆盖受记录留存和证据范围限制。
- 实时用量展示等待、输出和结算进度。连接诊断可直接跳转到对应使用记录。检测到实时数据缺失或覆盖不完整时显示提示。

### 优化改进

- 使用记录按页读取展示字段和关联名称，优化精确查询和同一身份下重叠的模型筛选。保留明细、统计及完整导出，修正导出条件和窄屏查询提示。
- 优化流式转发和透传，在同一次上游尝试内复用已核验的相同标识。保留冲突、失败和中断判断，完善托管搜索的用量凭证。
- 管理端按身份隔离实时读取，避免旧式管理密钥继承其他查询的等待时间。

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
