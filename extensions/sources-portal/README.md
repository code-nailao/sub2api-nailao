# Sources Portal — 小型外部扩展

单个 Go 服务承载首页/内容编辑、个人令牌余额监测及普通 Key 工作台授权。没有 Sub 数据库连接，不管理用户余额，不持有管理员 API Key。媒体引擎已接入 Main 原生资金边界，USDT 使用 Main 原生 BEpusdt 适配，扣费都不经过 Portal。能力总表见 [SOURCES](../../SOURCES.md)。

## 已实现

- 保留原首页非订阅 UI、3D 日历和动画；「前往福利中心」只导航到现有站内福利中心的自定义菜单页。价格区同源读取公开模型广场，直接复用主站的 [ModelPlaza](../sources-ui/README.md#shared-model-plaza)，共用平台与分组筛选、搜索、推荐范围、分组摘要和模型、工具价格。两处的「显示官方价格」开关均默认开启，可关闭。首页负责读取公开数据并展示首页 Markdown，广场未开启或请求失败时回退静态价格表；CSV 导出和公开 JSON 地址由主站通过插槽提供。
- 首页默认从管理员推荐的分组中展示模型，主站模型广场默认展示全部可见分组；两处通过筛选区右下角的「推荐 / 全部分组」切换。后台在「系统设置 → 功能开关 → 创建密钥推荐分组」维护名单和自定义文字（留空为「站长推荐」）。只有推荐名单与公开可见分组存在交集时才显示范围按钮，名单覆盖全部可见分组时仍显示。选中具体分组后展示完整分组名、倍率、描述与该组报价；从推荐切换到全部时保留仍有效的分组，只有清空分组或分组失效时才隐藏摘要。分组按钮在两行内能放下时全显，超出才折叠，折叠时保留当前选中分组。
- 管理员内容编辑、预览、草稿、发布、版本恢复和并发冲突检查；配置在扩展存储，不在 Main DB。首页顶部的「服务状态」和「文档」链接在「首页内容 → 基础信息」设置，保存草稿并发布后生效；服务状态支持站内路径、页内锚点或 HTTPS 地址，留空沿用首页服务区域，旧内容与历史版本保持兼容。
- New API 账号个人访问令牌读取 `/api/user/self` 钱包；`/api/status` 读取单位而不发送PAT。误填模型sk Key拒绝。
- 原生账号列表余额列与配置抽屉；来源独立加密保存，一来源可绑定多个账号，同站不同钱包分别保存。Main 只提供管理员只读 HMAC 身份标记，换模型 Key/地址需重新确认关联。USD/CNY/TOKENS/CUSTOM、30分钟轮询、5分钟错误退避、手动15秒防抖、最大并发2、保留最后成功值。低额/恢复 outbox 至少一次投递，接收端按事件ID去重。
- 工作台与画布共用首次引导。优先选择本人已有的普通 Key，用户也能主动创建有效期 30 天的工作台 Key。可在原生 API 密钥页查看、续期和撤销。详见[首次创作与连接恢复](#首次创作与连接恢复)。
- 管理员在工作台/画布页面里在线登记原生分组并选择模型，保存即生效，不需要改服务器文件或重启；媒体引擎分组仍只由登记文件配置。见“在线分组登记”。
- 自定义连接：用户用自己在本站已有的一把 API 密钥连接工作台/画布，只保存该 Key 的 ID；站点域名固定，用户选择管理员允许的 API 子域名，路径由系统推导。见“自定义连接”。

- 智商测试复用同一Portal进程与锁：糖果/鹈鹕异步计划、管理员开关、原生限额普通Key、持久结果和完整作品预览。该监测Key需加密持久保存供定时执行，与只保存工作台Key ID的授权桥分开；不持久保存管理员JWT。

## 同源部署

扩展使用 **Main 相同 origin 的明确路由**，避免又建一套 SSO/session：

| 路径 | 内容 |
|---|---|
| `/brand-home` | 公共首页，填入原版 `home_content` 的完整HTTPS URL |
| `/admin/home` | 管理员可见自定义菜单；服务端仍检查管理员 |
| `/admin/balances` | 旧余额链接，跳转主站 `/admin/accounts` |
| `/studio` | 用户自定义菜单，普通Key授权与图片工作台容器 |
| `/canvas` | 可选用户自定义菜单，普通Key授权与独立无限画布容器 |
| `/public/home`、`/public/runtime` | 无敏感信息的公开配置 |
| `/intelligence-tests` | 独立智商测试页面；内嵌时隐藏自身标题，初始管理员可见 |
| `/api/intelligence-tests/*` | 管理员计划、限额、私有记录及作品 |
| `/public/intelligence-tests`、`/public/intelligence-tests/runs/*` | 只在显式开启公开模式后读取；管理员模式下即使带Bearer也拒绝公开命名空间 |
| `/api/home/*`、`/api/balance/*`、`/api/studio/*`、`/api/canvas/*` | 扩展API；由本服务鉴权 |
| `/home-assets/*`、`/ops-assets/*` | 只读静态文件 |

只把上述固定路径送到Portal，**`/api/v1/*`、`/v1/*`、登录及其它路由仍给原版 Sub**。不要把主站根路由或全部 `/api` 交给Portal。主站原自定义菜单照常创建；管理员可见只是入口控制，API检查不可省略。

工作台静态客户端由 `STUDIO_URL` 指向固定 HTTPS 页面，必须与 Main 使用独立源，防止读取 Main 登录存储。同一 Nginx 可以同时提供这两处静态文件。Portal 先规范化协议、主机和端口，再比较工作台和 Canvas 是否与 Main 同源。ASCII 大小写、标准默认端口和 IPv6 的等价写法统一处理。工作台和 Canvas 的配置仍要求 HTTPS，便于在主站页面内嵌并传递授权。同一会话的切组和外观更新保留 iframe。授权校验窗口、源、分组和对应的应用确认（ACK）。

### 首次创作与连接恢复

工作台和画布从同源的 `GET /api/studio/guide` 读取当前账号可用且已登记的分组、描述、模型及可复用的个人密钥摘要。引导只读取密钥编号、名称、末尾提示和最近使用时间，不返回密钥正文。Portal 通过当前用户的标准 API 读取分页数据，列表不完整时提示刷新。日常会话检查仍用原有分组接口。

- 首次进入和切换分组时，列表展示组名和原始描述，未填写描述的组只显示组名。具体模型在创作区选择，保留原有模型权限。四项起采用紧凑列表，桌面端横向对照名称和说明，手机端上下排列。已有密钥和自定义连接分别标注，只有主站推荐名单里首个适合新建密钥的分组显示推荐标记。列表滚动时可在密钥区确认当前所选分组。
- 首次进入可确认预选项，也可更换分组与密钥。优先考虑当前账号上次选择、有效的旧绑定和其他可用个人密钥，结合主站创建密钥的推荐名单和管理员分组顺序排列。带 IP 规则、达到配额、不可用、多组智能路由或团队密钥不参与普通密钥的自动选择。已保存的自定义连接单独展示。
- 同一账号、同一工具再次进入时，仅恢复上次已确认且仍然有效的分组与密钥。另一个工具的选择只用于预选。浏览器的引导偏好只记录分组与密钥编号。退出、换账号和切换分组时继续核对会话、来源窗口和回执。
- 选择已有密钥时传 `group_id` 与 `key_id`，服务端再次核验归属、分组和状态，不修改原绑定。没有可用密钥时，点击「创建密钥并进入」才会传 `create_key: true`，创建前再检查同组密钥。仅打开页面不创建密钥、不提交生图任务。旧绑定失效或创建结果待核实时，去「管理密钥」检查或创建同组密钥，再回到引导刷新列表。旧调用方只传 `group_id` 的协议保持兼容。
- 原工作台绑定使用 `group-<分组编号>`，同组其他个人密钥使用 `group-<分组编号>-key-<密钥编号>`。任务恢复传原编号和 `restore_only: true`，不创建、不切换、不提交生成。没有原密钥时保留原任务。自定义连接沿用保留编号。
- 工作台与画布客户端通过受信任窗口发送 `sub2api:open-creation-guide`。工作台的切换经 `sub2api:image-studio-request-group` 交给客户端发起带修订号的选择，确认时核对完整连接标识。画布在内置工具栏展示当前分组，外层不再常驻分组栏。需搭配实现对应协议的独立客户端。先验证配套制品，再启用新 Portal，回退时保留原绑定和用户作品。

子页重载沿用原有的确认顺序。

- Studio 的监听器安装和持久化初始化各可发送一次 `shell-ready`。第二次可能晚于初始 shell 的 ACK，但早于切组。已发布过 shell 后再收到 `ready` 时，Portal 结束旧消息轮次，先发送已确认分组的引导配置，再发送有新请求标识和修订号的 shell。新文档在应用 shell 前接受引导；已接入的文档忽略无请求编号的引导，继续确认新 shell。
- Canvas 每次托管会话启动时发出 `canvas-ready`。后续启动重新交付上次确认的配置，使用新请求标识，旧 ACK 不确认重载后的配置。
- iframe 的 `load` 可能晚于整个握手，仅补送仍待确认的当前配置。窗口引用在跨源重载时可保持不变，旧轮次在 Portal 观察到重启通知后不再影响新文档。晚到的切组、任务授权恢复、轮询和设置结果不能更新当前界面；旧 401 不触发当前文档的登录刷新或锁定，同源实际退出或切换账号时仍锁定。
- 当前轮次发现自定义连接失效时仍可进入重新保存；重载只重交付已获得的授权，不重建 Key 或提交模型任务。
- 首次 shell 之前的引导请求由 Portal 持有；此后通过恢复按钮发起的无编号请求同样属于当前轮次。新就绪通知会废弃它；没有已确认配置时保留手动重试入口，不自动重发授权请求，重复就绪通知也不会隐藏该入口。

`SUB_ORIGIN`、`PORTAL_ORIGIN`、`STUDIO_URL` 和 `CANVAS_URL` 参与这条同源边界时遵守相同规则：

- 主机使用 ASCII DNS 名或规范的 IP 文本；域名标签只含字母、数字和连字符，标签首尾不能是连字符。不做 Unicode/IDNA 转换，非 ASCII、全角字符、Unicode 点号、末尾点号及其它含糊的 authority 写法直接拒绝；已用 ASCII 表达的 Punycode 域名可用。
- 端口省略或使用不带前导零的十进制形式；显式空端口、前导零端口均拒绝。标准默认 HTTPS 端口与省略端口视为同源，规范的非默认端口仍可用。
- 可能触发浏览器旧式 IPv4 解释的非规范地址、数值式域名尾标签、带 zone 的 IPv6 或 IPv4 映射地址均拒绝。
- 工作台和 Canvas 指向独立源时，可使用规范的私网、回环 IP 或 `localhost`。浏览器页面地址只做格式和同源校验。
- 错误信息说明对应变量要求规范 ASCII 主机和端口，不回显配置值。正常启动与 `-check-config` 结果相同，这些地址配置校验失败时不写状态。

无限画布通过可选 `CANVAS_URL` 指向真实 Canvas 静态客户端。例如 `https://YOUR_SEPARATE_CANVAS_ORIGIN/infinite/canvas`；构建必须设置 `VITE_BASE=/infinite/`，同一站点根路径保留 Studio。Canvas 必须与 Main 不同 origin。仅设置环境变量不会创建菜单或发布静态包；发布时还须固定 Canvas 制品、为 Main 增加 `/canvas` 用户菜单和上述 Portal 路由，并验证模型 API 的精确跨域白名单。原 `STUDIO_URL` 和工作台路由保持独立。

## 构建/运行

Portal 镜像标签沿用仓库的发布版本，来源为 [`backend/cmd/server/VERSION`](../../backend/cmd/server/VERSION)，不维护独立版本文件。

Go 1.26+、Node和pnpm 9.15.9；外部首页采用已锁定的 Vue/Vite，色板来自 `../sources-brand`。从仓库根执行：

```sh
npm exec --yes --package=pnpm@9.15.9 -- pnpm --dir extensions/sources-portal/webapp install --frozen-lockfile
npm exec --yes --package=pnpm@9.15.9 -- pnpm --dir extensions/sources-portal/webapp build
cd extensions/sources-portal
go build -trimpath -o /YOUR_BUILD_DIR/sources-portal ./cmd/portal
```

生产凭据由运维文件提供，0600；不要提交至Git或输出到日志：

```sh
SUB_ORIGIN=https://YOUR_MAIN_ORIGIN
PORTAL_ORIGIN=https://YOUR_MAIN_ORIGIN
PORTAL_HOME_DIR=/YOUR_BUILD_DIR/homeweb
PORTAL_DATA_DIR=/YOUR_PRIVATE_DATA_DIR/state
PORTAL_KEY_FILE=/YOUR_PRIVATE_DATA_DIR/master.key
PORTAL_LISTEN=127.0.0.1:YOUR_PORTAL_PORT
# 同机隔离私网身份端及可信反代CIDR，需经实际IP/UA绑定测试。
SUB_INTERNAL_ORIGIN=http://YOUR_FIXED_MAIN_INTERNAL_HOST:8080
PORTAL_TRUSTED_PROXIES=YOUR_EXACT_PROXY_CIDR
STUDIO_CONFIG_FILE=/YOUR_PRIVATE_DATA_DIR/studio.json
STUDIO_URL=https://YOUR_SEPARATE_STUDIO_ORIGIN/
CANVAS_URL=https://YOUR_SEPARATE_CANVAS_ORIGIN/infinite/canvas
# 可选；逗号分隔的小写 DNS 标签，最多 16 个，第一个为初始默认值；非法时启动检查和启动都会失败。
STUDIO_CUSTOM_API_LABELS=YOUR_API_LABEL,YOUR_SECOND_API_LABEL
# 必填；智商测试的外部检测服务，固定HTTPS源（无路径、查询串或账号），无内置默认值，缺失或非法时启动失败。
INTELLIGENCE_PROVIDER_ORIGIN=https://YOUR_DETECTION_SERVICE_ORIGIN
# 可选；未配置时UI明确显示未接外部告警。
BALANCE_ALERT_WEBHOOK=https://YOUR_ALERT_RECEIVER/balance
```

master.key是64位十六进制、32随机字节，长期保存，不随镜像重建。上游PAT使用AES-256-GCM及记录ID+origin关联认证；配置0600原子写、fsync。进程锁确保单写者；Rename后目录同步失败时对齐内存并停止后续写入，运维核对后重启，不静默回退旧配置。

studio.json是外部能力登记，不授予分组权限；每次仍交原版判断用户可见分组。支持 `sub2api` 与 `media`（媒体引擎；已有数据的部署见下）。Main 和 Portal 共用同一份登记；媒体引擎还须显式配置 `account_ids`（Portal 仅消费用户可见能力，Main 才执行账号选择）：

```json
[{"group_id":101,"engine":"sub2api","models":["gpt-image-2"]},{"group_id":102,"engine":"media","models":["gpt-image-2"],"account_ids":[201]}]
```

### 在线分组登记

登记文件只在启动时读取。此后加到主站的分组要让用户用上，由管理员在 `/studio` 或 `/canvas` 页面的“分组设置”里登记：勾选分组、选择模型、保存。

- 在线登记保存在 `<PORTAL_DATA_DIR>/studio-registry.json`，只含分组 ID、模型列表和开关，0600 原子写；带版本号，两个管理员同时保存时后一个收到冲突并重新载入，不会互相覆盖。
- 生效的列表 = 登记文件 + 在线登记。在线登记的分组一律是原生（`sub2api`）分组，引擎不能从请求指定。同一原生分组两边都有时以在线登记为准，可用来改模型或隐藏；撤销在线修改即回到文件内容。
- 媒体引擎分组只认登记文件：Main 读取同一文件选择账号并校验模型，界面里只读显示，保存请求里出现它会被拒绝。文件后来把某个在线登记过的分组交给媒体引擎时，以文件为准。
- 登记不授予权限。用户仍然只看到 Main 判定其可用、状态为启用并已开启图片生成的分组；尚不满足条件的分组可以先登记，界面会标出原因。
- 登记文件可以是空数组 `[]`，此时全部原生分组都在界面里管理；`null` 不是数组，会被启动校验拒绝。`STUDIO_CONFIG_FILE` 仍须设置，它同时是工作台功能的开关。
- 接口在已有的 `/api/studio/` 前缀下（`/api/studio/admin/registry`、`/api/studio/admin/groups/{id}/models`），由 Portal 逐个校验管理员身份，不需要新增反向代理路由或主站菜单。Portal 为此只多调用 Main 的两个管理员只读接口：启用分组列表和单个分组的候选模型。

### 自定义连接

分组没有登记时，用户可以在同一页面用“自定义连接”自助接入：

- 用户从自己在本站的 API 密钥里选一把（列出前 100 把启用且未过期的），不粘贴密钥。Portal 通过 Main 以用户会话读取该 Key，确认属于当前用户、启用且未过期；只保存 Key ID、接口类型、API 子域名标签、系统推导的前缀和模型（`<PORTAL_DATA_DIR>/studio-custom.json`），不保存 Key 本身。刷新或重开后按 Key ID 恢复；Key 被撤销或过期时报告失效，不创建、不换用其他 Key。
- 站点域名 H 固定为 `SUB_ORIGIN` 的主机名。用户从允许列表选择标签，请求源为 `https://<YOUR_API_LABEL>.H`，不能自由填写地址；主站地址不出现在可选列表中。未配置允许列表时显示固定主站地址，继续使用 `SUB_ORIGIN`。
- 管理员在“分组设置”的“自定义连接可选的 API 子域名”中添加、移除标签并选择默认值。每项必须是一个小写 DNS 标签：字母、数字或中划线，首尾必须为字母或数字，最长 63 个字符；最多 16 项且不能重复，默认值必须在列表内。此列表沿用分组设置的版本冲突检查和原子保存。
- 生效顺序：非空在线列表 > 部署变量 `STUDIO_CUSTOM_API_LABELS` > 主站地址。部署变量为逗号分隔的标签，第一个为默认值；在线列表留空则恢复部署初始值。弹窗会显示当前来源和部署初始值。该变量非法时正常启动和 `-check-config` 都拒绝继续，不回显变量值。
- 路径不再允许用户填写。服务器按 Key 查询返回的分组平台和所选接口推导，弹窗只读预览完整生成/编辑地址：原生 Gemini 为 `/v1beta/models/<模型>:generateContent`；OpenAI、Grok 为 `/v1/images/generations`、`/v1/images/edits`，两个客户端实际沿用现有异步任务接口及任务查询。Antigravity 只允许 Gemini 原生接口，前缀为 `/antigravity/v1beta`，暂时固定走主站地址，不显示子域名选择。每次下发连接时按 Key 当前所在分组的平台重新推导：Key 换到 Antigravity 分组后改走主站和 `/antigravity/v1beta`；原来选的接口在新平台上不能用时拒绝下发（409 `custom_connection_needs_update`），提示用户重新保存。下发不改写已保存的连接。
- 模型先获取、后勾选：弹窗打开、换 Key 或换接口时，Portal 用该 Key 向 Main 的系统推导前缀下的 `/models` 读取列表（OpenAI 和 Gemini 两种列表格式都识别），按名称预选图片模型供用户调整。读取失败或列表里缺少某个模型时，才手动填写模型名称。“分组设置”同样在勾选分组时自动读取该分组的候选模型。
- 管理员移除某标签后，使用该标签的连接下发时改用当前默认地址；没有有效列表则回到主站地址。用户重开弹窗会看到提示。已有无标签的旧连接继续使用主站及原前缀，含义不变；重新保存后才采用当前选择和系统路径。前缀字段仍保存，供回滚到旧版 Portal 读取。
- 除 Antigravity 的接口限制外，不按平台拒绝 Key，能否调用由 Main 判定。媒体引擎分组的 Key 除外，其请求格式不同，应从分组列表进入。管理员登记的分组继续使用主站地址，不受自定义连接地址设置影响。
- 管理员可在“分组设置”里关闭自定义连接；关闭后已保存的连接不会被删除，只是不再下发。
- 密钥换到平台不兼容的分组后，工作台和画布会提示重新保存。点击“打开自定义连接”调整设置，再点击“保存并连接”。
- 每个用户一个自定义连接。费用照常由 Main 按该 Key 所在分组从余额扣除，Portal 不参与计费。

为兼容已有连接和任务，自定义连接使用一个保留的分组编号（9×10¹⁵ 以上，不会与 Main 的分组 ID 相交），Studio 分组菜单里的“自定义连接…”“管理工作台分组…”两个入口也是保留编号：选中后 Portal 打开设置弹窗并回复“未切换”，不会授权或换组。登记文件和在线登记都拒绝保留编号。

已有登记或 Studio 客户端在使用早期引擎值的部署，必须为 Portal 与 Main 设置同一个私有变量 `SOURCES_MEDIA_ENGINE_LEGACY_NAME=<旧引擎名>`（`^[a-z0-9]{2,32}$`，不能是 `sub2api`）。设置后登记中旧值与 `media` 都被接受，返回给 Studio 客户端的 `engine` 始终是旧值，客户端不需改动；未设置时只接受并返回 `media`，登记里的旧值会让 Portal 启动失败。该值只放在服务器私有配置里，不写入本仓库。

### 启动前检查 `-check-config`

Portal 的状态目录由进程锁保证单写者，新进程要等旧进程退出后才能启动，配置错误（例如缺少必填变量）原本要到旧进程停掉之后才暴露。部署工具应在停止旧进程之前，用新镜像和真实配置（同样的环境变量、状态目录和密钥文件挂载）运行：

```sh
/app/sources-portal -check-config
```

- 与正常启动共用配置校验，失败信息一致：先校验各环境变量、master.key 与钱包桥密钥文件的权限和格式、`PORTAL_HOME_DIR/index.html`、`STUDIO_CONFIG_FILE`，再读取状态。正常启动也只在这些配置全部通过后才获取状态锁、初始化存储或执行迁移，配置错误不会改写中断任务或旧版状态。
- 状态校验包含正常启动会读取的文件——启用内部主站切换时的 `main-origin.json`，以及 `sources.json`（含用当前密钥解密每条来源）、`account-bindings.json`、`intelligence/state.json`（含解密监测 Key）、设置 `PORTAL_HOME_DIR` 时的 `home.json`、设置 `STUDIO_CONFIG_FILE` 时的 `studio-bindings.json`、`studio-registry.json`、`studio-custom.json`。除检测状态外，缺失文件按原有各存储的初始化规则处理。检测状态必须显式包含支持的版本和非空对象类型的 `plans`、`runs`、`requests`，每个对象可以是 `{}`。缺失、`null`、文件损坏或版本与标记不匹配时，预检和启动都会拒绝，不改写原文件。
- 升级默认要求已有 `intelligence/state.json`。仅新装允许把 `INTELLIGENCE_INITIALIZE_EMPTY` 设为数字一，且 `intelligence` 子目录须完全不存在才可创建。已有子目录但缺少状态文件时，即使开启新装也会拒绝。首次安装完成后从后续部署配置移除该选项。只读预检不创建目录。未启用内部主站切换时，正常启动在绑定监听地址后才创建缺失的状态目录。启用切换或执行 `-check-config` 时，`PORTAL_DATA_DIR` 必须先创建。路径指向普通文件、命名管道或无法解析的符号链接时，两种模式都会在写入状态前报同一配置错误。
- `STUDIO_CONFIG_FILE` 须指向可读普通文件。两种模式都会拒绝命名管道等非普通文件并返回配置错误。
- 两种启动模式都在打开状态前检查 `PORTAL_LISTEN` 的 `host:port` 格式。主机部分可以留空，也可以填写 IP 或合法主机名。端口必须填写十进制数字，范围为 0 至 65535。正常启动先绑定监听地址，绑定成功后才获取状态锁和恢复状态。HTTP 服务在状态初始化完成后开始处理请求。
- 刻意不做：不取也不等待进程锁，不建目录，不写、改名、改权限或删除任何文件（启动迁移和中断任务的改写只校验输入、不落盘），不监听端口，不启动 worker，不访问网络。状态目录和密钥文件只读挂载时也能运行。旧进程运行中原子替换文件，检查期间读取是安全的。
- 检查成功时 stdout 只输出一行 `SOURCES_PORTAL_CONFIG_OK`，退出码 0。检查失败时 stderr 输出一行错误信息，退出码 1。两种启动模式的配置错误使用相同消息，且不输出密钥或变量值。其他参数输出用法，退出码 2。

## 不停 Portal 切换内部主站入口

默认行为不变：`SUB_INTERNAL_ORIGIN` 仍是启动时的内部入口。部署时可额外配置 `SUB_INTERNAL_ORIGIN_CANDIDATES`（最多八个用逗号分隔的准确入口），启用本机切换。候选使用 `http://PRIVATE_IP:PORT`，只接受规范写法的私网或回环 IP 及显式端口，不接受 DNS、重定向或路径。显式配置和验证的是内网中由运维控制的固定入口；不要使用会在新旧实例间轮询的共享别名、客户端可修改的地址或会被其他服务复用的临时 IP。允许列表需要随 Portal 镜像或配置先部署一次；之后在该列表内切换不必重启 Portal。

在已有发布锁下，先按现有 Main 部署流程确认候选的实例身份、健康和路由。若入口经过已有内部反代，保持原生身份与钱包权限、透明传递已核准的客户端 IP/UA，**禁止代理自动重试、重定向和改写原生错误回执**，不开放公网钱包桥路径。启用工作台或画布登记时，候选必须是稳定的私网反代入口：原生身份与用户 API 走 serving，分组登记的管理员读取走 background，钱包桥仍走现有受限路由。此时裸 serving 和裸 background 都不是完整入口，不能为通过预检放宽 serving 的管理门禁。Portal 预检从自身网络确认健康及原生身份拒绝；如果已启用钱包桥，用已有专用能力发送无法解码的请求，只接受原生的写入前拒绝，前置探测不会同步快照。Portal 不持有部署令牌。实例和反代真实后端的核对仍由发布流程完成，不能由任意 `200`、DNS 结果或探测错误页面代替。

启用前先创建 `PORTAL_DATA_DIR`，使用无尾斜杠和 `.`、`..` 分量的绝对路径。目录必须由 Portal 进程的操作系统用户持有，不能是符号链接，也不能允许组或其他用户写入（推荐 `0700`）。部署方必须保证包括绑定挂载来源在内的上级路径可信，其他用户不能借助目录写权限、ACL 或挂载变更替换路径上的任何组件；程序只检查状态目录本身及控制目录、socket。以同一用户执行命令，命令通过状态目录中的私有 Unix socket 联系在运行的进程，不暴露公网端口。第一条命令返回实际运行实例和代际；将其用于第二条命令防止基于过期观察切换：

```sh
sources-portal -main-origin-status
sources-portal -switch-main-origin http://PRIVATE_IP:PORT PORTAL_INSTANCE GENERATION
sources-portal -main-origin-status
```

预检或提交前写入失败会保持原入口。成功先原子保存 `main-origin.json`，再同时切换身份和钱包连接池；重启读取已保存的入口，移出允许列表会使启动检查拒绝。新调用不借用旧池，已经取得旧池的调用（包括正在接收的响应和钱包的显式旧格式兼容）在同一入口结束，期间不会被取消；响应结束后关闭旧空闲连接，不会把结果未知的写入改投新入口。失败时按错误原样返回。回退请对仍被允许且已验证的旧入口重新执行明确切换。若磁盘在文件替换后返回持久化不确定，当前进程保留旧入口并拒绝后续切换；先人工核对持久化状态与当前路由，不用该状态做退役依据。

核验时对同一 `portal_instance` 比较切换前后代际：`current` 应为已确认的新入口，`draining` 包含尚在使用的旧代，以及其 `active_auth` 和 `active_wallet`；旧代从列表消失后，Portal 已关闭其连接池，不会对其发出新调用。带 `persistence_uncertain` 的状态、已重启进程的旧回执、或通过共享别名观察到的零计数都不能作为退役依据。这个查询只证明当前 Portal 实例，其他调用方、Nginx worker、容器身份和 TCP 仍按 [延后接流退役](../../docs/sources/DEPLOY.md#延后接流退役) 核对。实际地址、实例与回执仅存私有运维记录。

## 权限和会话边界

- 主站JWT不进URL日志。原版iframe的token查询参数立即清除；代理日志使用不带查询串的 `$uri`。
- Portal只读原版localStorage的 `auth_token`，不写它、不保存refresh token、不另存Main JWT。服务端每次从固定主站身份端验证active角色，不信URL user_id/role。
- 同源 `/admin/home`、`/studio`、`/canvas` 自定义菜单内，Portal遇到身份中间件在业务执行前返回的 `admin_login_required` 401，会通过校验父窗口/origin/随机请求ID的消息，让Main复用已有身份请求及刷新锁。消息不携带凭据；只在同一用户和sid的access token更新后重试一次。旧401迟到时直接采用Main已刷新的token，网络未知结果、其他401/403及5xx不重放。单独打开且没有Main父窗口的页面过期后需要从主站菜单重新进入。
- 同源跨标签退出或换用户会锁定编辑器/画布；工作台普通Key可由用户独立撤销。真实已受理任务不因关页面自动取消或重提。
- IP/UA通过可信反代链传递。JWT未验签payload的绑定预检**只能用于提前拒绝**，不是身份认证；最终由Sub验签。禁止以关闭binding/2FA解决接入。
- 原版普通注销/revoke-all主要撤销refresh session，旧access JWT仍可存活到过期。页面退出联动不冒充API即时撤销；改密失效已通过真实原版验证。
- New API 余额来源支持公网 HTTPS 地址和显式填写的 HTTP 公网 IP，可带端口。HTTP 会明文传输个人访问令牌，建议使用 HTTPS。查询仍校验公网地址，防止 DNS 重绑定，禁用环境代理和重定向。其他 Portal 入口的协议限制不变。

余额列使用 Main 原生 API 客户端与登录刷新；上游认证错误作为业务状态显示，不触发主站退出。`account-bindings.json` 与 `sources.json` 分别保存关联和来源，复用同一个进程锁；绑定不改写来源凭据，来源被关联时禁止删除。旧版本忽略关联文件，回退不删除该文件。凭据选择与单位处理见[上游余额](../../docs/sources/UPSTREAM-BALANCE.md)。

## 本地历史

工作台按主站origin＋服务端验证的userID分开IndexedDB、设置和跨窗口锁。切组保留已授权凭据供原任务查询，余额由Sub扣费。旧未分区的浏览器历史不自动归属新登录账号，也不会删除；可用工作台已有导出/导入功能迁入确认属于自己的内容。

Canvas 使用相同身份边界，先完成父窗口授权，再打开当前账号本地存储。普通 Key 仅在内存；刷新后以原 Key ID 恢复授权，`restore_only` 不创建新 Key，撤销、过期或换 Key 后不改用其他 Key 查询旧任务。Canvas 与工作台复用同一用户/组授权绑定，不维护第二套钱包。

本次 Canvas 接入只声明图片能力：原生生成/编辑异步接口受理后记录任务ID，刷新和切组只查询原任务，结果按操作号回到原画布槽位。未拿到普通任务ID时不自动重提；媒体引擎只按原幂等号查询。视频、音频、文字没有因此获得 Main 能力。暂停页面查询不代表服务端取消或免计费。

## 测试与回退

```sh
(cd extensions/sources-portal && go test -race -cover ./... && go vet ./...)
npm exec --yes --package=pnpm@9.15.9 -- pnpm --dir extensions/sources-portal/webapp install --frozen-lockfile
(cd extensions/sources-portal && node --experimental-vm-modules --test session.test.mjs studio.test.mjs canvas.test.mjs creation-guide.test.mjs settings.test.mjs webapp/src/plaza.test.mjs webapp/src/PricingPlaza.test.mjs internal/portal/studio-appearance.test.mjs webapp/src/IntelligenceTheme.test.mjs)
node --test extensions/sources-ui/model-plaza/plazaDisplay.test.mjs
python3 scripts/sources_extensions/core_parity.py
python3 scripts/sources_extensions/check_boundaries.py
```

测试身份与供应商夹具只编译进测试二进制，正式程序没有 mock 鉴权开关。

`internal/portal/browser_fixture_test.go` 中的 `TestBrowserFixture` 在本机启动一个使用本地身份、刷新和模型夹具的 Portal，用于真实浏览器检查 Main 自定义菜单 → Portal → Studio/Canvas 静态客户端的三层页面：过期后经 Main 现有 apiClient 刷新、仅提交预期次数的原生图片任务、刷新与切组只查询原任务、冷重载恢复旧授权、结果回填原画布槽位和账号隔离。所需变量包括 `PORTAL_HOME_DIR`（构建后的 homeweb 绝对路径）、`PORTAL_BROWSER_STUDIO_URL` 或 `PORTAL_BROWSER_CANVAS_URL`（Canvas 开发服务需设置 `VITE_BASE=/infinite/`）。两个客户端的正式构建只接受本站域名下的 HTTPS 地址，用它们联调时再设置 `PORTAL_BROWSER_API_ORIGIN`（下发给客户端的模型 API 源，默认是一个占位地址）。所有模型请求被本地夹具拦截，不产生真实收费。驱动浏览器的脚本不在本仓库中。夹具配置了两个中性 API 子域名标签，还有一个未登记的分组、用户自己的一把普通 Key 和一把 Antigravity 分组的 Key，用于检查“分组设置”和“自定义连接”两个弹窗；弹窗是页面 DOM 代码，`*.test.mjs` 只覆盖其规则和页面间的消息。

正式构建不能放宽 Canvas 的 HTTPS 父站检查；`PORTAL_BROWSER_ORIGIN` 只存在于 Go 测试二进制中，正式 Portal 没有此开关。本地夹具通过不能代替真实环境的检查。

备份小型扩展state目录及独立master.key，停止服务或持有进程锁取得一致副本；不需要为编辑首页全备Sub。内容历史恢复先回草稿。应用回退只撤下菜单/固定路由、停止Portal并保留state；不回滚用户账本或Sub数据库。工作台Key为普通Key，撤销通过原版操作，不盲删历史任务关联Key。

关闭时取消只读余额查询，包括不带 `request_id` 的同步来源刷新、账号批量刷新和异步查询，不再等上游余额查询的长时限。因进程退出而中断的读取不写失败：余额、状态、检查及调度时间、错误文字、告警状态和待投递通知均保持原样，不推送失败快照，新进程继续按原计划读取。请求自身取消或超时，以及真实上游失败仍按原路径处理。余额读取不产生付费提交。

日志在开始关闭、HTTP 排空、后台停止和排空完成时记录 `active_requests`（在途 HTTP 请求）、`http_pending`、`background_pending`、`intelligence_round_active`（检测当前轮次是否仍在进行）及 `elapsed`（排空耗时）；等待期间也会定时报告同样的状态，不输出路径、请求身份、凭据或结果正文。

仍等待已接受的 HTTP 请求和后台 worker 全部完成，再释放存储锁。本次不增加进程强制退出期限：检测 worker 已开始的提交或轮询继续使用原有调用时限，完成并保存结果后才能退出；结果未知的付费提交不重放，已有远程任务只查询恢复。取消余额读取不会中断这些付费调用，也不会让新进程提前取得状态目录锁。慢退出不得升级为强杀。

### Logo/二维码上传

编辑器支持PNG/JPEG上传（单张2MB以内、最大2048×2048），也保留URL输入。文件按内容哈希保存在独立state/assets，原文件字节不改写；草稿图片仅管理员鉴权读取，预览使用短期浏览器Blob URL。发布前公共地址404，发布后及历史已发布引用可读取；不通过不可猜URL代替权限。不支持脚本/SVG上传。备份state时须包含assets。

### Grok 能力声明

原版 Grok 分组使用 `grok_image` 客户端协议，声明原版 1k/2k 与 13 种比例；生成/编辑仍调用原版 Images 202 接口，不恢复私有 managed 网关。图片登记只包含图片模型和兼容别名；Grok 视频继续走原版 `/v1/videos/*` API，不伪装成图片能力。协议变化时工作台清理旧模型发现缓存，防止缓存中的视频模型重新混入图片选择。

## 智商测试接入与恢复

应用位于同一Vue/Vite多入口构建，复用`sources-brand`。主站精确同源链接只传`ui_mode`/`lang`和可选临时外观，不传Token/用户ID；跨帧消息只接受同源父窗口，作品预览使用独立不透明origin且不能联网的沙箱。默认完整适应窗口，100%保持同一iframe，仅改变缩放/滚动。

`<PORTAL_DATA_DIR>/intelligence/state.json`保存计划、加密普通Key、远程任务ID和幂等记录，结果正文单独存放；原生余额/计费由Main完成。检测服务来源固定为 `INTELLIGENCE_PROVIDER_ORIGIN`、无HTTP重定向、提交意图先持久化。未知提交不重发，已知任务重启后只GET；最多两个并行远程任务，超时不冒称成功。停止时等已开始的有界调用保存结果，再释放Portal锁。

### 检测模型与历史

管理员通过“检测设置”按分组选择模型。`GET /api/intelligence-tests/settings?model_aware=1` 的 `models` 和 `default_model` 来自服务端校验名单。新建默认 `gpt-6.3-astra`，可选 `gpt-6-astra`。这是可请求的型号，当前分组列表没有可靠的模型清单，保存不会发起付费探测，也不能证明特定分组或外部服务可用。普通用户仅按原访问范围读取结果。

手动和定时共用入队、提交逻辑。糖果、鹈鹕、自由发挥都显式发送入队时的 `model`。未接入固定型号的 HTML 题型。新手测使用 `POST /api/intelligence-tests/plans/{id}/run`，附带页面所见的 `model` 作并发检查。先核对原意图，只有旧型号计划兼容无型号的新意图。错型返回 409 并要求重新载入。排队、已提交和结果未知的任务保持原快照。提交超时（包括 HTTP 408）按未知结果保留同类占位。响应明确返回不同型号时，私下保留合法远程任务号，结果待核验，不轮询错型任务，不另发请求。外部错误只向管理员展示归类后的提示，不透传响应正文，不回退其他模型。

找回手测回执使用独立的 `POST /api/intelligence-tests/plans/{id}/run/lookup`。同源管理员提交原 `request_id` 和 `benchmark`，可附原 `model`，只在原计划、手动来源、题型、请求号与可选型号都匹配且请求在七天保留期内时返回原任务。已清理、未找到或已过期返回 404，不匹配返回 409。无论路由是否可用，禁止回退到普通提交。部署前核实反代已覆盖这个新子路径。

设置与结果快照的 GET 都带 `model_aware=1`。旧端遇到其可见范围内的新型号或混合历史时返回 409 `model_refresh_required`，须刷新页面。已发布的旧页面可能只显示通用错误。“记录模型”默认看每组当前型号，选择具体型号可查历史。糖果通过率、耗时、状态条、作品和详情导航都按计划及任务型号区分，缺少型号的旧记录单列。原保留规则仍按组跨型号合计，切换不清理历史。糖果按答案独立判分。鹈鹕和自由发挥的非 `gpt-6-astra` 作品，以及评估标签明确注明仅供参考的作品，归入“仅供参考”，不计入“本次正常”或“本次需关注”。

只有空白的绘图保留无法判定，不创建空预览。对旧版误报有 HTML 的未判定作品，读取时核对结果正文，不改写历史。

### 限额修改与核对

编辑按计划版本和原值逐字段比较。未修改的限额保留主站现值。即使主站已把有限总额调到低于日限额，或超出 Portal 编辑上限，仍可单独暂停、修改可见范围、切换或回退型号，不回写限额。新建、启用和额度修改仍校验限额。主站已是目标值时跳过写入，明确修改的字段同时发生其他变化时返回冲突。主站接口没有跨服务事务或按原额度条件更新的能力，操作期间应避免同时在主站修改同一 Key。

写入前先确认所属管理员、分组、Key 身份、可用性、有效期和已用额度。Portal 将变更项的原值及目标值与 `limits_need_review` 一同持久化，再只写变更的字段。标记和正常保存各递增一次计划版本。主站 Key 回执须明确返回总额度、已用额度、日限额及有效期。只有显式零总额代表不限总额，有效期允许显式 `null`。缺失或为 `null` 的数字不能用零代替。

**回执丢失或本地保存失败后禁止重放原更新。** 先确认存储健康，再重新读取设置并按下列步骤处理。

1. **核对。** 标记仍在时，`settings` 保留原开关，`snapshot` 显示暂停且不预告下一轮，不公开限额和内部原因。手动和定时新任务、排队提交均冻结，已受理的远程任务继续只读轮询。所属管理员使用设置里的最新版本及原样完整表单同步，省略有效期且不带 `model_only`。Portal 只读取主站。旧值、部分目标、凭据不符、回执不完整或读取失败时保持待核对，须查明原操作结果，不能据此再次写入或调高额度。
2. **单独恢复。** 所有变更项都与目标一致时回填主站实值，保留原型号和其他配置。原本启用或暂停的计划都保存为 `enabled=false`、`limits_resume_required=true`，继续禁止手测和定时提交。需要恢复时，所属管理员核对最新计划，带上对应的 `revision` 与 `previous_model`，只勾选启用再保存。服务端再次核验分组、原 Key、有效性、用量和两项限额。与核对结果不一致时不执行，禁止盲目重试。
3. **密钥缺失。** 限额核对时，或核对后由所属管理员按当前版本单独尝试恢复时，只有原 Key 详情接口返回 HTTP 404、响应 `code` 为 404 且 `reason` 为 `API_KEY_NOT_FOUND`，才会将计划停用并标记为 `key_unavailable`。恢复时若确认缺失，停用保存成功后返回 403 `monitor_key_unavailable`，表示未恢复。重新读取设置核对最新版本。普通 404、无权限、版本冲突或不确定的响应不会解除原有保护。保留原限额、加密凭据、历史和防重记录，不自动重建密钥或删除计划。未提交的排队任务由调度器按密钥不可用规则结束，已受理任务仍按原任务号查询，结果未知的任务继续保留占位。待在途保护结束后，管理员可按最新版本显式归档删除。

在 Portal 模块执行 `go test -race -count=1 -run 'TestIntelligence(LimitReview|DriftedLimit|RevisionNativeLimitRecovery|ResumeAfterKeyRemoval|ResumeMissingKeyRequiresProof)' ./internal/portal`，用合成身份、主站回执和临时状态验证暂停投影、限额漂移、迟到或部分写入、重启、缺字段、密钥缺失及明确恢复。

### 首次升级守护与程序回退

1. 先备份状态与密钥，确认新版前后端一起部署且有能读取新版状态的恢复制品。按现有 Portal 发布流程预检、排空和交接进程锁。首次接管版本一状态时，`settings` 与 `snapshot` 均返回 `model_guard: true`。检测写操作返回 409 `model_guard_active`，可读记录及找回已有意图。守护期暂停检测调度、提交和轮询，保留原队列、轮次和下次执行时间。只延续原有可见性迁移和中断提交转未知的保护。守护期间重启仍冻结，发布工具可按原流程自动回退。
2. **仅当部署命令成功退出、守护结束且已确认运行的是目标进程时**，向该 Portal 主进程发送一次 `SIGUSR1`。不要发给旧程序。持锁进程原子写入版本二和 `model_selection` 标记，重复信号不重复写入。核对健康、状态版本和两个接口的 `model_guard: false`。无法确认写入时先排查并用兼容制品重开，不手动修改状态。新装同样先冻结再激活，已激活的版本二重启保持选择。
3. 解冻后恢复已知任务轮询，超过原期限则待核验。已到期的计划只安排当前轮，不追补停顿期间的每一轮。逐条切换前仍可能按旧型号正常调度，切换不改写已入队任务。
4. 激活后优先按下文回退计划。**即使计划全部改回旧型号，状态仍为版本二。** 旧程序的预检和启动会拒读，不能再用旧容器直接接管。需要程序恢复时，先用确认兼容版本二的制品执行只读预检，再按单写者流程接管。禁止手改版本、清空历史或用旧盘覆盖新任务。

### 既有计划一次性切换与回退

仅在获准上线时执行。沿用同源管理员接口和 Portal 文件锁，不直接修改状态文件，不改主站，启动不会替换型号。新版前后端一起部署，先执行只读配置检查，正常排空旧进程，保留状态目录、密钥与旧制品。未升级的页面应刷新。旧客户端编辑时未传型号或传空值会保留原值，旧表单强写旧型号与当前选择冲突时返回 409。

1. **冻结范围。** 切换前由各计划所属管理员读取 `GET /api/intelligence-tests/settings?model_aware=1`，在私有位置固定本批计划的 ID、原型号、计划 `revision` 及下述可写字段。覆盖启用和暂停的原计划。跳过已是目标型号的计划。意外型号、不属于本人的计划和限额待核对的计划单独处理。待明确恢复的计划可以只改型号，但仍保持暂停。重跑只能用原清单。
2. **逐项更新。** 使用 `PUT /api/intelligence-tests/plans/{id}`。原样取出 `revision`、`group_id`、`name`、`visibility`、`reasoning_effort`、`enabled`、`creative_every_five`、`candy_interval_seconds`、`pelican_interval_seconds`、`daily_limit` 和 `quota`。原名称逐字保留，间隔按秒原样传递，省略 `expires_in_days`。加上 `previous_model` 为原型号，`model` 为目标型号，并指定 `model_only: true`，以拒绝额外改动或原样保存。仅修改型号的请求不写主站 Key，保留额度、暂停状态、下次执行、轮次、访问范围、排序及所有任务。启用中的计划仍检查分组和 Key 可用性，暂停的计划不会被启用。
3. **核对与重入。** 保存成功后私下记录本次回执中的计划 ID、原型号、目标型号及新版本。重读设置与结果快照，核对计划版本只增加一次，保留原调度及在途快照。目标型号已生效就跳过。版本变化、权限或可用性错误、结果不明均先停下核对，不自动换用最新版本覆盖。只对仍处于原版本和原型号的未完成项继续。不要为验收触发手动检测。
4. **回退。** 只处理有成功回执且仍处于回执版本与目标型号的计划，按同一接口用回执版本和目标型号作前置条件，恢复清单中的原型号。其他计划保留人工选择并单独核对。需要恢复程序时遵守上文的版本二制品要求。

检测失败时用同一检测 Key 读取 Main 的 `/v1/usage`。检测服务的限流、配额错误或含义不明的文本只影响本轮记录；确认 Key 过期、停用、失效或总额度用完才暂停计划。确认周期额度用完时，自动检测延至额度窗口重置；Main 仍执行所有计费和额度检查。历史已暂停的计划保留原状态，管理员应先核对主站 Key 再重新启用。

新增 Portal 路由时，必须同时在反向代理配置中加入对应的精确路径；主站其余路由保持由原版 Sub 处理。检测计划会定期调用付费模型，本地夹具、真实模型和故障模拟的结果要分开记录。
