# Sources UI 2.0

Main 与 Portal 仍是两套独立构建、同源部署的 Vue 应用。升级的是组件和页面组织，不是后端、认证协议、资源路径或账单。没有引入 Nuxt 服务端或额外的主题服务。

## 构建与展示边界

- 保留 Vue Router 4.6、Pinia 和 TypeScript。主站与 Portal 的应用构建固定使用 Vite 6.4.6，满足共享 UI 依赖的版本要求。Vitest 2 的测试依赖仍包含 Vite 5。两端使用 Vue 3.5.44、Nuxt UI 4.12 的 Vue 插件及 Tailwind CSS 4.3.3，分别使用自身的依赖和锁文件。构建环境与 CI 一致，使用 Node 24 和 pnpm 9.15.9。
- [共享构建选项](../../extensions/sources-ui/build.mjs)定义组件变体、图标扫描、按需检测和独立样式块引用。Main 的 Vite、Vitest 共用配置，Portal 不加载 Vue Router。应用保留原有路由、国际化和账户状态；组件显式导入。图标在本地打包，未命中不访问外部 API。品牌、模型、管理员上传的 SVG 和原版纸币图标不由图标库替换。
- [共享基础层](../../extensions/sources-ui/base.css)将 Nuxt UI 语义颜色映射到品牌与中性色变量。保留既有色板、暗色选择器、边框、圆角及表单兼容规则。组件通过独立的面板与控件半径适配站点设置。键盘焦点、错误和成功颜色不依赖品牌色。
- 使用 Nuxt UI 的 Vite 集成处理样式，不再额外加载旧 Tailwind PostCSS 插件。局部样式中的 `@apply` 仅引用宿主入口，不能重复导入整份 CSS。含伪元素的暗色规则使用显式选择器。旧组件保留的原生 HTML 通过同一套按钮、输入框、表格、卡片与徽标类接入。
- Main 的公共适配组件继续负责原 props、事件和插槽。表格保留虚拟滚动、固定列、跨页选择和手机卡片；下拉保留远程查询及中文输入；弹窗保留原有焦点、滚动锁和层级；通知继续使用现有队列。工作区图表从已应用的色板读取画布颜色，保留数值口径与交互。支付 SDK 和表格导出依赖按需加载。
- 公共首页沿用既有布局、动画与加载占位。首页编辑器和测评使用独立的 Vue UI 上下文，已发布首页不预加载管理表单。工作台和画布只改变宿主层的显示，不改变客户端与授权协议。

## 导航与首次加载

- [应用入口](../../frontend/src/main.ts)并行准备当前语言和首次路由。路由记录、权限判定、导航流程和标题分别位于 [records](../../frontend/src/router/records.ts)、[access](../../frontend/src/router/access.ts)、[guards](../../frontend/src/router/guards.ts) 和 [documentTitle](../../frontend/src/router/documentTitle.ts)。修改路径时检查[翻译分区](../../frontend/src/i18n/scopes.ts)和两种语言的直达测试。
- [应用布局](../../frontend/src/components/layout/AppLayout.vue)保留已登录控制台的导航和顶栏。子页注册当前模式、宽度和概览读取者。公开页面、独立创作模式和全屏监控保留各自的展示方式。切换身份时重建布局，回收刷新计时器和旧会话的设置。登录后优先回到请求的页面，无目标时按角色进入仪表盘。桌面侧栏折叠偏好按本机账号保存。
- [路由预取](../../frontend/src/composables/useRoutePrefetch.ts)合并空闲和指向链接时的资源加载。页面不可见、离线、省流或低速网络时暂停。仅对明确允许匿名浏览的同源模型广场预热公开目录，不携带登录信息，最多保留五秒。登录后继续读取个人可见的分组和倍率。
- [账号编辑器](../../frontend/src/features/sources/accounts/AccountDialogHost.vue)按首次打开加载创建、编辑和批量表单。公共字段集中在 [fields](../../frontend/src/components/account/fields)，账号类型专属的授权和提交流程留在各自的弹窗。普通 API Key 类型的上游账号创建使用同一套配额序列化逻辑，关闭、切换平台及类型时清理不适用的草稿。编辑时保留未改字段和显式清除的区别。创建与编辑共用 [WS mode 字段](../../frontend/src/features/sources/accounts/AccountWsModeField.vue)，沿用原下拉框和四种模式。窄屏下说明与控件上下排列，创建弹窗的授权步骤文字移到序号下方。

