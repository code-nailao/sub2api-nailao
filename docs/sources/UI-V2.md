# Sources UI 2.0

Main 与 Portal 仍是两套独立构建、同源部署的 Vue 应用。升级的是组件和页面组织，不是后端、认证协议、资源路径或账单。没有引入 Nuxt 服务端或额外的主题服务。

## 构建与展示边界

- 保留 Vue Router 4.6、Pinia、TypeScript 和 Vite 5。两端使用 Vue 3.5.44、Nuxt UI 4.12 的 Vue 插件及 Tailwind CSS 4.3.3，分别使用自身的依赖和锁文件。构建环境与 CI 一致，使用 Node 24 和 pnpm 9.15.9。
- [共享构建选项](../../extensions/sources-ui/build.mjs)定义组件变体、图标扫描、按需检测和独立样式块引用。Main 的 Vite、Vitest 共用配置，Portal 不加载 Vue Router。应用保留原有路由、国际化和账户状态；组件显式导入。图标在本地打包，未命中不访问外部 API。品牌、模型、管理员上传的 SVG 和原版纸币图标不由图标库替换。
- [共享基础层](../../extensions/sources-ui/base.css)将 Nuxt UI 语义颜色映射到品牌与中性色变量。保留既有色板、暗色选择器、边框、圆角及表单兼容规则。组件通过独立的面板与控件半径适配站点设置。键盘焦点、错误和成功颜色不依赖品牌色。
- 使用 Nuxt UI 的 Vite 集成处理样式，不再额外加载旧 Tailwind PostCSS 插件。局部样式中的 `@apply` 仅引用宿主入口，不能重复导入整份 CSS。含伪元素的暗色规则使用显式选择器。旧组件保留的原生 HTML 通过同一套按钮、输入框、表格、卡片与徽标类接入。
- Main 的公共适配组件继续负责原 props、事件和插槽。表格保留虚拟滚动、固定列、跨页选择和手机卡片；下拉保留远程查询及中文输入；弹窗保留原有焦点、滚动锁和层级；通知继续使用现有队列。工作区图表从已应用的色板读取画布颜色，保留数值口径与交互。支付 SDK 和表格导出依赖按需加载。
- 公共首页沿用既有布局、动画与加载占位。首页编辑器和测评使用独立的 Vue UI 上下文，已发布首页不预加载管理表单。工作台和画布只改变宿主层的显示，不改变客户端与授权协议。

## 页面职责

| 入口 | 职责划分 |
|---|---|
| 系统设置 | 首次访问时挂载对应面板，已访问页签保留草稿。页面级设置读取只在本次页面与侧栏间合并并发请求，不持久化完整设置。面板只提交负责的变更及必要关联字段；独立接口读取失败时不允许写入默认值。保留二次验证。 |
| 分组 | 列表与筛选、表单草稿、模型与路由、价格转换、策略、复合分组分别维护。旧字段、空值、零值、显式清空不能互换。 |
| 账号 | 列表、用量、倍率、轮询、批量目标、菜单及详情分开管理。以操作时的选择快照提交，避免迟到的读取覆盖当前页面。 |
| 密钥 | 工具栏、筛选、列表、换组、编辑和接入说明分开。首屏优先使用主站注入的公开端点，随后刷新。列偏好、复制、导入和权限不变。 |

若原有守卫已要求管理员本人确认，先展示原合规对话框，待其不再阻塞后挂载目标管理页面，避免后台发起注定失败的读取。已挂载页面后来遇到服务器要求确认时保留编辑状态。是否允许访问仍由原守卫与后端判断。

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

浏览器对照应同一角色、同一批数据、同一视口和主题。区分匿名、个人、管理员待确认与已授权状态，核对冷启动、直达、刷新、键盘、触屏和减少动态效果。遇到管理合规、支付、发信及外部回调等必须区分「显示了正确的限制」和「真实操作完成」。预览夹具不得代签或修改真实授权状态。

## 回退

主站与 Portal 都保留上一版完整构建和独立资源清单。预览回退直接切回基准构建，并使用相应隔离环境。正式交付仍需审查、同提交 CI 及独立发版授权；若将来需要回退，按[发布与部署](DEPLOY.md)串行回到各自上一版，保留历史静态资源、现有用户偏好和内容版本。不要求回退数据库或清空浏览器存储。
