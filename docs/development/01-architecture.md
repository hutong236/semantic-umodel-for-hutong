# 01 · 技术架构与运行约定

[开发导航](README.md) · [产品范围](../product/00-product-overview.md) · [数据与事务](02-database.md) · [接口](03-api.md) · [里程碑](04-roadmap.md)

**已选定 Go、Vue 3、SQLite。** 以下为 V1 建议实现。部署单位为单实例、单活动写入目标。实例可登记多个目标，切换后独立保存各自的配置、模型、原始数据、历史与比对基线。目标由 uModel 服务地址、远端 workspace 和 environment 唯一确定。domain 在首次可能写入后锁定。目标地址、工作空间和环境变更通过新建目标完成，避免复用旧身份。

## 1. 运行拓扑

```mermaid
flowchart TD
  B["浏览器 · Vue 3"] -->|"同源 /api/v1"| H["Go HTTP 服务"]
  H --> A["会话 · 授权 · 参数校验 · 审计"]
  A --> C["目标 / 连接 / 配置 / 模型管理"]
  A --> J["统一任务入口"]
  T["定时器"] --> J
  J --> S["互斥与版本冻结"]
  S --> F["五个连接器 · 有界并发"]
  F --> R["SQLite 原始层与游标"]
  C --> D["SQLite 版本与凭据"]
  D --> S
  R --> M["字段目录 → 映射 → 合成 → 校验"]
  S -->|"试算读取现有快照"| M
  M --> P["试算与差异 / 字段来源"]
  M -->|"正式同步"| W["在线模型复核 → 模型元素 → 实体 → 关系"]
  W --> U["远端 uModel"]
  W --> L["批次结果 / 运行历史 / 成功基线"]
  P --> L
```

浏览器只访问平台，不持有源系统或写入目标凭据。Go 服务同进程提供 API、内嵌静态资源、调度与工作协程；SQLite 文件放在本机持久卷。进程启动先持有数据目录排他锁，再校验密钥、迁移、恢复中断任务和启动调度。镜像单副本，升级先停旧实例。增加副本需要重新设计锁、任务分配和存储。

## 2. 模块边界与依赖

| 建议目录 | 职责与接口 | 约束 |
|---|---|---|
| `cmd/server`、`internal/app` | 组装 Gin、配置、数据库、生命周期、健康检查 | 依赖从入口注入，业务包不访问环境变量 |
| `internal/api`、`auth`、`audit` | OpenAPI DTO、会话、操作与目标授权、请求 ID、审计 | API 不直接拼 SQL、调用采集器或决定写入顺序 |
| `internal/config`、`model` | 版本、规则校验、模型读取、指纹及变更影响 | 目标与兼容指纹共同选择映射 |
| `internal/httpclient`、`connectors/{cmdb,log,metric,trace,alert}` | 认证、分页、原始响应、字段目录、游标 | HTTP 超时和重试有上限；采集器不生成远端实体 |
| `internal/mapping`、`composition` | 纯函数转换、字段来源、关系归并、差异 | 无网络或数据库访问；同一输入与时钟得到相同结果 |
| `internal/jobs`、`scheduler` | 准入、执行、状态推进、定时节拍、失败恢复 | 只有 jobs 能驱动同步写入 |
| `internal/umodel` | 读模型、validate、put、实体与关系分批提交 | 隔离上游协议，返回确定成功、确定失败或未知 |
| `internal/storage`、`migrations` | database/sql、modernc.org/sqlite、版本化 SQL | 事务由应用服务界定。网络调用在事务外 |
| `web/src/{api,router,stores,views,components}` | TypeScript、Vue Router、Pinia、Element Plus、Vite | 生成请求类型，计算结果以 Go 服务为准 |

参考 `semantic-umodel-main/go/internal` 的 adapters、httpclient、umodel、graph 及测试。提取协议处理和测试向量时移除配置文件读取、即时构图、Outbox 和保护字段。Go 的 internal 包需在新模块内重组，禁止依赖开发机绝对路径。旧 Python 仅用于样本对照。旧 SQLite 的 objects、outbox、cursors 不直接导入。切换首轮从配置窗口开始，原 CLI 停止调度以免双写。

