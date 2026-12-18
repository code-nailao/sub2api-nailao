## Main 0.2.120 — 2026-12-18

### 新增功能

- 「我的订单」新增余额流水，按日汇总余额消费，分列充值、赠送、返利转入、开票费及退回，支持查看关联记录。
- 「邀请返利」支持逐笔查询，也可从邀请记录查看特定被邀请人的返利明细。
- 管理员用户列表显示总充值与累计实际消费。点击用户名可直接查看该用户的使用记录。
- 管理员可从使用记录、运维错误详情或「运营中心 → 请求诊断 → 连接诊断」查看已有用量、错误事件和抽样计时。详细采样覆盖 HTTP Responses，包含零输出信号，缺失阶段标记为未采集。

### 优化改进

- 管理员侧栏保留核心管理，按运营中心、商业与计费、安全与生态、我的账户组织其余入口。
- 修复订单记录切换时的滚动回弹和窄屏工具栏跳动。调整金额展示精度，计费规则不变。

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
