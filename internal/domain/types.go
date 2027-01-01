// Package domain 定义架构文档 2.1 节的共享类型：核心接口 Connector/Transformer/
// Composer/Writer 及其输入输出。各来源连接器、转换、合成与写入实现只依赖本包类型，
// 不互相 import；业务规则见 docs/development/01-architecture.md 第 2、5 节。
package domain

import (
	"context"
	"time"
)

// 来源枚举（DDL 与 OpenAPI 同步维护）。
const (
	SourceCMDB   = "cmdb"
	SourceLog    = "log"
	SourceMetric = "metric"
	SourceTrace  = "trace"
	SourceAlert  = "alert"
)

// Sources 返回五源固定顺序（cmdb、log、metric、trace、alert）。
func Sources() []string {
	return []string{SourceCMDB, SourceLog, SourceMetric, SourceTrace, SourceAlert}
}

// IsSource 报告 name 是否为合法来源。
func IsSource(name string) bool {
	switch name {
	case SourceCMDB, SourceLog, SourceMetric, SourceTrace, SourceAlert:
		return true
	}
	return false
}

// 任务种类与阶段（runs 表枚举）。
const (
	KindCollection = "collection"
	KindTrial      = "trial"
	KindSync       = "sync"
)

// 批次种类（write_batches.kind）。
const (
	BatchModel    = "model"
	BatchEntities = "entities"
	BatchRelation = "relations"
)

// ConnectionConfig 对齐 OpenAPI Connection schema：来源连接与读取参数。
// Options 是 ReadOptions（各来源自解），由连接器按自身工程文档解释。
type ConnectionConfig struct {
	URL            string         `json:"url"`
	Auth           string         `json:"auth"` // none/basic/login/bearer
	TimeoutSeconds int            `json:"timeout_seconds"`
	Retries        int            `json:"retries"`
	Options        map[string]any `json:"options"`
}

// Credentials 是解密后的来源凭据；只保存在内存，不落日志与审计。
type Credentials struct {
	Username string
	Secret   string // password 或 token 明文
}

// CollectRequest 一次采集请求：连接版本（Generation 冻结的读取参数代次）、
// 读取参数（连接与选项）、窗口截止时刻与游标。
type CollectRequest struct {
	Source      string
	Connection  ConnectionConfig
	Credentials Credentials
	Generation  int64     // 读取参数代次；参数变更后递增
	WindowEnd   time.Time // 本轮共用窗口截止；全量来源即采集时刻
	Cursor      string    // 增量来源的游标；全量来源为空
	MaxRecords  int       // 单来源记录上限保护；0 表示用连接器默认
}

// CatalogField 是字段目录的一行：可取值位置及其覆盖情况。
// Root 为 true 表示来源记录根字段；WithValues 是有多少条记录有值。
type CatalogField struct {
	Name       string  `json:"name"`
	Label      string  `json:"label,omitempty"`
	Type       string  `json:"type,omitempty"`
	Root       bool    `json:"root,omitempty"`
	InModels   []int64 `json:"in_models,omitempty"` // CMDB：出现在哪些设备模型 id
	WithValues int     `json:"with_values"`
	Group      string  `json:"group,omitempty"` // 归属块，如 field_values
}

// RawSnapshot 是一次成功采集的原始层内容：来源、观测时间、有序记录、
// 字段目录、下一游标与采集提示。Records 按记录种类分组（如 cmdb 的
// device_models、common_fields、category_tree、relation_types、devices、relations），
// 每条记录是解析后的 JSON 对象；连接器不做映射、不产生远端实体。
type RawSnapshot struct {
	Source     string
	ObservedAt int64 // Unix 秒，本轮采集成功时间
	Records    map[string][]map[string]any
	Catalog    []CatalogField
	NextCursor string
	Hints      []string
	// BaseURL 是来源基地址（关系证据地址模板的 {url} 占位符）。
	BaseURL string
}

// Count 返回某个记录种类的条数。
func (s RawSnapshot) Count(kind string) int { return len(s.Records[kind]) }

// RecordKind 返回全部记录种类名。
func (s RawSnapshot) RecordKinds() []string {
	kinds := make([]string, 0, len(s.Records))
	for k := range s.Records {
		kinds = append(kinds, k)
	}
	return kinds
}

