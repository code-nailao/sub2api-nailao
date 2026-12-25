## Main 与 Portal 0.2.135 — 2026-12-26

工具价格支持按分组设置，模型广场可直接查看适用单价和调用方式。

### 新增功能

- 管理员可为搜索、网页抓取、文档识别、语音识别和语音合成设置基准价。个人专属倍率优先于分组倍率，已有固定价仅在主动转换并保存后切换。

### 优化改进

- 主站与首页的模型广场分开说明调用方式和计费规则。点开「工具 ID」旁的问号可查看填写提示，下载的价目说明同步更新。
- 用量明细展示按倍率计费的工具实付和适用倍率。请求开始时确认的报价在多轮对话和结算恢复时保持不变。

### Bug 修复

- 独立网页抓取返回 HTTP 404 时停止重试和换号，失败的抓取不收费。对话中明确抓取失败后，同一请求不会重复抓取该地址，仍可搜索或抓取其他地址。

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
