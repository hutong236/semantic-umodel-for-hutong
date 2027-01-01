package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// frozenContext 是 T1 冻结的执行上下文（runs.context），02-database.md 第 1 节：
// 固定工作空间、环境、domain、来源、配置引用、模型摘要、批大小及试算依据。
type frozenContext struct {
	Workspace   string   `json:"workspace"`
	Environment string   `json:"environment"`
	Domain      string   `json:"domain"`
	Sources     []string `json:"sources"`
	BatchSize   int      `json:"batch_size"`
	Entry       string   `json:"entry,omitempty"`
	TrialID     string   `json:"trial_id,omitempty"`
	// 配置引用：冻结修订号与兼容指纹。
	Revision          int               `json:"revision"`
	ExecutionRevision int               `json:"execution_revision"`
	Compatibility     string            `json:"compatibility,omitempty"`
	ModelFingerprint  string            `json:"model_fingerprint,omitempty"`
	ConnectionDigests map[string]string `json:"connection_digests,omitempty"`
	// 试算依据（entry=input 时）。
	Trial struct {
		RunID             string   `json:"run_id,omitempty"`
		SnapshotIDs       []string `json:"snapshot_ids,omitempty"`
		Generations       []int64  `json:"generations,omitempty"`
		ExecutionRevision int      `json:"execution_revision,omitempty"`
		Compatibility     string   `json:"compatibility,omitempty"`
	} `json:"trial,omitempty"`
}

func (f frozenContext) toJSON() string {
	raw, _ := json.Marshal(f)
	return string(raw)
}

// sourceConfigs 是按冻结修订解析出的单来源配置（不含秘密）。
type sourceConfigs struct {
	Connection domain.ConnectionConfig `json:"connection"`
	Selection  domain.Selection        `json:"selection"`
	Rules      domain.Rules            `json:"rules"`
}

// loadFrozenContext 解析运行上下文。
func loadFrozenContext(raw string) (frozenContext, error) {
	var f frozenContext
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		return frozenContext{}, fmt.Errorf("jobs: 解析运行上下文: %w", err)
	}
	return f, nil
}

// loadSourceConfigs 读取来源在冻结修订处的配置（只更新指定组件，其他组件按版本回溯）。
func loadSourceConfigs(ctx context.Context, store *storage.Store, targetID string, f frozenContext, source string) (sourceConfigs, error) {
	var out sourceConfigs
	// 连接：component=connection source=<source>，无兼容指纹。
	body, _, err := store.LatestConfig(ctx, targetID, "connection", source, "", f.Revision)
	if err == nil {
		if err := json.Unmarshal(body, &out.Connection); err != nil {
			return out, fmt.Errorf("jobs: 解析 %s 连接配置: %w", source, err)
		}
	} else if err != storage.ErrNotFound {
		return out, fmt.Errorf("jobs: 读取 %s 连接配置: %w", source, err)
	} else {
		return out, fmt.Errorf("jobs: 来源 %s 未配置连接", source)
	}
	// selection。
	selBody, _, err := store.LatestConfig(ctx, targetID, "selection", source, "", f.Revision)
	if err == nil {
		if err := json.Unmarshal(selBody, &out.Selection); err != nil {
			return out, fmt.Errorf("jobs: 解析 %s 采集配置: %w", source, err)
		}
	} else if err != storage.ErrNotFound {
		return out, fmt.Errorf("jobs: 读取 %s 采集配置: %w", source, err)
	}
	// mapping：按兼容指纹回溯。
	mapBody, _, err := store.LatestConfig(ctx, targetID, "mapping", source, f.Compatibility, f.Revision)
	if err == nil {
		if err := json.Unmarshal(mapBody, &out.Rules); err != nil {
			return out, fmt.Errorf("jobs: 解析 %s 映射配置: %w", source, err)
		}
	} else if err != storage.ErrNotFound {
		return out, fmt.Errorf("jobs: 读取 %s 映射配置: %w", source, err)
	}
	out.Rules.Selection = out.Selection
	return out, nil
}

// loadComposition 读取合成规则配置。
func loadComposition(ctx context.Context, store *storage.Store, targetID string, f frozenContext) (domain.Composition, error) {
	comp := domain.Composition{
		Workspace: f.Workspace, Environment: f.Environment, DomainName: f.Domain,
		ObservedAt: 0, Now: 0,
	}
	body, _, err := store.LatestConfig(ctx, targetID, "composition", "", f.Compatibility, f.Revision)
	if err != nil {
		if err == storage.ErrNotFound {
			return comp, nil // 未配置时以默认空规则合成
		}
		return comp, fmt.Errorf("jobs: 读取合成规则: %w", err)
	}
	var stored struct {
		Providers         map[string][]string `json:"providers"`
		KeepAlive         map[string]int64    `json:"keepAlive"`
		ServiceKeys       []string            `json:"serviceKeys"`
		Aliases           map[string]string   `json:"aliases"`
		ApplicationCmdbID string              `json:"applicationCmdbId"`
		Fields            map[string]map[string]struct {
			Mode    string `json:"mode"`
			Source  string `json:"source"`
			Derived string `json:"derived"`
			Value   any    `json:"value"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(body, &stored); err != nil {
		return comp, fmt.Errorf("jobs: 解析合成规则: %w", err)
	}
	comp.Providers = stored.Providers
	comp.KeepAlive = stored.KeepAlive
	comp.ServiceKeys = stored.ServiceKeys
	comp.Aliases = stored.Aliases
	comp.ApplicationCmdbID = stored.ApplicationCmdbID
	for kind, fields := range stored.Fields {
		if comp.Fields == nil {
			comp.Fields = map[string]map[string]domain.OwnerRule{}
		}
		comp.Fields[kind] = map[string]domain.OwnerRule{}
		for name, rule := range fields {
			comp.Fields[kind][name] = domain.OwnerRule{Mode: rule.Mode, Source: rule.Source, Derived: rule.Derived, Value: rule.Value}
		}
	}
	return comp, nil
}

// getCredentials 解密来源凭据；未配置时返回空凭据（auth=none 时合法）。
func getCredentials(ctx context.Context, store *storage.Store, secrets secretManager, targetID, owner string) (domain.Credentials, error) {
	row, err := store.Credential(ctx, targetID, owner)
	if err != nil {
		if err == storage.ErrNotFound {
			return domain.Credentials{}, nil
		}
		return domain.Credentials{}, fmt.Errorf("jobs: 读取凭据: %w", err)
	}
	aad := targetID + "\x00" + owner
	plaintext, err := secrets.Decrypt(row.KeyID, aad, row.Nonce, row.Ciphertext)
	if err != nil {
		return domain.Credentials{}, fmt.Errorf("jobs: 解密凭据: %w", err)
	}
	var payload struct {
		Username string `json:"username"`
		Secret   string `json:"secret"`
		Token    string `json:"token"`
	}
	if err := json.Unmarshal(plaintext, &payload); err != nil {
		return domain.Credentials{}, fmt.Errorf("jobs: 解析凭据载荷: %w", err)
	}
	creds := domain.Credentials{Username: payload.Username, Secret: payload.Secret}
	if payload.Token != "" {
		creds.Secret = payload.Token
	}
	return creds, nil
}

// connectionDigest 计算连接配置的稳定摘要（代次判定用）。
func connectionDigest(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
