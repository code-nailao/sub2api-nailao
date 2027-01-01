# Sources 干净发布脚本

本目录负责把主站（Main）与 Portal 打包成一次可复核的发布：先在 CI 中构建并封存制品，再在同一源码提交的原生 push CI 通过后发布固定版本镜像与 GitHub Release 资产。不会推送浮动标签、不会提升为 Latest、不会切流或部署。

仓库名与镜像仓库只从仓库根目录的 `.sources-identity.json` 读取（`scripts/sources_baseline.py` 的 `load_identity()`）；上游基线从 `.upstream-sub2api` 读取（`load_baseline()`）。发布工作流在开始时核对 `github.repository` 与身份文件一致，不一致直接失败。

## 脚本

| 文件 | 作用 |
| --- | --- |
| `build.sh` | 要求干净工作树；安装锁定依赖并构建前端与 Portal 前端，运行扩展模块测试、核心一致性与边界检查、本目录单元测试，编译 Main/Portal 二进制，生成 `core-source.tar.gz` 和记录全部文件哈希的 `build-manifest.json`。 |
| [`preflight.py`](PREFLIGHT.md) | 从本地固定提交建立独立快照，并行运行后端静态检查、公开树、核心差异登记和扩展边界检查。 |
| `verify_bundle.py` | 按 `build-manifest.json` 校验源码提交、指定的版本和上游基线，单次遍历核对文件集合，拒绝符号链接和特殊文件，逐文件计算哈希。 |
| `build_context.py` | 生成内容确定的 Docker 构建上下文 tar（固定属主与时间戳）。 |
| `ci_gate.py` | 等待并确认同一仓库、同一提交主线最新一次 `push` 触发的 CI 和 Security Scan 均完成且成功，输出 CI 回执。PR 运行不算数。 |
| `publish.py` / `publish.sh` | 只接受成功的原生 push CI 回执；预检所有标签后，用 buildx 推送 `v<版本>` 固定标签并回读注册表摘要。已存在但无原始回执的标签一律拒绝覆盖；部分发布只能用原始回执续传。 |
| `release_assets.py` | 创建或核对非 Latest 的 GitHub Release，只补传缺失资产（`build-manifest.json`、`release-images.json`、`core-source.tar.gz`），已有资产不同则停止，上传后全部回读校验。 |
| `version_audit.py` | 观察固定版本的公开标签、提交、Release 清单与注册表摘要，输出单条 JSON。 |
| `audit_gate.py` | 区分“依赖审计完成”与“审计因网络/仓库错误未完成”，后者不视为通过。 |
| `test_*.py` | 以上脚本的单元测试，不访问网络或注册表。 |

发布范围（仅 Main 或 Main + Portal）由 `.github/release-tools/clean_components.py` 按版本选择，它包装本目录的 `publish.py` 与 `release_assets.py`。

## 顺序

1. **构建**：`scripts/sources_release/build.sh <新输出目录>`，产出制品并上传为 CI artifact。
2. **校验**：`python3 scripts/sources_release/verify_bundle.py <制品目录> --sha <提交>`，发布前必须再次通过。
3. **CI 门禁**：`python3 scripts/sources_release/ci_gate.py --sha <提交> --output ci-receipt.json`。
4. **发布镜像**：`clean_components.py images ...`（内部调用 `publish.py`），生成 `published-images.json`。
5. **发布资产**：`clean_components.py assets ...`（内部调用 `release_assets.py`）。

以上步骤由 `.github/workflows/release.yml` 在推送 `v*` 标签或手动触发时执行；手动触发默认是 dry run，只构建与校验。

本地只需运行测试：

```sh
python3 -m unittest discover -s scripts/sources_release -p 'test_*.py'
```

## Main 版本候选构建

主线版本更新时，`release-candidate.yml` 独立运行同一份完整构建和制品校验，不等待主线测试结束。手动运行只用于演练，不能作为发布来源。构建逐段输出耗时，清单保留构建运行身份、固定工具链、组件范围和版本。只发布 Main 镜像仍需生成完整交付包。候选任务无发布权限，不能创建标签、推送镜像或切换生产流量。


### 候选包核验与回退

