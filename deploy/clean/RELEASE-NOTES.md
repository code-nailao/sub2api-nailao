## Main 0.2.122 — 2026-12-21

### 新增功能

- 工单和发票管理支持查看申请人的用户名、用户 ID、注册邮箱、总充值和累计实际消费，可复制邮箱或直接打开对应的用户资料。
- 发票可标记为已交财务，支持先登记号码再交付原件。已交付的发票可填写原因后重新处理，保留交付历史，沿用原有扣费和已占用的订单额度。
- 发票原件支持逐份下载、全部下载和 ZIP 打包。管理员可另附最多三张 JPG 或 PNG 图片，每张不超过 25 MiB。图片不能代替 PDF、OFD 或 XML 原件。

### 优化改进

- 发票申请人可查看当前进度。重新处理后，旧版附件仅供管理员查阅，补充图片不会重复触发交付通知。
- 工单和发票列表支持按申请人资料查找。较大的发票图片在打开预览时加载，减少详情页初次打开时的流量。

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
