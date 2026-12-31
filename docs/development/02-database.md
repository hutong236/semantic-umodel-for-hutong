# 02 · SQLite 数据模型与事务

[架构](01-architecture.md) · [完整 DDL](001-init.sql) · [接口](03-api.md)

空库基线版本 1。表、索引、约束、触发器和字段类型以 SQL 为准。实际项目首次迁移复制此基线，以后只追加有序迁移，避免已部署版本与文档分叉。建议 SQLite 3.38+，启动实际检查 STRICT 与 JSON 函数。数据目录本地持久化，禁止两个进程共用数据库。每条连接启用 `foreign_keys=ON`、`busy_timeout=5000` 和 `synchronous=FULL`，初始化时设置 WAL。读连接有界，一个写连接串行短事务，业务锁和数据库锁分离。

## 1. 数据关系与生命周期

```mermaid
erDiagram
  USERS ||--o{ SESSIONS : owns
  USERS ||--o{ AUDIT_LOGS : acts
  TARGETS ||--o{ CONFIG_VERSIONS : versions
  TARGETS ||--o{ MODEL_SNAPSHOTS : reads
  TARGETS ||--o{ MODEL_DRAFTS : drafts
  TARGETS ||--o{ CREDENTIALS : protects
  TARGETS ||--o| SCHEDULES : schedules
  TARGETS ||--o{ SNAPSHOTS : collects
  TARGETS ||--o{ ALERT_EVENTS : retains
  TARGETS ||--o{ ALERT_CURSORS : advances
  TARGETS ||--o{ RUNS : executes
  RUNS ||--o{ RUN_REVIEWS : reviewed
  TARGETS ||--o{ QUALITY_ISSUES : tracks
  RUNS ||--o{ RUN_SOURCES : observes
  RUNS ||--o{ RUN_STEPS : reports
  RUNS ||--o{ WRITE_BATCHES : submits
  RUNS ||--o{ RUN_OUTPUTS : produces
  TARGETS ||--o| BASELINES : compares
  RUNS ||--o| BASELINES : publishes
```

表内时间统一为 UTC Unix 秒，REST 时间为 RFC 3339 UTC；原始系统和 uModel 协议内时间保持各自规定单位。平台 ID 是服务端生成的不透明字符串，远端实体 ID 单独遵循 UUIDv5 兼容规则。枚举在 DDL 与 OpenAPI 同步维护。JSON 由 Go 在写入前按模式校验，SQL 负责语法及关系约束。

| 表 | 主键或查询维度 | 保存内容与管理规则 |
|---|---|---|
| run_reviews | 运行、seq | 核查或结案证据，见第 5 节 |
| quality_issues | 目标、问题 ID | 当前处置状态、执行修订、首末运行和发生次数 |
| users / sessions | login 唯一、token_hash | 账号禁用替代硬删。事务保护最后一个可用管理员。改密、禁用、改角色吊销会话；会话令牌仅存摘要 |
| targets | id；endpoint + workspace + environment | 本地目标 ID 与远端 workspace 分离。创建时 revision=1，无默认活动目标，唯一索引限制至多一个活动目标 |
| credentials | target_id + owner | 平台目标或五源之一，认证密文含必要用户名及秘密。更新递增 version，删除保留审计，不保存可还原历史明文 |
| schedules | target_id | 运行时开关、间隔、重试和下个节拍。策略同步写入 config_versions，节拍更新不改配置版本 |
| model_snapshots / model_drafts | target_id + fingerprint / id | 相同完整指纹刷新读取时间；读取失败不覆盖。草稿固定基准指纹、内容和校验结果，新内容创建新草稿 |
| config_versions | 目标、组件、来源、兼容指纹、revision | append-only。全局组件 source 为空。settings 保存批量大小、保留天数、目标认证方式、超时和启用来源等；connection 为连接与读取参数；selection 为采集范围；mapping、composition 按兼容指纹保存 |
| snapshots | 每目标每源至多一份 current | generation 为该来源读取参数代次。catalog 是字段目录，meta 含参数摘要、窗口、计数、缺失提示；payload 为 gzip JSON。夜莺 payload 保存窗口清单，事件正文单存 |
| alert_events / alert_cursors | 目标、代次、事件 ID / 目标、代次 | event_id 取源事件 ID；episode_key 为业务三元组的无歧义序列化。last_seen 用于保留期。游标取该轮成功覆盖的窗口终点 |
| runs | target_id + created_at + id | context 固定工作空间、环境、domain、角色与来源、配置引用、模型摘要、批大小及试算依据。summary 含计数、失败点和已确认范围。parent_id、trial_id 是逻辑引用，可独立过期 |
| run_sources / run_steps | run_id + source / seq | 各来源时间、代次、快照 ID、采集计数、步骤结果。snapshot_id 为逻辑引用，清理原始层不连删历史 |
| write_batches | run_id + seq，request_key 唯一 | 顺序号跨模型、实体、关系连续。digest 固定内容，confirmed 仅记录确定成功数。响应仅留脱敏错误码和统计 |
| run_outputs | run_id + part | graph 完整计划集，lineage 字段证据，diff 两类差异，issues 问题，sample 脱敏样例。正文按 part 分块压缩存储；graph 不代表已成功写入 |
| baselines | target_id | 指向最近一次全部成功的 sync，触发器要求同目标、完成态且有 graph。禁止单独删除仍被引用的 graph |
| idempotency | scope + request_key | scope 包含用户、方法、规范路径和目标；存请求摘要与脱敏响应，默认 24 小时。与远端批次幂等键分开 |
| audit_logs | 目标、时间、ID | 审计登录、授权失败、设置、凭据、调度、模型应用、手工操作、导出和恢复。系统事件 actor_id 可空，不记录秘密与样本正文 |

