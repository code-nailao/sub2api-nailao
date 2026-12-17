## Main 0.2.116 — 2026-12-17

### 新增功能

- 发票和工单可分别开启、暂停受理或关闭用户入口。暂停期间，用户仍可查看已有开票记录、下载原件和继续工单对话。
- 开票管理支持配置主体类型、项目、票种、税率和独立扣费率，提供费用试算。用户可在预览中切换和编辑常用抬头，接收邮箱可选。
- 开票按核验的实收本金计算，赠送部分不计入。开票费单独列示，用户确认后才从余额扣除，驳回原额退回。余额明细可查看对应扣退记录。

### 优化改进

- 精简模型、分组和端点分布表。个人使用记录直接显示名称，管理端使用记录保留明细展开操作。
- 对已收费的待审申请提供账号删除保护。缺少退费回执时提示核对，避免误报退款成功。

### Bug 修复

- 修复无响应标识的无状态流在工具名称还原、命名空间转换或并行调用乱序时可能误报失败的问题。
- 流结束校验能区分网关校验失败和上游实际响应状态。继续拦截真实内容冲突，保留已有计量及多轮续接规则。

### 更新提示

- 本版仅发布主站。保留现有开票记录和支持入口，未配置规则时沿用普通发票流程，不收开票费。
- 启用收费前需核对实际交易及收费条件。若需回退，先暂停相关写入并核对待处理申请与扣退记录。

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