### 独立管理台入口

在主站服务端进程环境中同时配置 `SOURCES_PRIVATE_CONSOLE_ADMIN_USER_ID` 和 `SOURCES_PRIVATE_CONSOLE_URL`。前者只接受单个正整数的十进制标准写法。后者支持以下两种 HTTPS 地址，均禁止凭据、查询串、片段和百分号编码。任一配置缺失或无效时隐藏。修改环境后需让接流进程加载新环境。

- 独立 DNS 入口使用可信的 ASCII 域名，可带有效端口和普通路径。路径段使用字母、数字、下划线、连字符、波浪号和非首位的点。
- 本地回环入口只允许 `https://127.0.0.1:<PORT>/`。端口必须显式填写，范围为 1024 至 65535，使用无前导零的十进制数字。必须保留末尾的单个斜杠。其他路径、其他 IP、简写或变形数字地址和 `localhost` 均无效。回环指向管理员浏览器所在设备。私有通道及 mTLS 由访问端和独立管理台负责，主站只提供导航，不连接目标或处理证书。

[入口接口](../../backend/internal/handler/sources_private_console.go) `GET /api/v1/auth/private-console-link` 复用主站 JWT 鉴权。仅当当前账号仍为管理员且 ID 精确匹配时返回地址。其他已登录账号不获得配置内容。响应禁止缓存，地址不进公开设置、用户资料、菜单排序或搜索。授权只决定入口可见性，原管理员权限不变，独立管理台仍需自行认证。

[侧栏](../../frontend/src/features/sources/console/usePrivateConsoleLink.ts)仅在内存中保存地址，拒绝同源入口。切号、退出或页面隐藏时清除并取消在途读取。回到可见页面时重新请求，已有入口每分钟复核一次，失败时隐藏。使用原生链接在新窗口打开，不传递主站令牌、来源或 opener。回退时移除任一配置并让进程加载新环境。

## 页面职责

| 入口 | 职责划分 |
|---|---|
| 系统设置 | 首次访问时挂载对应面板，已访问页签保留草稿。页面级设置读取只在本次页面与侧栏间合并并发请求，不持久化完整设置。面板只提交负责的变更及必要关联字段；独立接口读取失败时不允许写入默认值。保留二次验证。 |
| 分组 | 列表与筛选、表单草稿、模型与路由、价格转换、策略、复合分组分别维护。旧字段、空值、零值、显式清空不能互换。 |
| 账号 | 列表、用量、倍率、轮询、批量目标、菜单及详情分开管理。以操作时的选择快照提交，避免迟到的读取覆盖当前页面。 |
| 密钥 | 工具栏、筛选、列表、换组、编辑和接入说明分开。首屏优先使用主站注入的公开端点，随后刷新。列偏好、复制、导入和权限不变。 |

若原有守卫已要求管理员本人确认，先展示原合规对话框，待其不再阻塞后挂载目标管理页面，避免后台发起注定失败的读取。已挂载页面后来遇到服务器要求确认时保留编辑状态。是否允许访问仍由原守卫与后端判断。

## 密钥分组选择器