- 仓库变量 `CI_CANDIDATE_POLICY` 默认只观察，不替换正式构建。先手动构建候选，再在同一不可变源码上运行发布工作流的只构建模式。将两次运行编号分别填入候选工作流的 `candidate_run` 与 `reference_run`，比对全部文件哈希与来源；演练不执行下载的代码，不产生发布凭证。
- 启用复用后，首次正式发布只能选取同仓 main push、同一 SHA 的唯一成功候选运行及精确尝试。核验制品标识与归档摘要，严格解包，校验完整文件清单、工具链、上游基线和组件范围；发布前再次检查候选、标签与两套主线门禁。构建清单里的运行编号指实际构建者，不能替换成标签发布运行编号。
- 已知候选尚未完成时等待。没有该运行或制品明确过期可走常规构建；失败、歧义、身份或摘要不符必须停止调查。部分发布重试只能使用原发布运行保存的制品与部分回执，不能切换候选或重建。关闭新复用路径不放宽发布门禁。

### 部分发布恢复

显式传入 `resume_run_id`，使用原发布运行封存的制品及回执，并核对源提交、固定版本、构建清单摘要和组件范围。仍需通过该提交的主线 CI 与安全扫描。

镜像已推送但回执尚未保存时，从同一原发布产物内按组件读取构建器摘要。只有注册表中的固定标签与该摘要一致，才确认该镜像的回执并跳过构建。摘要缺失且固定标签已存在、摘要损坏、标签消失或摘要不符时停止。原作业若未完成产物上传，应先核对发布现场，固定标签不允许覆盖。

### 离线预检已解包的制品

候选包到手后可在等待主线检查期间运行。用待发布提交的干净工作树提供校验脚本和上游基线，从独立确认的发布计划取得完整提交和版本，版本不带 `v`。

```sh
python3 -B scripts/sources_release/verify_bundle.py "$BUNDLE_DIR" --sha "$EXPECTED_SHA" --version "$EXPECTED_VERSION"
```

使用静止、独占的本地目录。提交、版本或基线不符时在遍历制品前失败。匹配后检查完整文件集合及逐文件哈希。失败时停止使用该包，核对来源后重新预检。此检查不证明清单来源，不产生发布凭证。正式流程仍须独立核对候选来源、制品、主线 CI 和安全扫描，并按部署规范执行回退演练、守护和排空。

## 主站固定版本巡检

在 Linux 或 macOS 上运行，或从 main 手动启动 GitHub Actions 的「Main release version audit」并填写固定版本：

```sh
python3 -B scripts/sources_release/version_audit.py v0.2.100
```

文件和组件范围从标签所指的提交读取。两个小型 JSON 清单会下载并核对各自的公开摘要；源码包只比对资产元数据中的摘要，镜像只读固定标签的注册表摘要。若提供 `GH_TOKEN`，只用于读取 Actions 元数据，Release 和资产使用匿名请求。每次只查一个明确版本，限制请求次数、响应大小和总时长。巡检没有定时触发，也不作为发布门禁。

输出是一条固定结构的 JSON。用 `state` 和 `reason` 区分：

| 状态 | 依据 |
| --- | --- |
| `consistent` | 标签、VERSION、发布清单、必要资产和组件镜像摘要均一致 |
| `prepared` | 固定标签提交或当前 main 提交的 VERSION 匹配，精确候选作业已成功且留有制品元数据 |
| `publishing` | 公开发布证据尚不齐全，能确认同一标签、同一提交的 push 发布作业仍在运行 |
| `missing` | 可用的公开查询确认缺失，并在适用时列出缺失的资产或镜像组件 |
| `drift` | 已取得的证据互相冲突 |
| `unavailable` | 查询失败、超限、响应不完整或缺少可验证摘要，无法作出判断 |

候选只核对作业和制品元数据，不下载候选包。已发布清单中的候选来源核对通过时标为 `recorded`，不要求原候选产物仍在保留期内。固定标签尚不存在时，只能核对当前 main 提交；未能从公开元数据确认手动发布作业的输入时，不推断该作业正在发布。巡检只报告该次可核对的公开证据，不访问部署环境。
