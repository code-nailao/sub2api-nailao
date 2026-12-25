## Main 与 Portal 0.2.134 — 2026-12-25

「智商在线」支持按分组选择检测模型，方便对照同一分组中不同模型的历史表现。

### 新增功能

- 管理员可为每个分组选择 `gpt-6.3-astra` 或 `gpt-6-astra`。新建计划默认选择 `gpt-6.3-astra`，已有计划保留原模型。
- 可按模型筛选历史记录。糖果测试通过率按模型分别统计，绘图结果会标明评估是否仅供参考。

### 优化改进

- 切换模型时保留检测间隔、启用状态、限额和历史记录。已排队的检测继续使用原模型，后续手动和自动检测使用新选择。
- 限额变更需要核对时，页面显示检测已暂停。核对后由所属管理员单独恢复。若主站确认原密钥已删除，计划保持停用，待在途任务处理完毕后可归档。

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
