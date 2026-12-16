## Main / Portal 0.2.114 — 2026-12-16

### 新增功能

- 增加工单收件箱和个人工单，支持认领、公开回复、内部备注、已读和重开。
- 发票中心支持保存常用抬头、合并申请和管理端登记线下处理结果。开票按已核实的人民币实收计算，赠送不计入。已申请或已开票的在线订单受退款互斥保护。
- 管理员可为已有线下入账登记收款凭证，区分实收和赠送，登记不会重复加余额。
- 可单独关闭站长推荐，保留分组及标签配置。

### 优化改进

- 主站与 Portal 共用主题和组件，保留现有首页。控制台切页复用侧栏与顶栏，按需加载语言资源及设置页签。
- 优化管理员渠道监控的卡片间距、窄屏表单和票据列表的选择稳定性。

### 更新提示

- 包含新增数据表和索引。管理端仅登记线下开票结果，暂不提供自动开票、发送邮件或红冲。回退旧版前需核对在途申请及退款。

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
