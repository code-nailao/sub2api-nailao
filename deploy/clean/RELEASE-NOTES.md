## Main / Portal 0.2.106 — 2026-12-13

### 新增功能

- 控制台可用快捷键搜索有权限的页面、切换外观。侧栏底部的账户菜单可调整配色、深浅模式和语言。
- 新增潮汐蓝和墨黑配色。管理员可预览并设置站点圆角，调整「充值与账单」的菜单顺序。

### 优化改进

- 仪表盘联动用量趋势和模型排行，活动点阵随可用宽度展示。用户使用记录默认打开明细，图表集中在「用量分析」。
- 优化密钥接入、订单查询和移动端模型广场。模型名称、复制按钮、价格和分组可在同一张卡片查看。
- 账号管理区分「更新所选」与「按筛选更新」。移动端收起次要操作，批量编辑弹窗提示更新范围。

### Bug 修复

- 修复侧栏搜索开关和批量选择引起的页面跳动、窄屏菜单越界，以及部分深色主题下选中标记难以辨认的问题。
- 修复无监控数据时显示正常状态的问题。优化现有首页刷新时的加载占位，加载失败后可重试。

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
