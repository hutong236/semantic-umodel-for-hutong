package model

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/httpclient"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// ErrModelUnavailable 表示模型完全不可读且无本地副本（GET P/model 返回 503）。
var ErrModelUnavailable = errors.New("model: 模型不可读且无本地副本")

func sha256hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// Reader 读取线上模型并维护本地副本。
type Reader struct {
	HTTP  *httpclient.Client
	Store *storage.Store
	Now   func() time.Time
}

// Read 从线上查询接口读取模型并保存完整副本；读取失败但存在副本时返回
// cached=true 的副本（read_at 为原值）；完全无副本返回 ErrModelUnavailable。
// targetID 是本地目标 ID（副本按目标隔离保存），target 是远端地址与身份。
func (r *Reader) Read(ctx context.Context, targetID string, target domain.Target) (domain.Model, bool, error) {
	now := r.Now().Unix()
	body := map[string]any{"query": QueryStatement}
	res, err := r.HTTP.PostJSON(ctx, queryURL(target), nil, body)
	if err != nil {
		return r.readCached(ctx, targetID, target, err)
	}
	if !res.OK() {
		return r.readCached(ctx, targetID, target, fmt.Errorf("query 响应 %d", res.Status))
	}
	m, err := ParseQueryResponse(target.Workspace, target.DomainName, res.Body, now)
	if err != nil {
		return r.readCached(ctx, targetID, target, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(res.Body, &doc); err != nil {
		return domain.Model{}, false, fmt.Errorf("model: 响应副本解析: %w", err)
	}
	m.Document = doc
	if err := r.saveSnapshot(ctx, targetID, m); err != nil {
		return domain.Model{}, false, err
	}
	return m, false, nil
}

// readCached 降级路径：读取最新副本。ErrModelUnavailable 在无副本时返回。
func (r *Reader) readCached(ctx context.Context, targetID string, target domain.Target, cause error) (domain.Model, bool, error) {
	snap, err := r.Store.LatestModelSnapshot(ctx, targetID)
	if errors.Is(err, storage.ErrNotFound) {
		return domain.Model{}, false, fmt.Errorf("%w (%v)", ErrModelUnavailable, cause)
	}
	if err != nil {
		return domain.Model{}, false, err
	}
	m, err := ParseQueryResponse(target.Workspace, target.DomainName, []byte(snap.Document), snap.ReadAt)
	if err != nil {
		return domain.Model{}, false, fmt.Errorf("%w: 副本解析失败 (%v)", ErrModelUnavailable, err)
	}
	return m, true, nil
}

// saveSnapshot 保存完整副本：相同完整指纹刷新读取时间；读取失败不覆盖（调用方保证）。
func (r *Reader) saveSnapshot(ctx context.Context, targetID string, m domain.Model) error {
	raw, err := json.Marshal(m.Document)
	if err != nil {
		return fmt.Errorf("model: 序列化模型副本: %w", err)
	}
	return r.Store.UpsertModelSnapshot(ctx, storage.ModelSnapshotRow{
		ID:            domain.NewID(),
		TargetID:      targetID,
		Fingerprint:   m.Fingerprint,
		Compatibility: m.Compatibility,
		Document:      string(raw),
		ReadAt:        m.ReadAt,
	})
}

// queryURL 构造查询端点地址：工作空间按 URL 路径段编码（含空格等字符的
// 工作空间也能正确请求）。
func queryURL(target domain.Target) string {
	return target.Endpoint + "/api/v1/query/" + url.PathEscape(target.Workspace) + "/execute"
}
