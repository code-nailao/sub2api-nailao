## Main 0.2.101 — 2026-12-11

分组可强制使用标准档位，避免客户端的加速参数改变请求档位和费用。

### 新增功能

- 分组的「上游服务档位策略」新增「强制使用标准」，新建和编辑分组均可设置。选择后，新请求固定使用标准档，不受客户端 Fast / Ultrafast、旧强制开关或全局升档规则影响；全局对标准请求的拒绝规则仍生效。
- 强制标准与按 Key 选择加速档互斥，已登记为固定加速档的上游凭据不参与标准请求。标准价格和分组倍率保持不变，账单记录实际转发档位。

### 使用说明

- 已有分组设置保持不变。保存后新请求生效，已建立的 WebSocket 会话需重连。
- 先完成新版发布与旧接流退役，再启用此选项；回滚到不支持此策略的旧版前，应先恢复相关分组原策略及旧档位开关。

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
