## Main 0.2.115 — 2026-12-17

### 新增功能

- 工单可选填联系方式，并按问题分类补充时间、模型或订单信息。新建和公开回复支持选择、粘贴和拖放图片，管理员内部备注与公开对话分开。
- 工单与渠道状态页共用厂商官方状态看板。管理员可配置链接、同步方式、排序和可见性，同一平台支持多个独立入口。

### 优化改进

- 工单主题和分类分行展示，长描述支持展开全文。上传失败保留草稿，重试相同带图提交会复用原提交标识。
- 状态页编辑与确认弹窗使用统一过渡，支持键盘和减少动态效果。

### 更新提示

- 本版仅发布主站。新增工单扩展字段、附件和提交回执表，兼容历史工单。
- 工单图片复用私有对象存储，未配置时仍支持文字工单。厂商状态页需要管理员配置并启用，本站渠道监控独立运行。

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
