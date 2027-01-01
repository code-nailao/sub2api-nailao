# 从旧 standby 拓扑迁移

Main 每个槽位只保留 `serving` 和 `background` 两个常驻容器。旧配置中的 `slots.*.standby` 可继续读取，但不参与创建、启动或回滚。旧状态需要显式迁移；`status`、`watch` 只读，不自动停止或删除旧容器。

## 安装与迁移

先完成单 serving 切流并确认其稳定。保留旧工具、配置、状态和路由的匹配备份。在共用发布锁保护下，先安装 `legacy_standby.py`、`serving_retirement.py`、`preparation.py`，再安装同一提交的 `deploy.py`、`portal.py`。文件装齐前暂停发布、回滚等写命令。已有的只读 `watch` 可以继续运行；安装后可重启监测进程以载入新代码。为兼容升级期间已载入旧部署入口的进程，Portal 支持新旧两个安装接口；Main 写路由仍必须通过原有快照校验。

确认没有进行中的发布，再运行：

```sh
python3 deploy/sources/deploy.py --config <MAIN_CONFIG> status
python3 deploy/sources/deploy.py --config <MAIN_CONFIG> --dry-run migrate-state
python3 deploy/sources/deploy.py --config <MAIN_CONFIG> migrate-state
python3 deploy/sources/deploy.py --config <MAIN_CONFIG> route
```

预览不会写状态或运行一次性容器。`route` 只读，已切流且路由格式符合预期时应显示 `changed: false`。此时运行 `route --sync` 会复查当前两个端点并保存回执，不重载 Nginx。若看到 `changed: true`，先核对差异，再决定是否执行同步。`--dry-run main` 仍会创建用于检查迁移和启动配置的一次性容器，不能作为纯配置预览。

正式迁移持有发布锁，遇到任何 `in_progress` 都拒绝，包括暂停、失败或中止未完成。先用对应版本的工具完成或恢复原操作。迁移核对 `current`、`previous` 及存在的 `slots`，将 standby 从这些视图移入 `legacy_standby`，按原字节保存迁移前状态和摘要。清单记录容器 ID、镜像 ID、槽位、端口、令牌文件引用、网络、原重启策略和处理阶段。旧暂停发布若以本机镜像 ID 创建容器、状态却记的是引用，迁移只读查询 Docker 解析引用并比对实际镜像 ID，不拉取镜像。已确认不存在的旧容器不会被补猜身份。不保存令牌值或修改容器。重复迁移无副作用。

发现旧角色时，`main`、`rollback`、`resume`、`abort` 会提示先处理迁移。迁移后的正常发布只管理两种角色。遗留清理单独运行，失败只记录在清单中，不会回滚已健康的新服务。

## 先停止并保留

按 `status.legacy_standby` 中的完整 ID 逐个操作：

```sh
python3 deploy/sources/deploy.py --config <MAIN_CONFIG> retire-legacy \
  --container-id <RECORDED_CONTAINER_ID> --evidence-file <PRIVATE_EVIDENCE_JSON>
```

运行中容器必须满足以下条件才会收到 SIGTERM：

- 精确 ID、镜像 ID、loopback 端口与清单一致，且不再属于活动部署角色。排空中若进程代际变更，旧证据不可复用。
- 当前单 serving upstream 与成功的 `route --sync` 回执匹配，完整 Nginx 配置不再引用旧端口、名字、地址或别名。比较 DNS 名时忽略大小写和末尾的根域点。另有同一 master、同一配置下真实 reload 的前后 worker 代际证据；所有旧 PID 都已自然退出，当前 worker 的身份和启动时间与证据一致。工具不会执行 reload 或中断 Nginx worker 来补证据。
- drain 和 TERM 前，两次实时读取 Docker 容器及其网络的端点记录，只允许旧容器发布由已核对的容器名或完整、短 ID 推导出的身份名称；hostname 也须匹配自身身份。发现当前或记录的 `serving_alias`、任何未识别的额外名称，或两份 Docker 端点记录不一致时，保留容器。工具不会替调用方改入口或断开 Docker 网络。
- 人工核实真实外部入口和内部调用均已脱离旧实例，包括缓存地址或已有长连接。一次健康响应、零活动计数、仅检查 `nginx -T`，或者同步命令的空操作回执，都不能证明真实流量已经脱离。
- runtime 为普通 `serving` 且不持有后台锁。发出 drain 后须为 `draining=true`、`ready=false`，`active_http`、`hijacked`、`active_images`、`unresolved_images` 都为零。如有 admission，`active`、`pending_legacy` 须为零，`switching`、`faulted` 须为 false。未知字段不会按零处理。

