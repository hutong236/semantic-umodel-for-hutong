// m2helpers.go：M2 处理器与服务共用的小工具与审计动作常量。
package api

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/audit"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// 审计动作（audit_logs.action 自由文本，按前缀分组）。
const (
	auditActionConfigSave = "config.save"
	auditActionCollect    = "run.collect"
	auditActionTrial      = "run.trial"
	auditActionSync       = "run.sync"
)

func auditEntryFor(actor storage.User, targetID, action string, detail map[string]any) audit.Entry {
	return audit.Entry{
		TargetID: targetID, ActorID: actor.ID, Action: action, Resource: "config",
		Detail: detail,
	}
}

// errorsAs 是 errors.As 的本地别名（保持 handlers 内无多余 import）。
func errorsAs(err error, target any) bool { return errors.As(err, target) }

// loadSnapshot 解压快照载荷。
func loadSnapshot(row storage.SnapshotRow) (storage.SnapshotPayload, error) {
	var p storage.SnapshotPayload
	if err := storage.DecodeGzipJSON(row.Payload, &p); err != nil {
		return p, err
	}
	return p, nil
}

// parseModelFromDocument 从模型副本 JSON 解析规范化模型。
func parseModelFromDocument(workspace, domainName, document string, readAt int64) (domain.Model, error) {
	return model.ParseQueryResponse(workspace, domainName, []byte(document), readAt)
}

// stringsTrimQuote 去掉条件头的成对引号。
func stringsTrimQuote(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && strings.HasPrefix(v, `"`) && strings.HasSuffix(v, `"`) {
		return v[1 : len(v)-1]
	}
	return v
}

// connectionInput 到 domain.ConnectionConfig 的转换。
func (in connectionInput) toDomain() domain.ConnectionConfig {
	opts := in.Options
	if opts == nil {
		opts = map[string]any{}
	}
	return domain.ConnectionConfig{
		URL: in.URL, Auth: in.Auth, TimeoutSeconds: in.TimeoutSeconds,
		Retries: in.Retries, Options: opts,
	}
}

// jsonRawOf 序列化为 json.RawMessage。
func jsonRawOf(v any) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}
