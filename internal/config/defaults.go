// Package config 携带随产品发布的默认值：aiops 默认映射与合成规则
// （模型适配第 4、5 节：默认映射按 aiops 模型预填，换模型后由用户重新配置）。
// 本包不读环境变量与数据库；转换代码不引用这里的默认值之外的业务对应关系。
package config

import "github.com/hutong236/semantic-umodel-for-hutong/internal/domain"

// DefaultCMDBSelection 返回 aiops 默认样本的 CMDB 采集配置（D1：54、59、60、55、56、57、58）。
func DefaultCMDBSelection() []int64 {
	return []int64{54, 59, 60, 55, 56, 57, 58}
}

// DefaultCMDBMapping 返回 aiops 默认映射（cmdb-engineering.md 5.4–5.6）。
func DefaultCMDBMapping() domain.Rules {
	enabled := true
	return domain.Rules{
		Entities: []domain.EntityRule{
			{Record: "22", EntityType: "application"},
			{Record: "*", EntityType: "resource"},
		},
		Keys: map[string]domain.ValueRule{
			"application": {Mode: "template", Template: "cmdb:{id}"},
			"resource":    {Mode: "template", Template: "cmdb:{id}"},
			"service":     {Mode: "paths", Paths: []string{"field_values.service_name"}, Normalize: true},
		},
		Fields: map[string][]domain.ValueRule{
			"application": {
				{Name: "cmdb_id", Mode: "paths", Paths: []string{"id"}},
				{Name: "display_name", Mode: "paths", Paths: []string{"name"}},
				{Name: "status", Mode: "paths", Paths: []string{"status"}},
				{Name: "owner", Mode: "paths", Paths: []string{"field_values.owner"}},
				{Name: "department", Mode: "paths", Paths: []string{"field_values.department"}},
				{Name: "version", Mode: "paths", Paths: []string{"field_values.version"}},
				{Name: "app_code", Mode: "paths", Paths: []string{"field_values.app_code"}, Required: true},
			},
			"service": {
				{Name: "cmdb_id", Mode: "paths", Paths: []string{"id"}},
				{Name: "display_name", Mode: "paths", Paths: []string{"name"}},
				{Name: "status", Mode: "paths", Paths: []string{"status"}},
				{Name: "owner", Mode: "paths", Paths: []string{"field_values.owner"}},
				{Name: "department", Mode: "paths", Paths: []string{"field_values.department"}},
				{Name: "version", Mode: "paths", Paths: []string{"field_values.version"}},
				{Name: "service_key", Mode: "paths", Paths: []string{"field_values.service_name"}, Required: true},
			},
			"resource": {
				{Name: "cmdb_id", Mode: "paths", Paths: []string{"id"}},
				{Name: "display_name", Mode: "paths", Paths: []string{"name"}},
				{Name: "status", Mode: "paths", Paths: []string{"status"}},
				{Name: "owner", Mode: "paths", Paths: []string{"field_values.owner"}},
				{Name: "department", Mode: "paths", Paths: []string{"field_values.department"}},
				{Name: "version", Mode: "paths", Paths: []string{"field_values.version"}},
				{Name: "resource_type", Mode: "paths", Paths: []string{"model_category"}},
				{Name: "hostname", Mode: "paths", Paths: []string{"field_values.hostname"}},
				{Name: "ip_address", Mode: "paths", Paths: []string{"field_values.ip_address", "field_values.IP"}},
			},
		},
		Relations: []domain.RelationRule{
			{From: "contains", Type: "contains", Enabled: &enabled,
				Attrs: map[string]domain.ValueRule{"evidence_url": {Mode: "template", Template: "{url}/devices/{source_device_id}"}}},
			{From: "runs_on", Type: "runs_on", Enabled: &enabled,
				Attrs: map[string]domain.ValueRule{"evidence_url": {Mode: "template", Template: "{url}/devices/{source_device_id}"}}},
			{From: "depends_on", Type: "depends_on", Enabled: &enabled,
				Attrs: map[string]domain.ValueRule{"evidence_url": {Mode: "template", Template: "{url}/devices/{source_device_id}"}}},
			{From: "belongs_to", Type: "belongs_to", Enabled: &enabled,
				Attrs: map[string]domain.ValueRule{"evidence_url": {Mode: "template", Template: "{url}/devices/{source_device_id}"}}},
		},
	}
}

// DefaultComposition 返回 aiops 默认合成规则（sync-engine.md 4.1、4.2 与 9 节 S4；
// model-adaptation 第 4 节示例结构）。派生关系规则按文档形状保留，执行在 M3 落地。
func DefaultComposition(workspace, environment, domainName string, observedAt int64) domain.Composition {
	return domain.Composition{
		Providers: map[string][]string{
			"application": {"cmdb"},
			"service":     {"cmdb", "log", "metric", "trace", "alert"},
			"resource":    {"cmdb"},
			"dataset":     {"log", "metric", "trace"},
			"alert":       {"alert"},
		},
		Fields: map[string]map[string]domain.OwnerRule{
			"service": {
				"service_key":         {Mode: "source", Source: "cmdb"},
				"display_name":        {Mode: "source", Source: "cmdb"},
				"cmdb_id":             {Mode: "source", Source: "cmdb"},
				"owner":               {Mode: "source", Source: "cmdb"},
				"status":              {Mode: "source", Source: "cmdb"},
				"department":          {Mode: "source", Source: "cmdb"},
				"version":             {Mode: "source", Source: "cmdb"},
				"service_name_log":    {Mode: "perSource"},
				"service_name_metric": {Mode: "perSource"},
				"service_name_trace":  {Mode: "perSource"},
				"service_name_alert":  {Mode: "perSource"},
				"identity_status":     {Mode: "derived", Derived: "identityStatus"},
			},
		},
		DerivedRelations: []domain.DerivedRelation{
			{
				Type: "contains",
				Src:  map[string]any{"entityType": "application", "keyTemplate": "cmdb:{application_cmdb_id}"},
				When: map[string]any{"keyIn": "serviceKeys", "needs": "applicationCmdbId"},
				Attrs: map[string]domain.ValueRule{
					"evidence_kind": {Mode: "const", Value: "configured_application_membership"},
				},
			},
		},
		KeepAlive:         map[string]int64{"application": 86400, "service": 86400, "resource": 86400, "dataset": 86400, "alert": 604800, "contains": 86400, "affects": 604800, "default": 86400},
		ServiceKeys:       []string{"yshop-mall", "yshop-gateway", "yshop-auth", "yshop-gen", "yshop-weixin", "yshop-monitor", "yshop-upms", "yshop-umps", "yshop-xxljob", "yshop-h5", "yshop-admin"},
		Aliases:           map[string]string{},
		ApplicationCmdbID: "54",
		Workspace:         workspace,
		Environment:       environment,
		DomainName:        domainName,
		ObservedAt:        observedAt,
		Now:               observedAt,
	}
}