## 2. 版本选择与字段证据

一次配置变更仅增一次目标 revision，同一修订可写多个组件。只更新指定组件，其他组件按版本回溯；初始创建同时插入 settings、schedule 和调度行。活动目标切换使新旧目标修订各增加一次并暂停调度。保存时附 If-Match，更新影响行数为零则回滚并返回 412。原子写配置、审计和必要的失效标记。

```sql
UPDATE targets SET revision = revision + 1,
 execution_revision = CASE WHEN :affects_execution THEN revision + 1 ELSE execution_revision END
 WHERE id = :target AND revision = :expected;
-- 必须检查恰好更新一行，再插入该修订的配置。
SELECT revision, body FROM config_versions
 WHERE target_id = :target AND component = :component AND source = :source
   AND compatibility = :compatibility AND revision <= :frozen
 ORDER BY revision DESC LIMIT 1;
```

更换索引模式、查询条件、端点或凭据后递增读取代次（可采用变更当次 revision），旧快照只允许带标识查看。选取范围和映射改变只使试算失效。夜莺切换代次不混读旧事件，提示重新回填。模型和兼容指纹见[模型驱动](01-architecture.md)。每个任务保存解析后的非秘密版本清单，防止清理后失去解释依据。

lineage 为按对象 ID、字段名排序的证据数组。关系定位使用两端实体 ID 和关系类型构成的元组。按目标和 run_id 授权后解压过滤，V1 无需为每条字段证据单独建行。示例格式如下。

```json
{"object_id":"entity-id","field":"owner","rule":"source","inputs":[
  {"source":"cmdb","record":"device:54","path":"field_values.owner",
   "observed_at":"2026-12-28T10:00:00Z","snapshot_id":"s1","revision":8}
]}
```

## 3. 原子操作与恢复边界

| 事务 | 同一短事务内的操作 | 失败处理 |
|---|---|---|
| T1 准入 | BEGIN IMMEDIATE，先比对幂等记录，检查活动任务、权限、目标、版本和试算，插入 runs、run_sources、受理回执、审计 | 唯一键冲突返回原任务或 409；调度写 skipped，无并行任务 |
| T2 采集 | 在事务外完成全部分页与解析。事务内撤销该源旧 current，插入新快照、来源结果和步骤；夜莺同时 upsert 事件与推进游标 | 回滚恢复旧快照。另开事务记录失败。其他源成功数据保留，不用于拼接跨轮写入 |
| T3 计划 | 固化 graph、lineage、差异和全部 planned 批次，验证引用，提交后才能发出请求 | 无远端副作用，失败不更新基线 |
| T4 发送 | 发送前标记 sending、锁定目标身份。事务外发起请求。新事务记录 accepted/rejected/partial/unknown 与计数 | sending 无回执按未知处理；禁止因本地回滚而假设远端回滚 |
| T5 结束 | 检查计划总数、回执和本地输出完整性，更新 runs 终态、必要时 upsert baselines、追加审计。重试截止时间在终态前确定 | 保留原基线，按[恢复规则](01-architecture.md)核实。已结束任务不可修改，重试另建任务 |
| T6 清理 | 每日按目标分批清理到期数据，保留活动引用、各指纹最新配置、当前模型、当前快照和基线 | 可重复执行；夜莺清理和采集互斥，清理后更新快照清单并使旧试算失效 |

