// Package testkit 提供读取 testdata/ 夹具与断言期望值的测试辅助，供各里程碑的 Go 测试复用。
//
// 夹具由 docs/development/checks/export-fixtures.js 从离线原型导出，分三层：
// testdata/snapshot/（原型固定快照）、testdata/<样本>/convert/（各来源转换结果）、
// testdata/<样本>/graph.json（最终图）。每个目录的 manifest.json 记录固定采集时钟、身份参数、
// 原型来源摘要和各数据文件的 SHA-256、字节数与记录数（文件顶层每个数组的长度）。
package testkit

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	json "encoding/json/v2"
)

// Fixture 是 testdata/ 下的一个夹具文件。所属目录或最近的祖先目录带 manifest.json 时，Load 已按该清单校验它的摘要、字节数与记录数。
type Fixture struct {
	Name     string   // 相对 testdata/ 的路径，如 aiops/graph.json
	Data     []byte   // 文件原始字节
	Manifest Manifest // 所属清单：最近的祖先目录的 manifest.json；没有任何祖先目录带清单时为零值
}

// JSON 把夹具内容解码到 v。
func (f Fixture) JSON(v any) error {
	return json.Unmarshal(f.Data, v)
}

// Manifest 是夹具目录的 manifest.json：固定采集时钟、身份参数、原型来源摘要和各数据文件的摘要。
type Manifest struct {
	CollectedAt      int64        `json:"collected_at"`
	Workspace        string       `json:"workspace"`
	Environment      string       `json:"environment"`
	Domain           string       `json:"domain"`
	PrototypeSources []FileDigest `json:"prototype_sources"`
	Files            []FileEntry  `json:"files"`
}

// FileDigest 是一个文件的内容摘要。
type FileDigest struct {
	Path   string `json:"path"` // 相对清单所在目录；原型来源则相对仓库根目录
	SHA256 string `json:"sha256"`
}

// FileEntry 是清单中的一个数据文件。Records 是文件顶层每个数组的长度。
type FileEntry struct {
	FileDigest
	Bytes   int            `json:"bytes"`
	Records map[string]int `json:"records"`
}

// Load 读取 testdata/<name>。文件所属目录或最近的祖先目录带 manifest.json 时，先按该清单校验这个文件
// （按相对清单目录的路径定位条目，登记在父目录清单里的子目录文件同样校验）：不一致即终止测试，
// 祖先清单存在但没有登记该文件也终止测试，不静默跳过。没有任何祖先清单的文件（如 testdata/id-vectors.json）按原始字节返回。
func Load(t *testing.T, name string) Fixture {
	t.Helper()
	f, err := load(testdataRoot(t), name)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// LoadBytes 是 Load 的可出错版本：不绑定测试上下文，供测试辅助包（模拟服务等）
// 在构造阶段读取夹具。校验规则与 Load 一致。
func LoadBytes(name string) ([]byte, error) {
	root, err := moduleRoot()
	if err != nil {
		return nil, fmt.Errorf("定位 testdata/: %w", err)
	}
	f, err := load(filepath.Join(root, "testdata"), name)
	if err != nil {
		return nil, err
	}
	return f.Data, nil
}

// load 是 Load 的可出错版本：读取 root/<name>，文件位于 root 之内时按最近的祖先清单校验。
func load(root, name string) (Fixture, error) {
	path := filepath.Join(root, filepath.FromSlash(name))
	data, err := os.ReadFile(path)
	if err != nil {
		return Fixture{}, fmt.Errorf("读取夹具 %s: %w", name, err)
	}
	f := Fixture{Name: name, Data: data}
	if !within(root, path) {
		return f, nil
	}
	manifestDir, raw, err := nearestManifest(root, filepath.Dir(path))
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		return f, nil // 没有任何祖先目录带清单
	default:
		return Fixture{}, fmt.Errorf("读取清单: %w", err)
	}
	manifestPath := filepath.Join(manifestDir, "manifest.json")
	if err := json.Unmarshal(raw, &f.Manifest); err != nil {
		return Fixture{}, fmt.Errorf("解析清单 %s: %w", manifestPath, err)
	}
	if path == manifestPath {
		return f, nil // 清单本身不在清单内，直接返回
	}
	base, err := filepath.Rel(manifestDir, path)
	if err != nil {
		return Fixture{}, fmt.Errorf("定位夹具 %s: %w", name, err)
	}
	entry, ok := f.Manifest.entry(filepath.ToSlash(base))
	if !ok {
		return Fixture{}, fmt.Errorf("清单 %s 未登记 %s", manifestPath, name)
	}
	if err := entry.verify(path); err != nil {
		return Fixture{}, fmt.Errorf("夹具校验失败: %w", err)
	}
	return f, nil
}

