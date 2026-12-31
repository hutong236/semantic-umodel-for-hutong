package testkit

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fixtureDirs 是四个带清单的夹具目录：原型快照、aiops 默认样本、示例模型 B、补充样本。
var fixtureDirs = []string{"aiops", "aiops-business", "modelB", "snapshot"}

func TestFixtureManifests(t *testing.T) {
	root := testdataRoot(t)
	repoRoot := filepath.Dir(root)
	for _, dir := range fixtureDirs {
		t.Run(dir, func(t *testing.T) {
			manifest := Load(t, filepath.Join(dir, "manifest.json"))
			Expect(t, []any{manifest.Manifest.CollectedAt, manifest.Manifest.Workspace, manifest.Manifest.Environment, manifest.Manifest.Domain},
				[]any{int64(1798473797), "ymall-test", "prod", "aiops"})
			Expect(t, len(manifest.Manifest.PrototypeSources), 5)

			var m Manifest
			if err := manifest.JSON(&m); err != nil {
				t.Fatal(err)
			}
			if err := verifyDir(filepath.Join(root, dir), repoRoot); err != nil {
				t.Fatal(err)
			}
			// 清单必须登记目录下除 manifest.json 外的全部文件，不能多也不能少
			listed := make([]string, 0, len(m.Files))
			for _, e := range m.Files {
				listed = append(listed, e.Path)
			}
			slices.Sort(listed)
			var onDisk []string
			err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if !d.IsDir() && d.Name() != "manifest.json" {
					rel, err := filepath.Rel(filepath.Join(root, dir), path)
					if err != nil {
						return err
					}
					onDisk = append(onDisk, filepath.ToSlash(rel))
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			slices.Sort(onDisk)
			Expect(t, listed, onDisk)
		})
	}
}

// expected.json 里的数字抄自产品文档；这里核对它与同目录的转换结果和最终图一致。
func TestExpectedCountsMatchFixtures(t *testing.T) {
	type counts struct {
		Entities  int  `json:"entities"`
		Relations int  `json:"relations"`
		Skipped   *int `json:"skipped"`
	}
	type expected struct {
		Convert map[string]counts `json:"convert"`
		Graph   struct {
			Entities  int `json:"entities"`
			Relations int `json:"relations"`
			Dangling  int `json:"dangling"`
		} `json:"graph"`
	}
	type arrays struct {
		Entities  []any `json:"entities"`
		Relations []any `json:"relations"`
		Skipped   []any `json:"skipped"`
		Dangling  []any `json:"dangling"`
	}
	for _, dir := range []string{"aiops", "aiops-business", "modelB"} {
		t.Run(dir, func(t *testing.T) {
			var want expected
			if err := Load(t, filepath.Join(dir, "expected.json")).JSON(&want); err != nil {
				t.Fatal(err)
			}
			for _, source := range slices.Sorted(maps.Keys(want.Convert)) {
				var got arrays
				if err := Load(t, filepath.Join(dir, "convert", source+".json")).JSON(&got); err != nil {
					t.Fatal(err)
				}
				w := want.Convert[source]
				Expect(t, []int{len(got.Entities), len(got.Relations)}, []int{w.Entities, w.Relations})
				if w.Skipped != nil {
					Expect(t, len(got.Skipped), *w.Skipped)
				}
			}
			var graph arrays
			if err := Load(t, filepath.Join(dir, "graph.json")).JSON(&graph); err != nil {
				t.Fatal(err)
			}
			Expect(t, []int{len(graph.Entities), len(graph.Relations), len(graph.Dangling)},
				[]int{want.Graph.Entities, want.Graph.Relations, want.Graph.Dangling})
		})
	}
}

// copyFixtures 把四个带清单的夹具目录复制到临时目录并返回它；返回值既可作 testdata 根，也可作 repoRoot。
func copyFixtures(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, d := range fixtureDirs {
		if err := os.CopyFS(filepath.Join(dir, d), os.DirFS(filepath.Join(testdataRoot(t), d))); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// rewriteFixture 用 edit 的返回值改写 path。
func rewriteFixture(t *testing.T, path string, edit func(data []byte) []byte) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, edit(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 篡改夹具后清单校验必须失败并指出路径；校验对象是复制到临时目录的副本，不动仓库里的文件。
func TestTamperedFixtureIsRejected(t *testing.T) {
	t.Run("数据文件改一字节", func(t *testing.T) {
		dir := copyFixtures(t)
		rewriteFixture(t, filepath.Join(dir, "aiops", "graph.json"), func(data []byte) []byte {
			data[len(data)/2] ^= 0x01
			return data
		})
		err := verifyDir(filepath.Join(dir, "aiops"), dir)
		if err == nil || !strings.Contains(err.Error(), filepath.Join("aiops", "graph.json")) || !strings.Contains(err.Error(), "SHA-256") {
			t.Fatalf("应指出 aiops/graph.json 的 SHA-256 不符，实际: %v", err)
		}
	})
	t.Run("清单记录数被改", func(t *testing.T) {
		dir := copyFixtures(t)
		rewriteFixture(t, filepath.Join(dir, "aiops", "manifest.json"), func(data []byte) []byte {
			return []byte(strings.Replace(string(data), `"dangling": 0`, `"dangling": 1`, 1))
		})
		err := verifyDir(filepath.Join(dir, "aiops"), dir)
		if err == nil || !strings.Contains(err.Error(), "记录数") {
			t.Fatalf("应指出记录数不符，实际: %v", err)
		}
	})
}

// Load 按最近的祖先清单校验：登记在父目录清单里的子目录文件（如 aiops/convert/*.json）不能跳过校验；
// 祖先清单存在但未登记时必须报错；没有任何祖先清单的文件保持不校验。篡改对象是临时副本，不动仓库里的文件。
func TestLoadVerifiesFilesListedInAncestorManifest(t *testing.T) {
	const alert = "aiops/convert/alert.json"
	t.Run("子目录文件按父目录清单校验后返回", func(t *testing.T) {
		f := Load(t, alert)
		entry, ok := f.Manifest.entry("convert/alert.json")
		Expect(t, []any{ok, len(f.Data)}, []any{true, entry.Bytes})
	})
	t.Run("子目录文件改一字节", func(t *testing.T) {
		dir := copyFixtures(t)
		rewriteFixture(t, filepath.Join(dir, filepath.FromSlash(alert)), func(data []byte) []byte {
			data[len(data)/2] ^= 0x01
			return data
		})
		_, err := load(dir, alert)
		if err == nil || !strings.Contains(err.Error(), filepath.FromSlash(alert)) || !strings.Contains(err.Error(), "SHA-256") {
			t.Fatalf("应指出 %s 的 SHA-256 不符，实际: %v", alert, err)
		}
	})
	t.Run("祖先清单存在但未登记该文件", func(t *testing.T) {
		dir := copyFixtures(t)
		if err := os.WriteFile(filepath.Join(dir, "aiops", "convert", "extra.json"), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := load(dir, "aiops/convert/extra.json")
		if err == nil || !strings.Contains(err.Error(), "未登记") || !strings.Contains(err.Error(), "aiops/convert/extra.json") {
			t.Fatalf("应指出清单未登记 aiops/convert/extra.json，实际: %v", err)
		}
	})
	t.Run("没有任何祖先清单的文件不校验", func(t *testing.T) {
		dir := copyFixtures(t)
		for _, name := range []string{"README.md", "id-vectors.json", "third/README.md"} {
			path := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("不是 JSON"), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := load(dir, name); err != nil {
				t.Fatalf("%s 不在任何清单目录下，不应校验，实际: %v", name, err)
			}
		}
	})
}