夜莺首次窗口从 end − lookback 开始，后续按[告警工程化](../product/alert-engineering.md)取 max(end − lookback, cursor − overlap)。当停机超出回看窗，记录未覆盖时间段并提示人工扩大窗口。重复事件不重置 first_seen，已恢复优先。禁止把失败时刻当作成功游标。

## 4. 保留、迁移与恢复

- 默认保留运行、配置历史、审计、夜莺事件 90 天，脱敏样例最多 30 天，失效会话与幂等缓存按 expires_at 清理。普通来源释放已无读取者的旧快照。基线过期仍保留必要的 run 与 graph，移除非必要历史详情；已过期下载返回 410。未确认远端结果先告警并核查。
- 容量按 `每轮压缩字节 × 86400 / interval_seconds × retention_days` 加原始层、模型、审计、索引及 WAL 估算。分别测空库、30 天估算和 90 天估算；清理后观察页复用、WAL 与磁盘剩余空间。
- 升级先停止准入、等待收尾，使用 SQLite 在线备份或停服一致性备份，验证 integrity_check、foreign_key_check 和版本，密钥按对应版本分开保护，异地滚动保留 30 份。禁止只拷贝活跃 WAL 库的主文件。迁移事务失败保持旧版本，遇到比程序更新的库拒绝写入。
- 回退使用匹配的旧程序、库快照及密钥。先禁调度、恢复到隔离目录，核对目标与最后成功轮次，重读模型、复核未知批次并试算，再允许恢复调度。恢复本地数据库不会撤销远端操作。

空库校验可在项目根目录运行，健康输出为 `ok`、无外键违规、版本 `1`。

```sh
sqlite3 -bail :memory: '.read docs/development/001-init.sql' 'PRAGMA integrity_check; PRAGMA foreign_key_check; PRAGMA user_version;'
```

## 5. 版本、核查与质量事务

空库基线共 21 张表。目标修订 revision 是 If-Match 的比较对象，影响执行时同事务更新 execution_revision 到新 revision。仅调度变更保留原执行修订。两个值随任务冻结，context 附来源集合和快照 ID。revision 可包含多个组件，每个组件及来源在单次修订仅一行。不同兼容指纹从对应的历史修订恢复，不能按全表最大 revision 取值。

| 写操作 | 事务和存储约束 | 应用层职责 |
|---|---|---|
| 激活目标 | 先撤销旧 active，再设置新 active，两者推进修订，写入暂停的 schedule 版本。触发器禁用原调度，拒绝非活动调度和运行中切换 | 正式目标核名，清理两端待重试和试算资格。触发器不生成配置版本 |
| 保存和恢复 | BEGIN IMMEDIATE 后比较 revision、当前模型副本及快照，追加 config_versions，更新 targets，写审计 | 恢复前验证兼容性和数据范围，仅允许非秘密配置。模型读取在事务外完成 |
| 任务收尾 | 终态前写齐 run_sources、run_steps、write_batches 和 run_outputs。终态后不能追加或修改执行详情 | 事务验证批次数、摘要、回执和全部必要输出。显式清理才允许物理删除 |
| 追加 run_reviews | 仅 partial 或 unknown，seq 从 1 连续递增，先 inspect 再 close。可选 followup_id 须同目标、同类型、后续完整成功。未结案不能清理原运行 | 证据仅保存脱敏引用。结案后保留原结论，按审计期限清理。followup_id 为插入时检查的逻辑引用 |
| 更新 quality_issues | 以目标、来源、代码、对象及路径唯一。更新时 version 必须递增 1，error 禁止忽略。first_run 和 last_run 为逻辑引用，设置时验证归属 | 诊断写入与执行结果一同提交，按完整覆盖范围判断消除。处置比较 version，将操作者、理由和前后状态写入 audit_logs |

异常清理前先排除未结案运行及输出、当前基线及正在读取的图。已解决问题从 updated_at 起按运行历史期限清理。质量清单不复制原始载荷。neighbors 从指定 graph 解码后按两端 ID 建索引，lineage 从相同 run_id 的证据读取。容量达到[复核阈值](08-capacity-design.md)后再评估拆表。
