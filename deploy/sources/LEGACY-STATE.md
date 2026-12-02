# 从旧 standby 拓扑迁移

Main 每个槽位只保留 `serving` 和 `background` 两个常驻容器。旧配置中的 `slots.*.standby` 可继续读取，但不参与创建、启动或回滚。旧状态需要显式迁移；`status`、`watch` 只读，不自动停止或删除旧容器。

## 安装与迁移

先完成单 serving 切流并确认其稳定。保留旧工具、配置、状态和路由的匹配备份。安装来自同一提交的 `deploy.py`、`portal.py` 和 `legacy_standby.py`，在操作入口重新开放前确认三个文件都已就位。Main 和 Portal 共用部署入口，不能混用不同版本的脚本。常驻 `watch` 若已运行旧脚本，安装后可重启监测进程以载入新代码。

确认没有进行中的发布，再运行：

```sh
python3 deploy/sources/deploy.py --config <MAIN_CONFIG> status
python3 deploy/sources/deploy.py --config <MAIN_CONFIG> --dry-run migrate-state
python3 deploy/sources/deploy.py --config <MAIN_CONFIG> migrate-state
python3 deploy/sources/deploy.py --config <MAIN_CONFIG> route
```

预览不会写状态或运行一次性容器。`route` 只读，已切流且路由格式符合预期时应显示 `changed: false`。此时运行 `route --sync` 会复查当前两个端点并保存回执，不重载 Nginx。若看到 `changed: true`，先核对差异，再决定是否执行同步。`--dry-run main` 仍会创建用于检查迁移和启动配置的一次性容器，不能作为纯配置预览。

正式迁移持有发布锁，遇到任何 `in_progress` 都拒绝，包括暂停、失败或中止未完成。先用对应版本的工具完成或恢复原操作。迁移核对 `current`、`previous` 及存在的 `slots`，将 standby 从这些视图移入 `legacy_standby`，按原字节保存迁移前状态和摘要。清单记录容器 ID、镜像 ID、槽位、端口、令牌文件引用、网络、原重启策略和处理阶段；已确认不存在的旧容器不会被补猜身份。不保存令牌值或修改容器。重复迁移无副作用。

发现旧角色时，`main`、`rollback`、`resume`、`abort` 会提示先处理迁移。迁移后的正常发布只管理两种角色。遗留清理单独运行，失败只记录在清单中，不会回滚已健康的新服务。

## 先停止并保留

按 `status.legacy_standby` 中的完整 ID 逐个操作：

```sh
python3 deploy/sources/deploy.py --config <MAIN_CONFIG> retire-legacy \
  --container-id <RECORDED_CONTAINER_ID> --evidence-file <PRIVATE_EVIDENCE_JSON>
```

运行中容器必须满足以下条件才会收到 SIGTERM：

- 精确 ID、镜像 ID、loopback 端口与清单一致，且不再属于活动部署角色。排空中若进程代际变更，旧证据不可复用。
- 当前单 serving upstream 与成功的 `route --sync` 回执匹配。`nginx -T` 输出的配置不再引用旧端口、名字、地址或别名；可唯一确认 Nginx master 和它的 worker，且没有正在退出的旧 worker。工具不会中断这些 worker。
- 人工核实真实外部入口和内部调用均已脱离旧实例，包括使用共享别名、缓存地址或保持长连接的客户端。`nginx -T` 是磁盘配置、单次健康响应也不能证明实时流量已经脱离。
- runtime 为普通 `serving` 且不持有后台锁。发出 drain 后须为 `draining=true`、`ready=false`，`active_http`、`hijacked`、`active_images`、`unresolved_images` 都为零。如有 admission，`active`、`pending_legacy` 须为零，`switching`、`faulted` 须为 false。未知字段不会按零处理。

`drain` 只改变本代进程的就绪状态，不会恢复为 false，也不保证拒绝旧连接上的新请求。零计数不能替代入口和客户端核对。工具验证排空后禁用并复查自动重启，发 SIGTERM 前再次检查路由、活动和身份。等待受 `--timeout <SECONDS>` 限制；超时或中断会保留容器与处理阶段，不强杀、不改路由。已退出的容器不发信号，如需禁用重启仍须提供入口和客户端证据。

私有 JSON 字段为 `container_id`、`image_id`、`upstream_sha256`、带时区的 ISO `checked_at`，以及 `external_routes_verified=true`、`external_routes_note`、`internal_clients_verified=true`、`internal_clients_note`。说明必须非空，分别记录如何确认真实外部入口（包括旧 worker 的自然退出）和内部调用方已脱离。证据最多有效半小时，不能晚于当前时间或早于已记录的路由同步和本代进程启动。工具只验证证据的身份、路由绑定和时效；人工核验结果不能由程序代填。无法确认时，保留旧实例。证据只存私有运维记录，不提交公开仓库。

`term_requested` 表示 SIGTERM 投递结果未确认。重试只观察同一个容器是否退出，不再发信号；先核实实际投递情况。修改重启策略不能撤销本代 drain；若需恢复，应按私有恢复记录处理，并验证新的进程代际和健康。

## 验收后显式删除

确认停止后重新核对入口、内部调用和回退安排。证据另加 `stopped_acceptance_verified=true` 与非空的 `stopped_acceptance_note`，`checked_at` 须晚于已记录的停止确认。然后执行：

```sh
python3 deploy/sources/deploy.py --config <MAIN_CONFIG> retire-legacy \
  --container-id <RECORDED_CONTAINER_ID> --evidence-file <PRIVATE_EVIDENCE_JSON> --remove
```

删除只允许已记录停止、禁用重启且仍为同一 ID 和镜像的容器。工具不会停止正在运行的容器来完成删除，只执行 `docker rm <ID>`，不强制删除。清单保留结果；同名替换对象不会被误删。

删除后原 standby 无法按原 ID 启动。两角色部署工具仍可正常回滚上一槽位的应用版本。若要回退部署工具本身，需恢复匹配的脚本、配置、状态和路由，并重新核实容器可用。发生新发布后不能直接覆盖旧状态快照，以免把当前路由归属写错。
