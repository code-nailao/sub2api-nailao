# Sources 二开文档索引

## 入口

- [二开差异总表](../../SOURCES.md)：相对原版的全部能力差异及代码入口。
- [贡献与 Agent 规则](../../AGENTS.md)：分支、核心登记、产品不变量和公开仓库边界。
- [开发指南](../../DEV_GUIDE.md)：工具链、目录职责和验证命令。
- [变更记录](../../CHANGELOG.md)：各版本面向用户的变化。
- [原版基线](../../.upstream-sub2api)：固定的原版版本与提交。

## 本目录

- [ACCOUNT-OPERATIONS.md](ACCOUNT-OPERATIONS.md) 说明站点、通知、自动化和巡检的访问范围与验证方法。
- [ARCHITECTURE.md](ARCHITECTURE.md)：扩展架构的决策顺序、能力归属和升级门禁。
- [CORE-PATCHES.md](CORE-PATCHES.md)：原版核心文件补丁的分组说明；机器清单为 [CORE-PATCHES.json](CORE-PATCHES.json)。
- [DEEPSEEK-TOOLS.md](DEEPSEEK-TOOLS.md)：对话内联网、独立工具接口与下游接入。
- [DEPLOY.md](DEPLOY.md)：固定 A/B 槽位发布、唯一后台交接、自动守护与回滚。
- [EXTENSIONS.md](EXTENSIONS.md)：从旧私有分支迁移时的保留与退出范围。
- [KEY-SMART-ROUTING.md](KEY-SMART-ROUTING.md) 介绍候选多选与排序、跨平台原模型优先、精确别名、评分、会话保持、计价与回退。
- [GATEWAY-RELIABILITY.md](GATEWAY-RELIABILITY.md) 介绍模型目录、流式保活、监控历史汇总和原生异步图片防重。
- [MODEL-HUB.md](MODEL-HUB.md) 说明聚合模型专用组的部署、核价、密钥与画布接入、回执核验和停卖回退。
- [MODEL-PLAZA-PRICING.md](MODEL-PLAZA-PRICING.md)：独立币种参考价、管理员维护和完整价格下载。
- [MEDIA-ENGINE.md](MEDIA-ENGINE.md)：媒体引擎持久图片任务的状态机、资金边界与运行配置。
- [CLAUDE-OPENAI-CACHE.md](CLAUDE-OPENAI-CACHE.md)：按 Anthropic 分组启用两种 OpenAI 入口的提示前缀缓存、显式断点与用量核对。
- [RESPONSES-MEDIA-CACHE.md](RESPONSES-MEDIA-CACHE.md)：音频转换、视频与时钟多轮回放、显式缓存和仅预热的协议边界。
- [NON-STREAMING-ROUTING.md](NON-STREAMING-ROUTING.md)：分组与账号的非流式限制、默认兼容、组内调度和错误语义。
- [PARITY.md](PARITY.md)：保留能力的逐项验收场景。
- [PAYMENT-IMPLEMENTATION.md](PAYMENT-IMPLEMENTATION.md)：原生 BEpusdt 支付、唯一付款凭证与旧单恢复。
- [PAYMENT-NETWORK-ICONS.md](PAYMENT-NETWORK-ICONS.md)：支付网络官方图标来源与使用边界。
- [PAYMENT-METHOD-POLICY.md](PAYMENT-METHOD-POLICY.md)：按支付方式配置手续费、充值优惠和冻结报价的实现与接口。
- [UI-V2.md](UI-V2.md)：Main 与 Portal 的展示体系、页面职责、组件预览和回退边界。
- [USAGE-INFLIGHT.md](USAGE-INFLIGHT.md) 说明实时用量查询、账号名称、请求关联、采集覆盖和缓存失效边界。
- [USAGE-BILLING.md](USAGE-BILLING.md)：个人流水、返利、管理员消费汇总、诊断采样及回退。
- [USER-DASHBOARD.md](USER-DASHBOARD.md)：用户仪表盘历史与今日缓存、小时及日汇总、补算与验收。
- [TEAMS.md](TEAMS.md) 介绍控制台协作、角色与邀请、共享钱包、站管和参考差异。[TEAM-KEYS.md](TEAM-KEYS.md) 说明团队密钥、协议准入、预占及结算。
- [THEME-PREFERENCES.md](THEME-PREFERENCES.md)：站点主题预设、中性色、账号偏好与侧栏排序。
- [ACCOUNT-PROBES.md](ACCOUNT-PROBES.md)：账号指标、全局默认与批量计划、题库和隔离保底。
- [BALANCE-FORECAST.md](BALANCE-FORECAST.md) 说明个人余额与上游钱包的耗尽预测、站内提醒和管理员手动复测。
- [UPSTREAM-BALANCE.md](UPSTREAM-BALANCE.md)：用个人访问令牌查询上游账号余额。
- [UPSTREAM-DIFF.md](UPSTREAM-DIFF.md)：全仓与原版的路径对照方法。
- [WORKSPACE.md](WORKSPACE.md)：分支、工作区与文档分工。

## 扩展模块

- [extensions/sources-ui](../../extensions/sources-ui/README.md)：首页与主站共用的模型广场组件，包括筛选与搜索、推荐范围、分组摘要、模型与工具价格及官方价格开关。
- [extensions/sources-pricing-feed](../../extensions/sources-pricing-feed/README.md)：只读公开价格适配、多模型族文本与显式分时报价、持久源快照。
- [extensions/sources-portal](../../extensions/sources-portal/README.md)：首页、余额、工作台授权与智商检测服务。
- [extensions/sources-media-engine](../../extensions/sources-media-engine/README.md)：媒体引擎（任务引擎）。
- [extensions/sources-monitor-local](../../extensions/sources-monitor-local/README.md)、[extensions/sources-monitor-design](../../extensions/sources-monitor-design/README.md)：渠道状态页的本地预览。
- [deploy/sources](../../deploy/sources/README.md)：发布工具用法。
