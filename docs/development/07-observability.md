# 07 · 运行监控和排障

| 指标建议 | 维度与计算 | 初始告警与处理 |
|---|---|---|
| umodel_runs_total | kind、trigger、status，终态一次 | partial 或 unknown 立即通知，按[核查流程](../product/sync-exception-handling.md)处理 |
| umodel_last_success_age_seconds | 活动目标当前时刻减最后完整同步完成时刻 | 调度启用且连续两间隔未成功时告警。无基线按启用时刻算，标记未初始化 |
| umodel_step_duration_seconds | phase、source 直方图 | 比较采集和写入 p95，整轮超过间隔且连续两次 skipped 时定位慢源 |
| umodel_batch_total | kind、state，按最终回执计 | 丢失回执时检索 sending 和存储错误，不能直接重发 |
| umodel_quality_open | level，当前待办数 | error 定位阻断规则。忽略项仍计入原轮次报告 |
| umodel_storage_bytes | db、wal、backup、free | 按[容量水位](08-capacity-design.md)处理，另监控备份完成时间 |

请求日志包含 UTC 时刻、request_id、run_id、目标代号、步骤、来源、批序、耗时、结果、错误码。高基数字段只用于日志查询。禁止记录令牌、完整 URL 查询串、原始载荷和配置正文。审计独立于运行日志，按[权限](../product/security-permissions.md)查询。

存活检查只看进程，未完成迁移、缺密钥、库不可写或任务恢复未结束时就绪失败。单一上游离线只影响业务健康度。排障先看就绪与最近完整成功时间，再查采集窗口、模型读取、批次回执和基线。通知去重按目标、故障类别、来源，恢复时汇总持续时间及受影响轮次。以上为设计指标，阈值需结合 M6 压测调整。
