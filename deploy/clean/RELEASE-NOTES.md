## Main 0.2.118 — 2026-12-18

开票时可以自填本次金额，未使用的额度保留到下次。

### 新增功能

- 支持合并多笔订单和分次开票。提交前可以展开关联订单，核对每笔分配金额和申请后剩余额度。赠送部分不计入可开票本金。
- 发票管理新增「订单额度」，支持按订单号或用户邮箱查询每笔实收、已开、待审与剩余金额。
- 同一开票项目支持多档费率。管理员可以复制规则增加选项，也可设置单档普票是否展示票面税率。

### 优化改进

- 推荐普票排在首位。开票预览同步展示本次费用和扣后余额，驳回仅释放本次占用并退回对应费用。
- 开票设置切换页签时保留草稿和滚动位置，展开关联订单时保持表单宽度稳定。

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
