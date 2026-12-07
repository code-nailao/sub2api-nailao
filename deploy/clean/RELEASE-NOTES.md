## Main / Portal 0.2.93 — 2026-12-07

本版补齐上游钱包的查看与管理，完善支付停收和旧单核验，并同步 Sub2API v0.2.28。

### 新增功能

- 管理后台新增上游余额总览。支持按分组和调用状态筛选、设置消耗统计时段及缺口目标，并在总览中修改显示名、管理共享钱包。Sub 余额可使用独立查询 Key，不影响模型调用配置。
- 后台订单支持按全部 USDT 或指定网络筛选，停收后仍可查询历史订单。
- 支持暂停支付实例或单条 USDT 网络接收新单。收银台、报价和建单采用同一停收规则，旧单继续按原配置核验和履约。

### 优化改进

- 首页内容编辑器说明报价的取数、分组筛选和备用价格表行为。
- 发布监控按实际路由和容器端点核对状态，减少已退役实例和旧探测记录的重复告警，并明确提示未确认的路由及共享别名冲突。

### Bug 修复

- 独立搜索和语音合成支持合法可选字段，按请求保留显式关闭选项。
- 修复工作台和画布重载后，上一轮迟到响应可能覆盖当前连接结果的问题。
- 修复账号列表在缺少路由上下文时无法打开深链接的问题，并升级前端国际化依赖。
- 修复切流前暂停、预备失败和手动回滚中断时可能丢失恢复状态或覆盖诊断的问题；保护可回滚实例，避免将容器内部的 Web 服务进程误判为宿主退役阻塞。

### 兼容性说明

- 同步上游 v0.2.28。自定义 Key 格式错误或冲突统一返回 `400 API_KEY_UNAVAILABLE`；WebSocket 无法恢复的历史链路将明确报错，客户端需提供完整上下文。
- Chat Completions 转 Anthropic API Key 默认采用上游自动缓存；客户端可传 `cache_control: false` 或 `null` 关闭。本仓库的 Key「关闭（不注入）」设置继续阻止默认注入，显式客户端缓存设置保留。
- 普通支付流程允许确认支付成功的过期订单恢复；严格核验的支付渠道仍保留原凭证核验和迟到款审核，不扩大自动入账范围。
- 上游模型或支付结果未知时不自动重放；历史余额、权益、任务与账本保持兼容。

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
