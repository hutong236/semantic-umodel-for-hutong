// Package modeltest 供其他包的测试复用 aiops 模型夹具；不进入生产路径。
package modeltest

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/domain"
	"github.com/hutong236/semantic-umodel-for-hutong/internal/model"
)

// AiopsQueryResponse 返回 aiops 查询响应夹具的原始字节（workspace=ymall-test，
// 与夹具身份参数一致）。
func AiopsQueryResponse(t *testing.T) []byte {
	t.Helper()
	raw, err := AiopsQueryBytes()
	if err != nil {
		t.Fatalf("读取 aiops 模型夹具: %v", err)
	}
	return raw
}

// AiopsQueryBytes 是 AiopsQueryResponse 的可出错版本，供非测试进程内的模拟
// uModel 等使用方复用。
func AiopsQueryBytes() ([]byte, error) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		return nil, os.ErrInvalid
	}
	// 本文件位于 internal/model/modeltest/，夹具在 internal/model/testdata/。
	path := filepath.Join(filepath.Dir(thisFile), "..", "testdata", "aiops-query.json")
	return os.ReadFile(path)
}

// AiopsModel 解析夹具并返回 aiops 规范化模型。
func AiopsModel(t *testing.T) domain.Model {
	t.Helper()
	m, err := model.ParseQueryResponse("ymall-test", "aiops", AiopsQueryResponse(t), 1798473797)
	if err != nil {
		t.Fatalf("解析 aiops 模型夹具: %v", err)
	}
	return m
}
