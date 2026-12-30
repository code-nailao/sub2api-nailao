# 全站用量日控制数

[只读命令](../../backend/cmd/sources-usage-controls/main.go)每次核对一个已结束的北京时间自然日。它不注册 HTTP 路由，不加载主站配置，不执行迁移、清理或重算。停用时停止调用即可。

## 调用

在 `backend/` 下编译。调用方通过 `PGHOST` 指定本机 Unix 套接字目录的绝对路径，显式提供 `PGDATABASE` 和 `PGUSER`。只使用已获准的只读角色，命令行不接受连接串。该角色只需读取 `public` 下的以下对象。

- `usage_cleanup_admin_source`
- `usage_dashboard_daily`、`usage_dashboard_hourly`、`usage_dashboard_aggregation_watermark`
- `usage_group_rollup_state`、`sources_user_usage_dirty`、`sources_user_usage_deferred`

```sh
go build -o sources-usage-controls ./cmd/sources-usage-controls
./sources-usage-controls -date "$DAY" -as-of "$AS_OF"
./sources-usage-controls -date "$DAY" -as-of "$AS_OF" -expect-revision "$PREVIOUS_REVISION"
```

外层为整轮生成同一个带时区的 RFC3339 截止时刻，传给每次调用。日期格式为 `YYYY-MM-DD`，取北京时间当日零点至次日零点，左闭右开。截止早于次日零点或晚于数据库事务时刻时拒绝导出。归集后只保留一刻钟粒度，不能拆分成任意时刻的明细。

## 输出和复核

标准输出是一条 JSON 对象，可作为 `controls` 的一项。加 `-legacy` 只输出前四个字段，并保留所有核验。扩展字段须同时存在、类型正确且 `asOf` 与本轮截止一致。缺字段或校验失败时不能按旧格式降级。

| 字段 | 含义 |
| --- | --- |
| `date` | 北京日期字符串 |
| `requests` | 精确非负 JSON 整数，消费端需用无损整数解析 |
| `spend` | `actual_cost` 精确求和的十进制字符串，保留非零小数位 |
| `matched` | 本日检查全部通过，且调用方指定的修订摘要也匹配 |
| `asOf` | 传入的带时区截止时刻 |
| `complete` | 现有发布证据齐全且控制数相符，独立于上次修订比较 |
| `sourceRevision` | 当日可见统计贡献和日汇总数值的 SHA-256 小写十六进制摘要 |

读取成功时仍须检查 `matched`。若发布水位落后或超前、时区不符、存在待修复或延迟重算、缺少日汇总、日汇总在日结前或截止后生成、统计数值不一致，`complete` 与 `matched` 都为假。标准错误输出缺口代号。不把缺少发布证据的空日确认为零。参数、连接、权限、超时或源数值异常时命令非零退出，不输出控制记录。

首次读取保存通过核验的摘要。交付前对同日同截止再次读取并传入 `-expect-revision`。即使请求数、消费合计和时间戳均未变化，贡献内容变动也能使 `matched` 为假，并报告 `revision_changed`。此时应重新核对该日相关数据。不同调用各有自己的只读快照，截止时刻不能还原数据库过去的提交状态。迟到更正需要复读。

## 核对范围

[查询](../../backend/cmd/sources-usage-controls/control.sql)在同一个只读可重复读事务内按日界线限制管理员统计视图。视图已经合并在库明细和已清理的用户归集，按 `SUM(requests)` 统计，包含零消费记录和已移除用户的保留贡献。日汇总和仍保留的小时汇总仅用于比较。分组水位用于检查时区、关闭边界和重建中的脏日，不用分组费用拼出全站数字。个人日汇总可能在明细清理后回收，不用于核对全站总数。

摘要在数据库内按贡献时间、用户归属、请求数和实际消费计算，按小时排序归并，不输出任何身份或请求标识。它只覆盖视图可见的统计内容。归集改变粒度可能改变摘要。视图没有保留的逐笔信息、已丢失且无其他证据的历史无法据此恢复。

在具备本机 PostgreSQL 工具链的隔离环境中，从 `backend/` 运行以下回归。集成测试新建仅监听本机套接字的合成库，使用仓库迁移和独立只读角色。

```sh
GOMAXPROCS=2 go test -p 1 -tags=unit ./cmd/sources-usage-controls
GOMAXPROCS=2 go test -p 1 -tags=integration ./cmd/sources-usage-controls
```
