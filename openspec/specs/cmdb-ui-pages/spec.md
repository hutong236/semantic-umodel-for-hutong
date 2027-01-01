# cmdb-ui-pages Specification

## Purpose

定义 CMDB 子系统五个页面（发现、采集配置、映射配置、输入）与同步公共页的前端行为（cmdb-ui.md 详设 + 架构 §2.2）：六条登录后路由共享 SourceLayout/StageNav，未采集成功时后续阶段置灰；发现页连接表单、测试连接、立即采集（202 轮询）与七份只读原始数据；采集配置勾选与 If-Match 保存；映射配置四页签与 If-Match + If-Model-Match + If-Snapshot-Match 三条件保存；输入页试算轮询、资格失效置灰与 confirm_workspace 确认写入；运行详情轮询与 partial/unknown/readback 呈现；错误信封统一解析与凭据脱敏。

## Requirements

### Requirement: 五页路由与阶段导航骨架

平台 SHALL 提供 /sources/cmdb/discover、/sources/cmdb/collect、/sources/cmdb/mapping、/sources/cmdb/input、/sync、/sync/:run_id 六个登录后路由，共享 SourceLayout 与 StageNav；未采集成功时采集配置、映射配置入口 SHALL 置灰并提示先完成采集，两份配置未保存时输入入口 SHALL 提示先保存；StageNav 四步状态（当前/已完成/未开始）与核心指标 SHALL 按当前草稿实时计算，有未保存修改时注明「按未保存的修改计算」。

#### Scenario: 未采集时后续阶段置灰

- **WHEN** 登录后目标从未成功采集，访问 /sources/cmdb/collect
- **WHEN** 页面渲染
- **THEN** 采集配置、映射配置、输入入口置灰并提示先完成一次采集，发现页可正常使用

#### Scenario: 阶段指标随草稿更新

- **WHEN** 在采集配置页勾选设备后查看 StageNav
- **THEN** 「已选 N」按当前草稿实时更新，且导航条注明按未保存修改计算

### Requirement: 发现页连接、采集与原始数据

发现页 SHALL 在未配置连接时以连接表单为主体（地址、认证方式、用户名、密码、高级项 login_path/token_path/timeout_seconds/retries 及逐项校验文案），保存成功后表单收进「连接设置」弹窗；测试连接 SHALL 显示成功条数或失败的接口、HTTP 状态与原因且不保存表单；立即采集 SHALL 提交 202 并轮询 GET R 至终态，采集期间展示采集状态行，失败时保留上次快照的数据时间并标红原因；原始数据 SHALL 按七份页签展示只读目录，页签名带条数，行详情与筛选按 cmdb-ui.md 2.3。

#### Scenario: 首次进入显示连接表单

- **WHEN** 未配置连接时进入发现页
- **THEN** 主体为连接表单，保存成功提示「已保存」并切换到原始数据视图

#### Scenario: 采集失败保留旧快照

- **WHEN** 立即采集任务失败
- **THEN** 页头数据时间仍为上次成功快照，并显示本次失败原因

#### Scenario: 原始数据只读分页

- **WHEN** 打开设备页签并筛选
- **THEN** 记录经 records 分页接口读取，界面无任何修改原始数据的入口

### Requirement: 采集配置页勾选与保存

采集配置页 SHALL 以复选表格勾选设备并实时更新右侧已选清单、按实体类型计数与相关关系统计；保存 SHALL 校验非空且设备 id 不重复，发送 If-Match 修订条件；已选设备不在原始数据时 SHALL 允许保存并显示警告清单；409/412 时 SHALL 保留草稿并展示服务端版本差异。

#### Scenario: 空选择被阻止

- **WHEN** 未勾选任何设备时点击保存
- **THEN** 保存被前端校验阻止并提示不能为空，未发出请求

#### Scenario: 修订冲突保留草稿

- **WHEN** 保存返回 412
- **THEN** 草稿勾选状态保留，界面展示服务端版本差异提示

### Requirement: 映射配置页四页签与三条件保存

