## Main / Portal 0.2.114 — 2026-12-16

### 新增功能

- 工单支持认领、公开回复、内部备注、已读和重开。管理员可设置每人每天的新建上限。
- 通知分为站点公告和站内消息。管理员可查看待处理工单和开票申请，用户可跟进回复和发票进度。
- 发票中心支持复用抬头、合并申请和下载本人发票原件。管理员线下开具后，可登记发票号码并上传 PDF、OFD 或 XML 文件。
- 管理员加余额时可同时标明赠送部分。开票额度按已核实的实收计算，赠送不计入。已申请或已开票的在线订单受退款互斥保护。
- 站长推荐可单独关闭，原有分组和标签配置会保留。

### 优化改进

- 主站与 Portal 共用主题和组件，保留现有首页和熟悉的侧栏图标。控制台切页时保留侧栏与顶栏，按需加载语言资源和设置页签。
- 个人仪表盘概览和活动日历复用历史统计，回访时先展示已有结果。加载失败的区块可单独重试。
- 优化渠道监控的卡片间距、窄屏表单、弹窗过渡和列表选择，减少切换时的页面跳动。
- 企业抬头直接展示全部资料，注册地址可换行，保存抬头时邮箱选填。

### 更新提示

- 本版只新增表和索引。个人用量历史由后台分批汇总，未覆盖时段仍读取明细。回退前需核对在途开票申请和退款。
- 发票原件和归档使用已有私有对象存储的独立前缀。启用前请核对存储配置。本版未接入自动开票、邮件投递或红冲。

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
