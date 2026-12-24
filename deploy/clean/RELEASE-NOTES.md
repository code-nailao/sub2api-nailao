## Main 0.2.129 — 2026-12-24

### 新增功能

- 管理员可按分组多选、勾选账号或全部 OpenAI 账号批量维护模型探针，支持单独调整检测间隔、启停和自动隔离。跨组账号自动去重，应用前可预览范围与预计用量。
- 可按分组分别排除探针或隐藏账号指标。保留已有计划及待核对入口，不会自动停止检测或改变调度。

### 优化改进

- 账号速度按成功文本流的总输出与总耗时计算，包含首字等待。改善指标加载与数据时效提示。
- 精简探针操作的重复确认。混选其他平台账号时不再显示批量设置探针入口。

### Bug 修复

- 修复额外计时事件、空音频结束标记、空白占位行及答案首尾不可见字符导致的探针误判。
- 明确的上游报错和无法判分的格式异常显示具体原因，不计答错，不再暂停检测。提交后超时或断流未收到可信结果时仍暂停待核对，不自动重发。历史待核对记录保留。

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
