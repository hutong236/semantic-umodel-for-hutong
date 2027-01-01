# REQ-3 · M2a CMDB 纵向交付·后端 — Proposal

## What

交付 M2「CMDB 纵向交付」的后端纵切（REQ-3 / M2a）：

1. **M1 携带项**（Gate A 审批包第 4 节）：store_test 触发器清单补 `run_frozen` 与非 admin PUT settings 403 断言；SYNC_TRUSTED_PROXIES 网段注入 gin SetTrustedProxies；gin 结构化访问日志（method/path/status/duration/request_id，任务请求附 run_id）。
2. **共享类型与基础设施**：internal/domain 落地架构 §2.1 的 Connector/Transformer/Composer/Writer 接口与 RawSnapshot/Candidate/Edge/Graph/Receipt/RunRequest/CollectRequest 类型；internal/httpclient（读可重试、写不可重试、尊重取消）。
3. **CMDB 连接器**：固定顺序采集七份数据（登录 → 设备模型 all=true → 通用字段 → 分类树 → 关系类型 → 设备 → 设备关系），分页保护、401 重登一次、零远端写、不传 project_id、不做范围过滤；夹具驱动 mock（internal/connectors/cmdb/cmdbtest）。
4. **快照存储**：T2 事务语义（成功整体替换 current、失败回滚保留旧 current）、generation 代次、records 按目录字段过滤（非目录字段 422）。
5. **selection/mapping 组件保存**：If-Match / If-Model-Match / If-Snapshot-Match 条件保存（428/412/503），模型离线禁止保存映射；S/preview 只读预览（≤20 例 + 逐记录原因）。
6. **model reader**：查询接口读取线上模型、完整副本 + 完整/兼容双指纹（兼容指纹剔除动态指标列表与版本漂移）、离线副本降级 cached=true、无副本 503。
7. **mapping Convert / composition Compose**：纯函数转换与合成（签名冻结），C-01 固定样本 7 实体、7 关系、跳过 1，候选逐字段等于 testdata/aiops/convert/cmdb.json；必填缺失阻断、可选缺失写空串、同键异设备阻断、差异忽略观测时间。
8. **uModel writer + 模拟 uModel**：五端点协议 mock（internal/umodel/umodeltest，内存图存储按 umodel-model.md §8.4），Writer.Check 写前在线核对、Submit 按序分批（幂等键、partial_success=false）、回执三态。
9. **jobs runner + trials**：Submit 统一准入（T1：幂等、活动任务唯一、目标状态、confirm_workspace、试算资格、冻结上下文）；采集 → 转换合成 → 在线核对 → T3 计划 → T4 发送 → T5 收尾与基线；试算零远端写、F-04 三失效 409 TRIAL_STALE。
10. **runs 详情 API**：POST S/collections、S/test、GET S/snapshot、S/snapshots/{id}/records、S/selection、S/mapping、S/preview、P/model、P/model/check、P/trials、P/sync-runs、P/runs、R、R/steps、R/batches、R/issues、R/results（标注计划集）、R/diff、R/lineage、R/neighbors。
11. **规格层**：新增 7 能力规格（cmdb-connector、snapshots、mapping-engine、composition、umodel-writer、run-pipeline、trial-validation）；targets-versions 追加「来源组件 selection 与 mapping 条件保存」Requirement；归档本目录。

## Why

roadmap M2 的退出条件要求「仅启用 CMDB 时固定样本 7 实体、7 关系、跳过 1；缺 app_code 零写入；测试空间写入并回读同一组 ID 和边」。M2a 先把后端全链路（采集 → 快照 → 映射 → 试算 → 写入 → 运行详情）以 mock/单测/集成层面交付并停在真实写入前，等待用户明确指令再对 ymall-test 执行真实回读（Gate A scope 决策 2、8）；M2b（前端五页 + Playwright e2e + web-check 进 CI）单独走 Gate A。

## Impact

- 新增包：internal/{domain(types 扩展),httpclient,connectors/cmdb,connectors/cmdb/cmdbtest,model,model/modeltest,mapping,composition,umodel,umodel/umodeltest,jobs,config}；internal/storage 扩展快照/运行/产物/幂等/模型副本仓库；internal/api 扩展 M2 端点与 Runner 装配。
- 主规格新增 7 能力 + targets-versions 追加 1 Requirement；既有 8 能力除 targets-versions 外零改动。
- contracts.py 的 `Prototype default rules: 12` 保持不变（未触碰派生规则清单与夹具）。
- 风险与偏差登记见 decisions.md。
