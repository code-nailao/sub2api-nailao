## Main 0.2.102 — 2026-12-11

分组和账号可按需限制非流式请求，默认保持支持。

### 新增功能

- 分组与账号新增默认关闭的「不支持非流式请求」开关。分组开启后直接拒绝非流式请求；分组未限制时，自动跳过不支持的账号，在同组选择其他合适账号。
- 无支持账号时返回「当前分组暂无支持非流式请求的账号」；分组主动限制时返回「当前分组不支持非流式请求」。流式请求不受影响，支持账号暂时忙碌时仍返回原有可重试错误。

### 使用说明

- 现有和新建分组默认支持非流式，不需要批量调整；省略 `stream` 与 `stream=false` 均按非流式处理。
- 完成新版发布及旧接流实例退役后，再对需要限制的分组或账号开启开关。普通上游报错不会自动改变能力配置或新增重试。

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