- 创建、编辑、智能路由多选和列表换组复用 `KeyGroupOption` 与 `GroupOptionItem`。左侧为平台图标和组名，右侧为同色的当前倍率，说明独占下方一行。调价时在倍率左侧用方向箭头和绝对差额表示变化，不是百分比；新上线用 `NEW`。差额按分组的四位小数精度计算，至少显示两位。窄屏允许长名称换行，必要时变化提示和倍率一起移至下一行。专属倍率与高峰时段仍按原有规则显示，后台不启用此布局。
- 可选字段只用于显示，不参与用户授权、推荐范围、候选顺序、提交或计费。数据来自[分组变化提示](KEY-SMART-ROUTING.md#分组变化提示)。没有字段就只显示当前信息，不用分组更新时间或本地缓存猜测调价。
- 由接口按可见性与个人适用性确认。`recent_rate_change` 需要 `previous_rate`、`current_rate` 与 `changed_at`，在 48 小时内且新倍率仍等于当前基础倍率时有效。订阅和个人倍率（即使与基础倍率相等）不显示基础倍率变动。`is_new` 和 `launched_at` 表示 24 小时内新上线。两者都有时优先显示调价。时间使用带时区的服务端时间戳，详情按浏览器本地时间显示。
- 悬停、轻触提示或使用方向键可查看调整前后倍率与时间，一次只展示一条详情。点击提示不选组，指针勾选候选也不自动弹出详情。键盘导航引起列表滚动时，静止的鼠标不改变回车目标；中文输入法确认不触发表单提交。联调在隔离环境内创建和修改测试分组，通过真实接口核对显示，不向页面注入演示字段。

## 本地预览与验证

从仓库根目录分别安装两套锁定依赖。公共组件实验室使用单独的构建入口，不注册为正式路由，不包含真实身份或访问业务 API 的入口。预览端口与主站分开使用。

~~~sh
pnpm --dir frontend install --frozen-lockfile
pnpm --dir extensions/sources-portal/webapp install --frozen-lockfile
pnpm --dir frontend build:lab
pnpm --dir frontend preview:lab
~~~

在实验室中切换五套预设、明暗模式和圆角；验证表格筛选、空状态、加载、表单、弹窗和抽屉。实验室选择不写入用户偏好。业务测试另用真实本地服务、隔离数据库和合成数据，外部服务由本机夹具代替。

~~~sh
pnpm --dir frontend lint:check
pnpm --dir frontend typecheck
pnpm --dir frontend test:run
pnpm --dir frontend build
pnpm --dir extensions/sources-portal/webapp test:ui
pnpm --dir extensions/sources-portal/webapp build
node --test extensions/sources-brand/tokens.test.mjs extensions/sources-portal/webapp/src/*.test.mjs
(cd extensions/sources-portal && go test -race ./... && go vet ./...)
python3 scripts/sources_extensions/core_parity.py
python3 scripts/sources_extensions/check_boundaries.py
python3 scripts/sources_extensions/check_public_tree.py
~~~

验证账号弹窗时，在 320px、639px、640px 和桌面宽度分别检查中英文创建与编辑表单。确认 WS mode 说明中的配置名可换行，打开菜单时选项完整可见，切换模式后提示随之更新，弹窗无需横向滚动。用 Tab 聚焦下拉框，方向键移动、回车确认，重新打开后按 Esc 应只收起菜单并将焦点还给下拉框。

浏览器对照应同一角色、同一批数据、同一视口和主题。区分匿名、个人、管理员待确认与已授权状态，核对冷启动、直达、刷新、键盘、触屏和减少动态效果。遇到管理合规、支付、发信及外部回调等必须区分「显示了正确的限制」和「真实操作完成」。预览夹具不得代签或修改真实授权状态。

## 回退

主站与 Portal 都保留上一版完整构建和独立资源清单。预览回退直接切回基准构建，并使用相应隔离环境。正式交付仍需审查、同提交 CI 及独立发版授权；若将来需要回退，按[发布与部署](DEPLOY.md)串行回到各自上一版，保留历史静态资源、现有用户偏好和内容版本。不要求回退数据库或清空浏览器存储。
