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

// 篡改夹具后清单校验必须失败并指出路径；校验对象是复制到临时目录的副本，不动仓库里的文件。
func TestTamperedFixtureIsRejected(t *testing.T) {
	root := testdataRoot(t)
	copyFixtures := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		for _, d := range fixtureDirs {
			if err := os.CopyFS(filepath.Join(dir, d), os.DirFS(filepath.Join(root, d))); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	rewrite := func(t *testing.T, path string, edit func(data []byte) []byte) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, edit(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("数据文件改一字节", func(t *testing.T) {
		dir := copyFixtures(t)
		rewrite(t, filepath.Join(dir, "aiops", "graph.json"), func(data []byte) []byte {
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
		rewrite(t, filepath.Join(dir, "aiops", "manifest.json"), func(data []byte) []byte {
			return []byte(strings.Replace(string(data), `"dangling": 0`, `"dangling": 1`, 1))
		})
		err := verifyDir(filepath.Join(dir, "aiops"), dir)
		if err == nil || !strings.Contains(err.Error(), "记录数") {
			t.Fatalf("应指出记录数不符，实际: %v", err)
		}
	})
}
