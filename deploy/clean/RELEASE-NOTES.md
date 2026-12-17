## Main 0.2.119 — 2026-12-18

开票前可以查看本次申请的最低金额，合并多笔订单也能达到门槛。

### 新增功能

- 管理员可在「开票设置 → 开票规则」调整或关闭最低开票金额，原有费率不变。
- 按本次申请合计判断，达到下限即可提交。金额不足时会显示差额，可继续合并订单。已提交的申请不受影响。

### 兼容性与体验

- 同步原版 v0.2.30，改善非流式断连结算、调度兼容性、拒答事件转换和用量筛选，修正支付结果页标题。
- 保留本站请求档位和计费约束。视频读取桥接默认关闭。
- 常规部署检查在 Linux 运行，原生容器测试按改动范围触发。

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
