## Main 0.2.128 — 2026-12-24

管理员可在账号列表查看实际运行指标，按需启用模型探针，识别连续答错的账号并保留分组可用线路。

### 新增功能

- OpenAI 账号新增平均输出速度、缓存占比、近 5 分钟与 24 小时错误率、疑似集中输出等指标。点击名称下的最近检测结果，可查看题目、实测回答和耗时。
- 支持自建题库、手动检测和定时计划。多选题库时轮换题库、库内随机抽题，每次只发一道题，标准答案由本站比对。检测计划默认关闭。
- 可选自动隔离：连续答错两次后仅作组内保底，连续答对三次后恢复优先调度。请求异常不算答错，结果不明时暂停待核对，不自动重发。

### 优化改进

- 系统设置支持配置模型探针默认值。批量设置可先预览再一次确认，大批量自动拆分，中断后可单独核对剩余账号；已有计划只调整间隔，保留模型、题库与启停状态。

### Bug 修复

- 修复 Claude Opus 5.6 和 Sonnet 5.6 账号连接测试因携带不支持的采样参数而失败的问题，不改变用户请求。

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
