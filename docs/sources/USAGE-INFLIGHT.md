# 实时用量快照

个人查询使用 `GET /api/v1/usage/inflight`，完整管理员使用 `GET /api/v1/admin/usage/inflight`。两者沿用原有认证、面板限流和成功响应格式。[合成 JSON 契约](../../backend/internal/server/routes/testdata/sources_usage_inflight_contract.json) 可供客户端模拟请求，后端定向测试通过正式注册的路由逐项比对响应。

## 展示规则

| 条件 | 列表含义 | 建议提示 |
| --- | --- | --- |
| `available=false` | 缓存不可读、没有新鲜采集心跳，或当前进程已知写入失败 | 实时用量暂不可用 |
| `available=true` 且 `truncated=true` | 采集覆盖有缺口、达到容量上限，或读取被截断。即使 `items=[]` 也不能推断没有请求 | 实时数据可能不完整 |
| `available=true` 且 `truncated=false` | 当前快照中符合筛选条件的实例 | 空列表时可显示「当前快照暂无匹配请求」 |

`as_of` 是本次读取时间。快照异步更新，短请求可能在轮询间隔内结束。实时列表不计入历史分页、统计、导出或扣费，消失、缺失或过期都不能证明请求成功、失败或可以重放。

- `waiting` 表示尚未观测到业务输出。建连、响应创建、保活和空增量不代表首字。观测到业务输出后进入 `streaming`，交给原用量任务后进入 `settling`。客户端取消后，上游仍可能返回计量，处理器和已接管的任务共同决定清理时机。
- `live_id` 区分请求实例，重试换号时保留，WebSocket 每轮独立。已选账号的名称和编号来自同一次选择，仅管理员可见。账号选择次数不包含传输层内部重试。
- HTTP 使用带来源前缀的显示标识。WebSocket 仅在本轮出现可信的响应标识时提前显示，冲突时撤下，不用握手或事件编号代替。结算阶段只取原生用量代码确定的标识。接收 WebSocket 响应标识和回填结算标识时，利用当前账号就地检查凭据回显。命中时不向实时快照写入该标识，凭据本身不进入观测器或缓存。短暂的结算阶段可能未被客户端轮询到。仅在用户范围、密钥、完整标识和候选唯一性都能确认时关联历史。不得按前缀、模型、时间或 `live_id` 推测归属，也不得将观测结果用于防重。
- 个人查询仅限已认证本人。没有可验证成员归属时，团队密钥、团队钱包和团队请求一律不登记。受限管理密钥即使有历史查询权限也不能访问实时列表。

## 查询与缓存边界

- 两端支持 `request_id` 精确查询、`request_prefix` 前缀查询、`api_key_id` 和 `model`。管理员还可指定 `user_id`、`account_id`、`group_id`。请求标识两种查询互斥，前缀扣除 `client:` 或 `local:` 后至少 8 位。重复、冲突、不支持的筛选返回 400。客户端自动附带的有效 `timezone` 可保留。
- 精确和前缀查询各自使用按权限范围划分的摘要索引，命中后再核对原值。通用列表和每个查询桶分别最多读取 512 个候选，最多返回 100 行。个人载荷与管理员补充字段分别短存，读取校验实例和归属。无逐行数据库查询，无全库扫描。
- 每个接流进程只跟踪本进程最多 8192 个实例，异步合并状态变更。行每 10 秒续租，30 秒失效。独立 Redis 连接池单次读写预算为 80 毫秒，网关和结算任务不等待缓存。后台读取角色不发布采集心跳，不增加后台进程。
- 接流进程空闲时也每秒报告一次。按 Redis 时钟，4 秒内无任何新鲜心跳即不可用。其他接流进程仍在、已登记同伴失联或写入覆盖不足时标记不完整。正常排空后注销，未正常注销的记录在同伴持续报告期间保留，全部停止报告 60 秒后名册过期。名册最多登记 64 个进程，超限标记不完整。
- 心跳只能证明已成功登记的采集进程在租期内报告过。首次报告前、网络刚中断但租约尚未到期、整份名册丢失后尚未重新登记的进程，无法仅靠 Redis 发现。不要将空列表用于判断系统已排空。

## 定向验证

在 `backend/` 中逐条执行。集成用例使用隔离 Redis 和单独的测试子进程，验证续租后排在通用窗口之外的实例仍可直查，并验证失联、过期及跨用户隔离。

```sh
GOMAXPROCS=2 go test -p 1 -race ./internal/sourcesinflight -run '^TestInflight'
GOMAXPROCS=2 go test -p 1 -tags=unit ./internal/handler -run '^TestInflight'
GOMAXPROCS=2 go test -p 1 -tags=unit ./internal/server/routes -run '^TestInflight'
GOMAXPROCS=2 go test -p 1 -tags=unit ./internal/service -run '^TestInflightBillingIdentity$'
GOMAXPROCS=2 go test -p 1 -tags=integration ./internal/server/routes -run '^TestInflightServingProcesses$'
```
