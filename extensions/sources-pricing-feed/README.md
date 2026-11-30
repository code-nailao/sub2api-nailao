# Sources Pricing Feed

独立的只读价格适配器。读取现有公开模型广场 `GET /api/v1/model-plaza`，输出 Provider Pricing 1.1 的 `GET /api/provider/pricing`。不依赖主站内部包或数据库，不持有用户、管理员或模型密钥，不调用生成接口。

## 配置与口径

复制 `config.example.json` 到私有配置目录，替换全部占位值。`quotes` 是显式白名单：`group_id` 定位主站分组，`group_name` 是外部系统已经登记的稳定标识，不随主站显示名称自动更改。每个组合必须在公开模型广场中存在；主站的模型登记和匿名开关通过已有管理后台设置。

外部系统使用不同模型名时，可在该组增加可选的 `model_aliases`，格式为 `{"gpt-YOUR_EXTERNAL_ID":"gpt-YOUR_MODEL_ID"}`。键是额外发布的报价名称，值必须已列入同组 `models`；原名称仍输出。别名不能覆盖已选择的名称、引用另一个别名或形成循环；重复 JSON 键会被拒绝。别名按分组配置顺序、组内名称升序追加到全部原始报价之后，逐字段复用来源报价，包含缓存空值、当前分时金额和说明，不维护第二套单价。别名只影响此报价接口，不会扩展主站模型列表、改写请求或证明上游支持另一款模型。

未配置或配置为空对象时，配置指纹与旧版一致；新增、修改或删除别名会使旧快照失效，必须重新抓取后再提供报价。同一来源与别名共用快照有效期和分时边界，不因别名延长旧价格的有效期。

`cny_per_credit` 表示一单位站内余额对应的人民币，以实际充值规则为准，不根据界面的货币符号猜测汇率。换算公式为：模型广场单 token 基础价 × 分组倍率 × 1,000,000 × `cny_per_credit`。使用有界的精确十进制运算，舍入到小数点后十二位；分组倍率只乘一次，源数据已有的分组价卡不再重算。

支持 GPT、Codex、Claude、Gemini、Grok、GLM、Kimi 和 DeepSeek 文本模型的 token 计费基础上下文档。阶梯模型会附带长上下文说明；缓存缺失项输出 `null`，明确配置的零保留为零，必需的输入价必须大于零。图片、音频、实时、按次、按秒和高峰倍率分组不在输出范围；含图片输出价或非 1 思考等级倍率的价卡同样拒绝。个人专属倍率和私密分组被拒绝，避免把用户私价误发布为公开价。

模型显式 `time_pricing` 支持具名时区、仅工作日和互不重叠的每日时段，时段为左闭右开，末尾午夜可用 `00:00`。未知时区、非法时钟、非正或超过两位小数的倍率、交叉时段及未知规则字段均拒绝。源快照保留分时规则，每次公开 GET 在本地计算当前时段价格，不发起额外抓取；`note` 明确当前倍率及完整时段。`updated_at` 取源抓取时刻与此后最近实际调价边界的较晚者，不随每次请求虚假刷新；内部过期判断仍只依据真实源抓取时间。下游必须定期重新抓取；协议没有机器可读的分时结构，适配器无法控制下游缓存或同步周期。

输出包含 `schema_version`、`success`、`message`、`data`；`data` 包含站点名称、域名、固定币种 `CNY`、单位 `per_1m_tokens`、带时区的 `updated_at` 及模型列表。缓存字段分别映射为 `cache_input_price`、`cache_create_price`、`cache_create_price_1h`。

## 运行

```sh
go test -race ./...
go vet ./...
go build -o /YOUR_BUILD_DIR/pricing-feed ./cmd/pricing-feed
/YOUR_BUILD_DIR/pricing-feed -config /YOUR_PRIVATE_CONFIG/config.json -check-config
/YOUR_BUILD_DIR/pricing-feed -config /YOUR_PRIVATE_CONFIG/config.json -data-dir /YOUR_STATE_DIR -listen YOUR_LISTEN_ADDRESS
docker build -t YOUR_PRICING_IMAGE .
```

容器使用 UID/GID `10001`，只读挂载配置，并给它一个可写持久状态目录。`Dockerfile` 自带静态二进制和 CA 证书，工作端口为容器内部 `8080`。只将容器映射到宿主回环地址；Nginx 使用 `location = /api/provider/pricing` 精确转发，不接管其他主站路径。公网地址和部署记录放在私有运维仓库。

服务启动即同步，此后每五分钟同步一次。公共请求仅读快照，不触发上游抓取。状态目录通过操作系统文件锁保证单个写进程；快照写临时文件、fsync、原子替换后才对外发布，重启可恢复。配置指纹变化会使旧快照失效。新快照同时保存源价格与规则；仍兼容原有无分时规则的静态快照。

- `/healthz`：进程存活。
- `/readyz`：持有不超过三十分钟的有效报价。
- `/api/provider/pricing`：公开 JSON。冷启动无报价或报价过期时返回 HTTP 503 和 `success:false`，不输出空列表或零价格冒充成功。

抓取失败保留上次成功源数据；静态报价时间戳不变，分时报价仍按已知规则切换且只在真实调价边界推进报价时间戳。源数据超过三十分钟即拒绝继续提供旧价，不因本地调价而延长有效期。签名校验为外部协议的可选功能，本服务按公开价格源运行，不需要签名；自测工具携带的签名头不会影响公开读取。

上线先验证匿名源数据、换算和缓存行为，再通过外部抓取测试页验证，最后提交价格接口地址及分组对应表。接口开发完成、容器部署完成和外部系统启用同步是三个独立状态。