// nearestManifest 自 dir 起向上查找（含 dir，止于 limit）最近的 manifest.json，返回其所在目录与内容；
// 范围内没有清单时返回 fs.ErrNotExist。
func nearestManifest(limit, dir string) (string, []byte, error) {
	for {
		raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err == nil {
			return dir, raw, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", nil, err
		}
		if dir == limit {
			return "", nil, fs.ErrNotExist
		}
		dir = filepath.Dir(dir)
	}
}

// within 报告 path 是否位于 base 目录之内（含 base 本身）。
func within(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return false
	}
	rest, escaped := strings.CutPrefix(rel, "..")
	return !escaped || (rest != "" && !strings.HasPrefix(rest, string(filepath.Separator)))
}

func (m Manifest) entry(path string) (FileEntry, bool) {
	for _, e := range m.Files {
		if e.Path == path {
			return e, true
		}
	}
	return FileEntry{}, false
}

// verifyDir 读取 dir/manifest.json，校验清单登记的全部文件；repoRoot 用于定位原型来源文件。
func verifyDir(dir, repoRoot string) error {
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("解析 %s: %w", filepath.Join(dir, "manifest.json"), err)
	}
	for _, e := range m.Files {
		if err := e.verify(filepath.Join(dir, filepath.FromSlash(e.Path))); err != nil {
			return err
		}
	}
	for _, d := range m.PrototypeSources {
		if err := d.verify(filepath.Join(repoRoot, filepath.FromSlash(d.Path))); err != nil {
			return err
		}
	}
	return nil
}

func (e FileEntry) verify(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := e.FileDigest.verifyData(path, data); err != nil {
		return err
	}
	if len(data) != e.Bytes {
		return fmt.Errorf("%s 的字节数与清单不符：清单 %d，实际 %d", path, e.Bytes, len(data))
	}
	records, err := topLevelArrayCounts(data)
	if err != nil {
		return fmt.Errorf("解析 %s: %w", path, err)
	}
	if !reflect.DeepEqual(records, e.Records) {
		return fmt.Errorf("%s 的记录数与清单不符：清单 %v，实际 %v", path, e.Records, records)
	}
	return nil
}

func (d FileDigest) verify(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return d.verifyData(path, data)
}

func (d FileDigest) verifyData(path string, data []byte) error {
	sum := sha256.Sum256(data)
	actual := hex.EncodeToString(sum[:])
	if actual != d.SHA256 {
		return fmt.Errorf("%s 的 SHA-256 与清单不符：清单 %s，实际 %s", path, d.SHA256, actual)
	}
	return nil
}

// topLevelArrayCounts 解析 JSON 对象，返回其顶层每个数组的长度；不是数组的顶层成员不计数。
func topLevelArrayCounts(data []byte) (map[string]int, error) {
	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil {
		return nil, err
	}
	counts := map[string]int{}
	for name, value := range object {
		if array, ok := value.([]any); ok {
			counts[name] = len(array)
		}
	}
	return counts, nil
}

// testdataRoot 返回模块根目录下的 testdata/。Go 测试的工作目录是包目录，所以向上找到 go.mod 为止。
func testdataRoot(t *testing.T) string {
	t.Helper()
	root, err := moduleRoot()
	if err != nil {
		t.Fatalf("定位 testdata/: %v", err)
	}
	return filepath.Join(root, "testdata")
}

func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("当前工作目录不在任何 go.mod 所在的模块内")
		}
		dir = parent
	}
}