// FieldEvidence 是一个字段取值的证据：来源、记录定位、命中路径、观测时间、
// 快照 ID 与执行修订（docs/development/02-database.md 第 2 节 lineage 示例）。
type FieldEvidence struct {
	Source     string `json:"source"`
	Record     string `json:"record"`
	Path       string `json:"path"`
	ObservedAt int64  `json:"observed_at"`
	SnapshotID string `json:"snapshot_id,omitempty"`
	Revision   int    `json:"revision,omitempty"`
}

// Candidate 是转换产出的实体候选：实体集全名、业务键、来源、原始记录引用、
// 字段值与逐字段证据。FieldValues 的键是模型为该实体类型声明的字段名，
// 值按映射规范转成文本（可选文本缺失写空字符串，0 与 false 有效）。
type Candidate struct {
	EntitySet   string                   // 实体集全名，如 aiops.application
	Kind        string                   // 实体类型短名，如 application
	Key         string                   // 归一后的业务键
	RawKey      string                   // 归一前的业务键（别名归一前）
	Source      string                   // 提供方
	RecordRef   string                   // 原始记录引用，如 device:54
	Fields      map[string]string        // 目标字段 → 文本值
	FieldMeta   map[string]FieldEvidence // 目标字段 → 证据
	ObservedAt  int64                    // 本候选观测时间（Unix 秒）
	Placeholder bool                     // 仅含 ID 的占位候选（不单独产生实体）
}

// Edge 是转换产出的关系候选：两端类型与业务键、关系类型与属性。
type Edge struct {
	SrcKind    string
	SrcKey     string
	DstKind    string
	DstKey     string
	Type       string // 关系类型，如 runs_on
	Source     string
	RecordRef  string            // 原始关系记录引用
	Fields     map[string]string // 关系属性（evidence_url 等）
	FieldMeta  map[string]FieldEvidence
	ObservedAt int64
}

// Issue 是转换/合成阶段的问题报告，对齐 OpenAPI Issue schema。
// Skip 携带被跳过原始关系的结构化原因（run_outputs 内部保存；API DTO 不输出）。
type Issue struct {
	Level   string      `json:"level"` // info/warning/error
	Source  string      `json:"source,omitempty"`
	Code    string      `json:"code"`
	Message string      `json:"message"`
	Path    string      `json:"path,omitempty"`
	Record  string      `json:"record,omitempty"`
	Skip    *SkipReason `json:"skip,omitempty"`
}

// Severity 报告 Issue 是否阻断（error 阻断，warning 与 info 不阻断）。
func (i Issue) Blocking() bool { return i.Level == "error" }

// SkipReason 是一条被跳过的原始关系及其原因（逐条可解释）。
type SkipReason struct {
	RecordRef string `json:"record_ref"`
	Type      string `json:"type"`
	TypeName  string `json:"type_name,omitempty"`
	Src       string `json:"src,omitempty"`
	Dst       string `json:"dst,omitempty"`
	SrcName   string `json:"src_name,omitempty"`
	DstName   string `json:"dst_name,omitempty"`
	Reason    string `json:"reason"`
	Detail    string `json:"detail,omitempty"`
	// Silent 为 true 表示两端均不在范围内，不计入提示。
	Silent bool `json:"silent,omitempty"`
}

// EntitySet 是模型里的实体集（规范化摘要）。
type EntitySet struct {
	Name   string       // 全名，如 aiops.application
	Kind   string       // 短名，如 application
	Label  string       // 显示名，如 应用
	Fields []ModelField // 声明的业务字段（不含公共字段与协议字段）
}

// ModelField 是实体集声明的字段。
type ModelField struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Label string `json:"label,omitempty"`
}

// RelationElem 是模型里的关系元素：起点类型、关系类型、终点类型。
type RelationElem struct {
	Name string // 全名，如 aiops.application_runs_on_resource
	Type string // 关系类型，如 runs_on
	Src  string // 起点实体集全名
	Dst  string // 终点实体集全名
}

// Model 是规范化后的线上模型：实体集与关系元素及两份指纹。
type Model struct {
	Workspace     string
	DomainName    string
	EntitySets    []EntitySet    // 全名有序
	Relations     []RelationElem // 全名有序
	Fingerprint   string         // 完整指纹（元素名、版本、规范化内容）
	Compatibility string         // 兼容指纹（结构、类型、关系端点、存储与引用）
	Document      map[string]any // 完整副本（查询响应原样）
	ReadAt        int64          // 本次读取时间（Unix 秒）
}

// EntitySetByName 按全名查找实体集。
func (m Model) EntitySetByName(name string) (EntitySet, bool) {
	for _, es := range m.EntitySets {
		if es.Name == name {
			return es, true
		}
	}
	return EntitySet{}, false
}