映射配置页 SHALL 提供实体映射、字段映射、关系映射、转换预览四页签且四页签内容一起保存；实体映射含「其余设备模型」默认行与「不转换」选项；字段映射按实体类型列出模型字段、必填开关（app_code/service_key 固定为开）、有序候选路径与实时取值情况；关系映射从当前模型关系元素读选项并按端点组合置灰不可选类型；保存 SHALL 同时发送 If-Match、If-Model-Match（编辑时完整模型指纹）与 If-Snapshot-Match（当前快照 ID），缺条件 428、不一致 412、模型不可用 503 SHALL 分别呈现且草稿保留；模型离线（cached）时 SHALL 展示副本与读取时间并禁止保存；校验错误 SHALL 阻止保存、警告 SHALL 弹窗确认后放行。

#### Scenario: 保存携带三条件头

- **WHEN** 设计者点击保存映射配置
- **THEN** PUT S/mapping 请求头同时包含 If-Match、If-Model-Match、If-Snapshot-Match

#### Scenario: 模型离线禁止保存

- **WHEN** GET P/model 返回 cached=true
- **THEN** 页面显示模型副本与读取时间并提示无法刷新，保存按钮禁用

#### Scenario: 模型指纹冲突提示

- **WHEN** 保存返回 412 且 details 标明模型变更
- **THEN** 提示模型已更新、草稿保留，不自动覆盖本地编辑

### Requirement: 输入页试算与确认写入

输入页 SHALL 显示写入目标工作空间、数据时间与配置时间，缺前置条件时显示对应入口；试算 SHALL 提交 202 并轮询至终态，结果按结论条与实体/关系/跳过的关系/提示与错误/写入内容页签呈现；试算资格失效或配置数据变更后 SHALL 标「已过期」并置灰写入按钮；「同步并写入」SHALL 弹窗确认并要求输入目标工作空间名（confirm_workspace 精确匹配），文案写明整轮同步、本页试算数只是本子系统部分、进行中不可重复触发，确认后携带 Idempotency-Key 提交并跳转同步详情。

#### Scenario: 试算过期写入置灰

- **WHEN** 试算成功后重新采集产生新快照
- **THEN** 输入页试算结果标为已过期，写入按钮置灰并要求重新试算

#### Scenario: 确认弹窗工作空间匹配

- **WHEN** 输入的工作空间名与目标工作空间不一致
- **THEN** 前端拦截提示，不发出 POST P/sync-runs

#### Scenario: 确认后跳转同步详情

- **WHEN** 确认写入被受理（202）
- **THEN** 页面跳转 /sync/:run_id，RunDetail 开始轮询该运行

### Requirement: 运行详情页轮询与报告呈现

RunDetail SHALL 在运行非终态时按 2 秒间隔轮询 GET R（连续失败退避至 10 秒），终态或离页停止；SHALL 呈现 steps、batches、issues、results（可按 part/source 检索）、diff（against=trial|baseline）、lineage/neighbors 入口与 summary.readback 核对结果；partial SHALL 显示成功范围与失败点，unknown SHALL 优先于 partial 显示结果未知提示，均不显示全量成功；409 TRIAL_STALE、404 信封、410 过期产物 SHALL 按错误码呈现。

#### Scenario: 轮询至终态并离页停止

- **WHEN** 打开运行中任务的详情页后离开该路由
- **THEN** 轮询定时器停止，不再发出 GET R 请求

#### Scenario: partial 与 unknown 文案区分

- **WHEN** 查看 write_state=partial 与 unknown 的运行
- **THEN** partial 显示已确认批次与失败批次，unknown 显示结果未知优先提示，两者均不显示全量成功

#### Scenario: readback 核对展示

- **WHEN** 同步成功且 summary.readback 存在
- **THEN** 详情页显示 matched/mismatched/unavailable 状态与计划、回读数量，mismatched 附差异清单

### Requirement: 界面错误呈现与脱敏

五页 SHALL 统一解析错误信封：401 跳登录、403 提示权限不自动重发、409 JOB_BUSY 打开当前任务、429 按返回等待时间退避、500/503 展示 request_id 并保留失败现场；所有页面 SHALL NOT 显示密码、凭据或未脱敏敏感值，密码字段保存后仅显示已设置掩码。

#### Scenario: 会话过期重新登录

- **WHEN** 任一页面请求返回 401
- **THEN** 跳转登录页并在登录后回到原页面，不自动重发失败请求

#### Scenario: 密码掩码回显

- **WHEN** 连接配置已保存密码后再次打开连接设置
- **THEN** 密码框不显示明文，仅显示已设置掩码