### 2.1 核心接口草案

```go
type Connector interface {
    Collect(context.Context, CollectRequest) (RawSnapshot, error)
}
type Transformer interface {
    Convert(RawSnapshot, Rules, Model) ([]Candidate, []Edge, []Issue)
}
type Composer interface {
    Compose([]Candidate, []Edge, Composition, Model) (Graph, []Issue)
}
type Writer interface {
    Check(context.Context, Target, ModelUse) error
    Submit(context.Context, Target, Batch) (Receipt, error)
}
```

以上类型在 `internal/domain` 定义。CollectRequest 包含连接版本、读取参数、窗口截止时刻与游标。RawSnapshot 含 source、observed_at、records、catalog、next_cursor 和采集提示。Candidate 包含实体集全名、业务键、来源、原始记录引用、字段值与逐字段证据。Edge 保存两端的类型和业务键、关系元素与属性。Graph 给出有序模型元素、实体、关系及字段来源。Receipt 给出批次结果与确认数量，error 只描述调用故障，不能单独推断远端是否生效。

### 2.2 前端页面

| 路由 | 用户动作 | 数据依赖 |
|---|---|---|
| `/login` | 登录、过期重登 | 会话及角色 |
| `/sources/:source/discover` | 测试连接、读取快照、字段目录 | 连接版本、独立采集任务 |
| `/sources/:source/collect` | CMDB 勾选或其他来源排除 | 最新快照、采集配置 |
| `/sources/:source/mapping` | 实体、字段、关系、转换预览 | 在线读取模型，草稿预览不改已保存配置 |
| `/sources/:source/input` | 全量试算、本源贡献、提示、差异、确认 | 试算 ID 与有效性 |
| `/sync`、`/sync/:id` | 手动触发、历史、步骤、批次、字段追溯与下载 | 固定任务目标，不从顶栏推断历史 |
| `/settings/:tab` | 工作空间、调度、合成、模型、数据、用户与审计入口 | 权限和配置修订号 |

共享 SourceLayout、StageNav、CatalogTable、RuleEditor、RunDetail。顶栏注明活动目标，查看历史时并列显示当轮目标。切换时清空目标相关缓存，未保存草稿先确认。列表分页；轮询只在运行中执行，离页停止。API 发生 409/412 时保留草稿，展示服务端版本差异。刷新、只读、离线、空数据和错误状态按五份 UI 文档验收。`?demo=1`、角色切换和样本时钟只存在于原型。

## 3. 执行路径和并发

1. **受理**。鉴权并匹配目标、配置修订、幂等键。手动与调度使用同一 Go 用例。V1 每实例最多一个活动任务，覆盖采集、试算、同步与模型应用。SQLite 唯一索引兜底。冲突手动返回 409，定时记录跳过。多名用户可同时查看历史或编辑草稿。
2. **冻结**。一次短事务记录目标、执行人、触发方式、配置版本、模型兼容指纹、来源集、批大小、凭据版本引用和试算依据。活动任务期间拒绝切换目标和修改所用凭据。其他配置通过版本检查写新版本，只影响后续。前端仅显示操作资格，服务端复核。
3. **采集**。同轮共用窗口截止时间，最多五个来源并发；源内按连接器限流并依序翻页。配置默认单请求 20 秒，可重试读取最多 3 次，退避加抖动；尊重取消信号。分页重复、响应不完整、达到禁止截断的上限等按各工程文档判错。按来源独立提交快照。等待全部结果，任一失败则整轮停止。独立采集到此结束。
4. **转换与合成**。试算读指定来源的现有快照，允许未启用来源单独调试；正式同步只用该轮所有启用来源。缺少来源或必填字段、规则无效时停止。计算与最近成功基线、引用试算两份差异。局部试算不报告其他来源消失。预览只读、试算只写本地。
5. **复核与提交**。模型从线上重新读取，核对实际使用的类型、字段及类型、关系端点、存储和关联。不可读、引用缺失或不兼容一律在首次提交前失败。依次提交动态模型元素、所有实体批次、所有关系批次，默认每批 100 条。每次发送前持久化意图，响应后再提交回执。第一处失败或未知即停。
6. **收尾**。只有远端全部确认成功才在同一事务替换本地成功基线、保存统计并结束。运行中退出先停止准入和调度，等待在途请求，超时按批次记录恢复。健康检查不触发远端请求。