// RelationsOf 返回关系类型匹配的全部关系元素（有序）。
func (m Model) RelationsOf(relType string) []RelationElem {
	out := []RelationElem{}
	for _, r := range m.Relations {
		if r.Type == relType {
			out = append(out, r)
		}
	}
	return out
}

// Composition 是合成的输入：合成规则配置（模型适配第 4 节）加运行身份上下文。
// 身份上下文（工作空间、环境、domain、观测时钟）由任务层从冻结的运行上下文注入，
// 纯函数本身不读数据库与配置文件。
type Composition struct {
	// 规则配置（OpenAPI Composition schema 形态）。
	Providers         map[string][]string
	Fields            map[string]map[string]OwnerRule
	DerivedRelations  []DerivedRelation
	KeepAlive         map[string]int64
	ServiceKeys       []string
	Aliases           map[string]string
	ApplicationCmdbID string
	// 身份与运行上下文。
	Workspace   string
	Environment string
	DomainName  string
	ObservedAt  int64 // 本轮观测时钟（Unix 秒）
	Now         int64 // 计算差异/统计用的当前时钟
}

// OwnerRule 是一个目标字段的归属规则（OpenAPI FieldOwner）。
type OwnerRule struct {
	Mode     string         `json:"mode"` // source/perSource/key/derived/const/template
	Source   string         `json:"source,omitempty"`
	Derived  string         `json:"derived,omitempty"`
	Value    any            `json:"value,omitempty"`
	Template string         `json:"template,omitempty"`
	Fallback *OwnerFallback `json:"fallback,omitempty"`
}

// OwnerFallback 是一层回退规则。
type OwnerFallback struct {
	Mode   string `json:"mode"`
	Source string `json:"source,omitempty"`
	Value  any    `json:"value,omitempty"`
}

// DerivedRelation 是派生关系规则（M2a 仅执行 aiops 默认的应用 contains 服务）。
type DerivedRelation struct {
	Type  string
	Src   map[string]any
	When  map[string]any
	Attrs map[string]ValueRule
}

// Graph 是合成结果：有序模型元素、实体、关系（写入协议记录）及字段来源。
// Entities 与 Relations 即可发送的写入协议记录；Lineage 按对象 ID 与字段名组织。
type Graph struct {
	Workspace   string
	Environment string
	DomainName  string
	RunID       string
	ObservedAt  int64
	Elements    []map[string]any
	Entities    []map[string]any
	Relations   []map[string]any
	// Lineage：对象 ID → 字段名 → 规则名与证据输入。
	Lineage map[string]map[string]LineageEntry
	// Skipped 记录本轮未输出的边（逐条原因），供 results/issues 呈现。
	Skipped []SkipReason
	// IsBaselineEligible 标记该图是否满足基线资格：只有全部批次确认成功的
	// 完整成功图才推进基线（合成层恒为完整图，最终由 T5 按批次回执判定）。
	IsBaselineEligible bool
}

// LineageEntry 是一个对象字段的证据条目。
type LineageEntry struct {
	Rule   string          `json:"rule"`
	Inputs []FieldEvidence `json:"inputs"`
}

// HasBaseline 标记与基线差异时是否有基线可比较。
type DiffResult struct {
	HasBaseline bool
	Added       []map[string]any
	Removed     []map[string]any
	Changed     []map[string]any
}

// TargetRef 是写入目标：地址、工作空间、环境与 domain。
type TargetRef struct {
	Endpoint    string
	Workspace   string
	Environment string
	DomainName  string
	Token       string
}

// Target 别名，供 Writer 接口使用。
type Target = TargetRef

// ModelUse 是写入前在线核对的实际引用清单。
type ModelUse struct {
	EntitySets []string            // 引用的实体集全名
	Fields     map[string][]string // 实体集全名 → 引用的字段名
	Relations  []RelationElem      // 引用的关系元素（含端点）
}

// Batch 是一次提交的批次。
type Batch struct {
	Kind           string // model/entities/relations
	Seq            int    // 顺序号，跨种类连续
	Records        []map[string]any
	IdempotencyKey string
}

// ReceiptState 是批次回执三态：确定成功、确定失败、结果未知。
type ReceiptState string

const (
	ReceiptConfirmed ReceiptState = "confirmed"
	ReceiptRejected  ReceiptState = "rejected"
	ReceiptUnknown   ReceiptState = "unknown"
)

