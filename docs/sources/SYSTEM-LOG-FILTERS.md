# 系统日志筛选与手工清理

系统日志列表和手工清理共用[筛选条件](../../backend/internal/repository/ops_repo.go)。关键字 `q` 去掉首尾空白后，按不区分大小写的字面子串匹配消息、请求标识、客户端请求标识和附加信息的 JSON 文本。输入 `%`、`_`、`\` 会查找字符本身。调用方传原始关键字，服务端只对文本搜索参数转义一次。

关键字与级别、组件、时间等条件取交集。空白关键字不构成条件，手工清理缺少有效条件时拒绝执行。列表和清理是独立请求，比较范围时须传入相同的时间及其他筛选条件。

外部接管后仍可查询，手工清理保持禁止。接管先锁住归属行时，清理立即拒绝。手工清理先通过事务内的归属复核时，接管等待该事务结束。回滚保留日志，等待中的接管可继续完成。

## 隔离验证

在 `backend/` 中运行定向测试。集成测试使用仓库的临时 PostgreSQL 和 Redis，需确认实际运行了用例。新用例在独立 schema 复制迁移后的表结构，只写合成记录。

```sh
GOMAXPROCS=2 go test -p 1 -tags=unit ./internal/repository -run '^Test(BuildOpsSystemLogs|SystemLogLiteral)'
GOMAXPROCS=2 go test -p 1 -tags=integration ./internal/repository -run '^Test(ManualSystemLogCleanupSerializesHandoff|SystemLogLiteral)' -count=1 -v
```

[字面匹配测试](../../backend/internal/repository/sources_system_log_literals_test.go)检查参数与空条件。[数据库测试](../../backend/internal/repository/sources_system_log_literals_integration_test.go)核对列表、删除和剩余行，并用仅存在于测试库的延迟外键制造提交失败。通过 PostgreSQL 锁等待关系确认接管确实等到了删除事务回滚。
