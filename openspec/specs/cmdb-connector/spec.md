# cmdb-connector Specification

## Purpose

定义 CMDB 连接器的固定采集协议：按登录、设备模型（all=true）、通用字段、模型分类树、关系类型、设备（分页）、设备关系（分页）的固定顺序采集七份数据并输出含原始记录与字段目录的 RawSnapshot；分页保护、token 失效重登与连接测试的行为边界。连接器只交付原始数据，不做同步范围过滤，不决定实体归属、字段对应与关系元素，零远端写入。

## Requirements

### Requirement: CMDB 连接器按固定协议采集七份数据

`internal/connectors/cmdb` SHALL 按登录、设备模型（all=true）、通用字段、模型分类树、关系类型、设备（分页）、设备关系（分页）的固定顺序采集七份数据，输出含原始记录与字段目录的 RawSnapshot；采集 SHALL NOT 传 `project_id`、SHALL NOT 做同步范围过滤、SHALL NOT 产生任何远端写入；连接器 SHALL NOT 决定实体归属、字段对应与关系元素。

#### Scenario: 七份数据分页读取完整

- **WHEN** 以 testdata/snapshot/cmdb.json 的 59 台设备、112 条关系、62 个模型、12 种关系类型、2 个通用字段、18 个分类构造 mock CMDB 分页响应并执行采集
- **THEN** 各份数据条数与夹具一致，字段目录合并设备模型字段与通用字段，采集过程无范围过滤

#### Scenario: 分页保护生效

- **WHEN** mock 某页返回与之前某页完全相同的内容，或读取页数超过 max_pages
- **THEN** 采集报错终止，不发布残缺快照

#### Scenario: token 失效重登一次

- **WHEN** mock 设备请求先返回 401，重登后返回正常数据
- **THEN** 连接器重登录一次并继续采集；再次 401 时报错终止

#### Scenario: 采集零远端副作用

- **WHEN** 对 mock 请求序检查一次独立采集
- **THEN** 仅出现 CMDB 的 GET 与登录请求，无任何对 uModel 的写请求

### Requirement: 连接测试不落库

POST S/test SHALL 支持临时凭据测试连接（登录后读一次设备模型）且不保存表单与凭据；省略凭据时仅当该目标已保存同地址凭据方可测试；失败响应 SHALL 可定位到接口、HTTP 状态与原因。

#### Scenario: 临时凭据测试不落库

- **WHEN** 以临时凭据调用 POST S/test
- **THEN** 返回测试结果，credentials 表无新增行，响应与日志不含明文秘密
