## Main 0.2.127 — 2026-12-23

创建密钥时更容易切换分组，选择前就能看到近期的倍率变化。

### 新增功能

- 新建分组在 24 小时内标记为 NEW。基础倍率调整后，48 小时内显示最近一次涨跌差额，悬停或轻触可查看调整前后的倍率和时间。只记录升级后的真实调价，专属倍率和订阅分组不展示基础调价。
- 新建或编辑 MiniMax API Key 账号时可开启「透传请求体」。默认关闭。开启后，同协议请求保留显式模型参数和输出上限；跨协议仍会转换，上游不支持的参数可能被拒绝。

### 优化改进

- 创建密钥时，「推荐 / 全部分组」切换移到厂商说明下方、分组选择前。创建、编辑、智能路由和快捷换组统一显示组名与倍率，长名称在窄屏下自动换行。
- 刷新密钥列表时同步更新个人倍率。键盘选择分组时，列表滚动不再让静止的鼠标改变回车目标。

### Bug 修复

- DeepSeek 搜索、抓取、OCR、ASR 和 TTS 工具采购单价可输入并回显最多十位小数，保留空值与零的区别，不改变用户售价和结算精度。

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