| 操作 | 需要可用模型 | 是否调用远端写入 | 准入 |
|---|---|---|---|
| 独立采集 | 否 | 否 | 来源已配置，可未启用 |
| 预览及试算 | 可使用标记时间的缓存 | 否 | 快照与读取参数匹配；离线结果不能用于确认 |
| 输入页同步 | 是 | 是 | 全量成功试算，目标、来源集、快照、配置、模型均未过期；确认后重新采集 |
| 公共同步或调度 | 是 | 是 | 有启用来源且配置完整，执行相同校验 |
| 模型导入、复制、向导应用 | 是，空工作空间也须可读 | 是 | 管理员确认目标，草稿 validate 和差异复核通过 |

调度按上次计划时间推进，间隔默认 300 秒、最小 60 秒；错过的节拍不补跑。重启从下一个节拍开始。整轮重试默认 0；开启时仅对可恢复、明确零写入的故障按设置另起关联任务，目标或配置已变则取消重试。部分写入或未知不自动重发该批，下一次计划或人工全量写入并报告与上次完整基线的差异。消失的记录不删除，部分提交后又消失的对象需单独核查。

## 4. 任务状态与异常恢复

任务种类 `collection / trial / sync / model_apply`。`phase` 依次为 queued、collect、convert、compose、check、write、finish，按任务类型跳过无关阶段。`status` 从 queued 转 running，最终为 succeeded、failed、partial 或 unknown。调度跳过单记 skipped。用 `write_state` 区分远端结果。

| write_state | 判定 | 后续 |
|---|---|---|
| none | 只读任务或能证明没有任何远端提交 | 显示试算成功或具体失败原因 |
| complete | 所有计划批次均确认成功 | sync 推进基线；model_apply 重新读取模型 |
| partial | 已知有成功记录，后续明确失败且无未知批次 | 显示成功范围与失败点 |
| unknown | 超时、断连、存储失败且无法排除部分生效，或崩溃时存在 sending | 优先于 partial；保留已确认数量，提示核查 |

远端没有跨批回滚，`partial_success=false` 只覆盖校验阶段。幂等键包含目标、任务、种类、批次序号、内容摘要；同键重试须内容相同。上游重启可能丢失幂等记录。进程重启时先查未完成任务，若完整批次计划和成功回执均已落库则幂等完成本地收尾；未发送的任务标为失败，其他依上表处理。审计记录恢复原因。SQLite 落盘失败时停止新写入并使就绪检查失败，修复后按相同路径恢复。

## 5. 模型驱动与字段追溯

