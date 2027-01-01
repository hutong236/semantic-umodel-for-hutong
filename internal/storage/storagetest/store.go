// Package storagetest 供其他包的测试组装已迁移的临时存储，不进入生产路径。
package storagetest

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/storage"
)

// MustOpen 在临时目录打开一个完成迁移的空库，测试结束时自动关闭。
func MustOpen(t *testing.T, name string) *storage.Store {
	t.Helper()
	store, err := Open(t, name)
	if err != nil {
		t.Fatalf("打开存储失败: %v", err)
	}
	return store
}

// Open 在临时目录打开存储但不注册清理，供需要自行管理生命周期的测试使用。
func Open(t *testing.T, name string) (*storage.Store, error) {
	t.Helper()
	return storage.Open(context.Background(), filepath.Join(t.TempDir(), name))
}