`drain` 只改变本代进程的就绪状态，不会恢复为 false，也不保证拒绝旧连接上的新请求。零计数不能替代入口和客户端核对。工具验证排空后禁用并复查自动重启，发 SIGTERM 前再次检查路由、活动和身份。等待受 `--timeout <SECONDS>` 限制；超时或中断会保留容器与处理阶段，不强杀、不改路由。已退出的容器不发信号，如需禁用重启仍须提供入口和客户端证据。

私有 JSON 字段为 `container_id`、`image_id`、`upstream_sha256`、带时区的 ISO `checked_at`，以及 `external_routes_verified=true`、`external_routes_note`、`internal_clients_verified=true`、`internal_clients_note`。说明必须非空，分别记录如何确认真实外部入口（包括旧 worker 的自然退出）和内部调用方已脱离。证据最多有效半小时，不能晚于当前时间或早于已记录的路由同步和本代进程启动。工具只验证证据的身份、路由绑定和时效；人工核验结果不能由程序代填。无法确认时，保留旧实例。证据只存私有运维记录，不提交公开仓库。

私有 JSON 还须有 `nginx_reload` 对象，来源是一次已观察到的真实 reload，字段如下：

| 字段 | 来源 |
| --- | --- |
| `observed`、`note`、`observed_at` | `true`、非空人工记录及带时区的时间；说明实际 reload 怎样完成及如何记录前后端点和 worker。 |
| `config_sha256` | reload 所用完整配置的 `nginx -T` 标准输出 SHA-256，与当前完整配置逐字节匹配。 |
| `boot_id`、`master_pid`、`master_started_ticks` | 同一次 Linux 启动下的 boot ID、master PID、`/proc/<PID>/stat` 的第 22 字段。 |
| `reload_started_ticks` | 实际 reload 请求前采样的自启动以来时钟 tick，例如 `/proc/uptime` 第一列乘以 `getconf CLK_TCK` 取整。 |
| `before_workers`、`after_workers` | 两份以 PID 字符串为键、`/proc/<PID>/stat` 第 22 字段为整数值的映射。旧代启动 tick 不晚于 reload 采样，新代须更晚，且当前 worker 全部匹配。 |

这部分证据不能从空操作回执补造。若当时未采集旧代、旧 PID 仍存在、master 或 worker 已换代、或配置已改变，保留旧容器，直到有可核对的真实证据。发布锁只串行本工具；核验及退役期间也不要并发改 Nginx 或 Docker 网络。

`term_requested` 表示 SIGTERM 投递结果未确认。重试只观察同一个容器是否退出，不再发信号；先核实实际投递情况。修改重启策略不能撤销本代 drain；若需恢复，应按私有恢复记录处理，并验证新的进程代际和健康。

## 验收后显式删除

确认停止后重新核对入口、内部调用和回退安排。证据另加 `stopped_acceptance_verified=true` 与非空的 `stopped_acceptance_note`，`checked_at` 须晚于已记录的停止确认。然后执行：

```sh
python3 deploy/sources/deploy.py --config <MAIN_CONFIG> retire-legacy \
  --container-id <RECORDED_CONTAINER_ID> --evidence-file <PRIVATE_EVIDENCE_JSON> --remove
```

删除只允许已记录停止、禁用重启且仍为同一 ID 和镜像的容器。工具不会停止正在运行的容器来完成删除，只执行 `docker rm <ID>`，不强制删除。清单保留结果；同名替换对象不会被误删。

删除后原 standby 无法按原 ID 启动。两角色部署工具仍可正常回滚上一槽位的应用版本。若要回退部署工具本身，需恢复匹配的脚本、配置、状态和路由，并重新核实容器可用。发生新发布后不能直接覆盖旧状态快照，以免把当前路由归属写错。
