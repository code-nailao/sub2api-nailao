## Main 0.2.121 — 2026-12-20

### 新增功能

- API 密钥可开启智能路由。支持跨平台多选余额分组、拖动和键盘排序。优先匹配原模型，仅在不可用时考虑明确配置的精确别名。已有会话优先复用健康分组，按实际使用的分组计费。
- 管理员可按总充值和累计实际消费排序。累计消费包含今天和全部可查历史，补算未汇总区间，避免明细与归档重复计入。
- 账号测试窗口新增手动能力验证入口。部分图片、音频和工具调用可单项验证，未测项目单独标明。

### 优化改进

- 模型广场、可用渠道、模型详情和客户端清单统一应用分组与渠道限制。首页价格区收到有效的空目录时显示空状态。
- 优化长请求等待首段内容时的流式保活。稳定跨轮次的提示缓存键，兼容入口的前缀缓存可按组启用。
- 优化持续模式的续期、等待和推理强度记录。保留兼容的 HTTP 会话绑定。

### Bug 修复

- 修复部分历史监控汇总缺失、窄屏账号弹窗控件溢出和支付撤单核验未决提示。
- 保护异步图片任务终态，避免重复执行或覆盖已完成结果。Chat 已收到计量证据后不自动重发。音频能力拒绝含义不明时不扩大重试。
- 修复无关连接的远端端口与监听端口相同时，旧实例排空可能被误判的问题。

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