- **读模型**。用 [uModel 查询约定](../product/umodel-model.md)读取线上元素。保存完整副本及规范化摘要。完整指纹包含元素名、版本、规范化内容；兼容指纹保留结构、类型、关系端点、存储和引用，剔除动态指标列表及其纯版本漂移。仅对象键排序，保留有序路径和优先级。展示完整差异。新结构先匹配该目标旧配置，其次匹配随包 aiops 默认规则，否则留空。显式载入默认后重新校验，不自动覆盖本地编辑。
- **执行规则**。按记录种类确定类型，显式空类型跳过。业务键支持模板、候选路径和常量；解析失败、缺占位符、空键、同源不同对象意外同键均报错。已定义的服务聚合和告警 episode 先归并再校验。按[模型适配](../product/model-adaptation.md)执行 paths、key、rawKey、const、template、derived 和目录声明的整块字段，禁止任意脚本。值 0 和 false 有效。aiops 的 app_code 必填属于其默认映射。
- **身份**。ID 输入为 workspace、environment、类型短名、业务键，复现 Python 默认 JSON 列表分隔符及 UTF-8，按[七组向量](../product/umodel-model.md)验证。实体按类型和键归并，关系按源实体 ID、关系类型、目标实体 ID 归并。配置引用不存在的关系组合为错误；合法映射下个别原始边端点缺失或组合不适用时跳过并解释。禁止空映射回退到硬编码关系。
- **合成**。按配置中 providers 的顺序选择首个完整候选，ID 占位仅计入来源，不单独产生实体。字段按指定提供方、按源独立字段、派生和显式 fallback 求值。关系冲突按固定来源顺序取属性，时间取最大值。派生关系也要校验端点。每个字段保留来源、记录定位、命中路径、观测时间、规则引用及派生输入列表；协议字段指向系统规则。旧快照清理后仍可解释来源，不承诺复原原始值。
- **连接器例外**。[CMDB](../product/cmdb-engineering.md)仅转换勾选设备；[日志](../product/log-engineering.md)记录缩窗与分页；[指标](../product/metric-engineering.md)检查 selector 与 generator，空集不覆盖模型；[Trace](../product/trace-engineering.md)优先依赖聚合，必要时采样、去重；[夜莺](../product/alert-engineering.md)按事件 ID 持久化，按 rule_id、hash、trigger_time 合并且恢复优先。禁止把 ymall 名单或类型名写进通用引擎。

## 6. 发布与运维

- Go 构建时嵌入 Vue 静态产物。路由只对页面导航回退到 index.html。打包 Linux amd64/arm64 可执行文件和非特权容器，固定依赖锁文件。CI 运行格式、类型、单测、竞态、契约、迁移、端到端和离线启动检查。
- 沿用 [部署参数](../product/global-settings.md) `SYNC_LISTEN`、`SYNC_DATA_DIR`、`SYNC_MASTER_KEY_FILE`、`SYNC_LOG_LEVEL`。默认 8080，数据文件 `/data/platform.db`。生产同源 HTTPS 入口。首次管理员通过一次性本地初始化流程创建，凭据不放命令参数或镜像，禁止默认密码。
- 凭据只存密文与密钥版本，密钥文件限服务账号，已有数据缺密钥时拒绝启动。账号口令用带盐的自适应口令哈希。凭据、Authorization、Cookie、完整原始响应从日志、错误和审计中排除。连接测试只访问部署允许的目标，检查重定向目的地，不跨域转发认证信息。
- `/healthz` 表示进程存活，`/readyz` 检查迁移、密钥、数据库及任务恢复；内部监控采集任务时长、按来源失败数、最后完整同步年龄、跳过次数、未知与部分批次数、库与磁盘用量。任务 ID、请求 ID 关联日志，指标标签不含实体 ID。
- 容量按实测每轮增量 × 每天轮数 × 留存天数估算。300 秒间隔每天 288 轮，90 天为 25,920 轮。对重复图与字段证据做内容复用或压缩，按[保留策略](02-database.md)清理；发布前实测磁盘上限、备份时长和长任务跳过率。

## 7. 公共页面与服务边界

| Vue 路由 | Go 读取与写入路径 | 必须保持的约束 |
|---|---|---|
| /overview | overview 聚合目标、调度、最后尝试、完整基线和待核查数 | SQLite 同一只读事务，禁止每次刷新触发五源采集 |
| /results/:runId/:objectId? | results、neighbors、lineage、diff | 按目标和轮次取图，查询只读。缓存以目标、运行、摘要为键，过期不得用新图替代 |
| /quality | quality 列表及 actions | 处理更新按问题版本比较，重检不影响原运行报告 |
| /versions | versions、diff、restore | 按组件重新授权，恢复执行完整保存校验并记录恢复来源 |
| /sync/:runId | steps、batches、reviews | 核查仅追加。unknown 在界面和监控中优先于 partial |

配置层维护目标 revision 和 execution_revision。后者仅在影响执行和切换目标时推进。任务引用冻结版本，正式受理校验最新目标条件和试算资格。运行历史固定 workspace、environment、domain、批大小和模型，按历史引用渲染和导出。参见[版本管理](../product/config-lifecycle.md)。