// ItemResult 是批次内一条记录的回执。
type ItemResult struct {
	OK      bool
	Code    string
	Message string
}

// Receipt 是批次结果与确认数量。Submit 返回的 error 只描述调用故障
// （网络、超时），不能单独推断远端是否生效——远端生效状态以 Receipt.State 为准。
type Receipt struct {
	State    ReceiptState
	Accepted int
	Failed   int
	Items    []ItemResult
}

// Writer 是 uModel 写入协议适配（架构 §2.1）：写前在线核对 + 按批提交。
type Writer interface {
	Check(ctx context.Context, target Target, use ModelUse) error
	Submit(ctx context.Context, target Target, batch Batch) (Receipt, error)
}

// Connector 是来源采集器（架构 §2.1）。
type Connector interface {
	Collect(ctx context.Context, req CollectRequest) (RawSnapshot, error)
}

// Transformer 是转换器（架构 §2.1）；Convert 为纯函数。
type Transformer interface {
	Convert(snapshot RawSnapshot, rules Rules, model Model) ([]Candidate, []Edge, []Issue)
}

// Composer 是合成器（架构 §2.1）；Compose 为纯函数。
type Composer interface {
	Compose(candidates []Candidate, edges []Edge, comp Composition, model Model) (Graph, []Issue)
}

// Rules 是统一结构的映射配置（模型适配第 3 节）：实体映射、业务键、字段映射、
// 关系映射，加采集配置（哪些原始记录进入转换）。JSON 键名与 OpenAPI Mapping /
// Selection schema 一致。
type Rules struct {
	Entities  []EntityRule           `json:"entities"`
	Keys      map[string]ValueRule   `json:"keys"`
	Fields    map[string][]ValueRule `json:"fields"`
	Relations []RelationRule         `json:"relations"`
	Params    map[string]any         `json:"params,omitempty"`
	Selection Selection              `json:"selection"`
}

// Selection 是采集配置：CMDB 是必填的同步范围，其余来源是排除清单
// （sync-engine.md 第 3 节）。转换时生效，不在采集时生效。
type Selection struct {
	IncludeDeviceIDs []int64  `json:"include_device_ids,omitempty"`
	ExcludeServices  []string `json:"exclude_services,omitempty"`
	ExcludeRules     []string `json:"exclude_rules,omitempty"`
}

// EntityRule 是一条实体映射：记录种类 → 实体类型（空字符串表示不转换）。
type EntityRule struct {
	Record     string `json:"record"`
	EntityType string `json:"entityType"`
}

// ValueRule 是取值规则（OpenAPI ValueRule）。
type ValueRule struct {
	Name      string   `json:"name,omitempty"`
	Mode      string   `json:"mode"` // paths/key/rawKey/template/derived/const/block
	Required  bool     `json:"required,omitempty"`
	Paths     []string `json:"paths,omitempty"`
	Normalize bool     `json:"normalize,omitempty"`
	Template  string   `json:"template,omitempty"`
	Derived   string   `json:"derived,omitempty"`
	Value     any      `json:"value,omitempty"`
	Block     string   `json:"block,omitempty"`
	Default   any      `json:"default,omitempty"`
}

// RelationRule 是一条关系映射：CMDB 关系类型（from）→ 模型关系元素类型（type）
// 与属性模板。
type RelationRule struct {
	From    string               `json:"from"`
	Type    string               `json:"type"`
	Attrs   map[string]ValueRule `json:"attrs,omitempty"`
	Params  map[string]any       `json:"params,omitempty"`
	Enabled *bool                `json:"enabled,omitempty"`
}

// Enabled 报告该关系映射是否启用（缺省启用）。
func (r RelationRule) IsEnabled() bool { return r.Enabled == nil || *r.Enabled }

// RunRequest 是统一任务入口的准入请求。
type RunRequest struct {
	Kind              string // collection/trial/sync
	TriggerType       string // manual/schedule/retry
	ActorID           string
	TargetID          string
	Sources           []string // 试算或采集的来源；sync 由启用集合决定
	Entry             string   // sync 的入口：manual/input
	TrialID           string   // input 入口引用的试算
	IdempotencyKey    string
	IdempotencyScope  string // 用户、方法、规范路径与目标的组合
	IdempotencyDigest string // 请求体与 If-Match 的摘要；同键不同内容拒绝复用
	ConfirmWorkspace  string
	RequestID         string // 访问日志与受理审计的关联 ID；可为空（调度触发）
	WindowEnd         time.Time
}
