# 账号运营

管理员从侧栏「账号运营」进入。保留「上游余额」原路由及钱包视图。新页面沿用主站管理员登录、合规检查和审计，受限管理密钥不能访问。写入沿用二次验证，页面打开、筛选及查看记录不发起上游请求。

| 页面 | 路由 | 操作边界 |
| --- | --- | --- |
| 上游资产与站点 | `/admin/upstream-monitor` | 手工登记、导入预览、分类、资产关联、公告和活动记录。站点只引用原钱包和渠道，余额读取已有快照，不改变查询身份或绑定。 |
| 账号通知 | `/admin/account-ops` | 分为总览、通道、规则、记录。按已保存的余额和额度观测判定，自动通知默认关闭。显式测试独立入队，投递结果未知时保留待核对记录。 |
| 账号自动化 | `/admin/ops-automation` | 模板、定时计划、准入、并发调整和候选排序分别启用。计划保存前复核预览，成功样本本身不产生额外计费。团队请求照常路由、计量并由团队钱包独立结算。团队结算完成后直接返回，成功响应不作为组内排序或并发晋升样本。关闭排序或证据过期时沿用原生顺序。 |
| 凭证健康巡检 | `/admin/credential-guard` | 读取本地状态，查看策略和事件。即时检查记录本地证据，不代用户重新登录，也不重放未知请求。 |

## 数据与调度

迁移 311 至 314 增加站点、通知、自动化和巡检，316 增加暂停归属。准入用原账号创建事务登记分组、暂停归属、计划和审计。自动化与巡检共用调度写入，暂停前检查各组剩余候选，恢复时核对归属和账号版本。运营暂停在同一事务内关闭正在调度的模型探针并更新计划版本。恢复账号不自动重启探针。人工变更后需要重新核验。账号变更与调度事件同事务提交。

余额和配额通知按数据库可保存的微秒精度区分样本。同一微秒内的健康读数只计一次，恢复需要连续两次不同的健康读数。发送前复核失败通知时，同一微秒内的健康读数不会覆盖失败证据。新鲜度及未来时间检查仍使用原始读数时间。

通知、自动化和巡检复用原后台的分钟调度。读取控制台不启动额外后台。启用自动化前先检查组范围、时间和恢复条件。成功样本须有明确的文本终态及用量，断流、错误、空用量和单纯结束标记不构成成功。失败请求即使有已确认的部分用量也不参与成功排序。准入复用已有探针证据，结果未知时保留人工核验路径。

## 本机验证

在后端目录执行以下命令。数据库测试使用临时 PostgreSQL 实例及独立套接字，需本机已有 PostgreSQL 工具链。

```sh
go test -json -count=1 -tags unit ./internal/service ./internal/handler/admin ./internal/server/routes -run '^Test(SourcesOps|Automation|Health|SourcesHealth|Notice|SourcesNotice|AccountWallet|WalletOverview)'
go test -json -count=1 -tags integration ./internal/service -run '^Test(SourcesOps|Automation|Health|SourcesNotice).*Postgres'
```

在前端目录运行 `pnpm typecheck`、`pnpm lint:check` 和 `pnpm exec vitest run src/features/sources/operations src/features/sources/balances src/router src/i18n`。模拟投递只能验证本地流程，不能证明正式提供方可用。
