package domain

import (
	"regexp"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

// documentedVectors 抄自 docs/product/umodel-model.md 第 7 节（workspace=ymall，environment=prod）。
var documentedVectors = []struct{ kind, key, id string }{
	{"application", "cmdb:54", "0f597b3349a35192a0f5439db2fe0558"},
	{"service", "yshop-mall", "09b8876149a55f0ab669e7a37c861d48"},
	{"service", "yshop-gateway", "0457c7cc2f565f019f52a67618e54bf2"},
	{"resource", "cmdb:60", "43a55cb814f851c5b9db8ada20f8d848"},
	{"resource", "cmdb:59", "90a90748c048567ea4bea7ac38f4c949"},
	{"dataset", "metric:service-metrics", "90d9640ed4615dd58cfb06f9a6bd789a"},
	{"dataset", "log:app-log-*", "d1e6294d6c9e5b5a9c59787316ae0503"},
}

func TestEntityIDDocumentedVectors(t *testing.T) {
	for _, v := range documentedVectors {
		t.Run(v.kind+"/"+v.key, func(t *testing.T) {
			testkit.Expect(t, EntityID("ymall", "prod", v.kind, v.key), v.id)
		})
	}
}

func TestEntityIDSerialization(t *testing.T) {
	// Python json.dumps 的默认分隔符是逗号加空格
	testkit.Expect(t, pythonJSONList("ymall", "prod", "service", "yshop-mall"), `["ymall", "prod", "service", "yshop-mall"]`)
}

// idVectors 是 testdata/id-vectors.json 的向量；期望值由参考工程的 stable_id 生成。
type idVector struct {
	Name        string `json:"name"`
	Workspace   string `json:"workspace"`
	Environment string `json:"environment"`
	Kind        string `json:"kind"`
	Key         string `json:"key"`
	Serialized  string `json:"serialized"`
	ID          string `json:"id"`
}

func TestEntityIDVectors(t *testing.T) {
	var doc struct {
		Vectors []idVector `json:"vectors"`
	}
	if err := testkit.Load(t, "id-vectors.json").JSON(&doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Vectors) < len(documentedVectors) {
		t.Fatalf("id-vectors.json 只有 %d 组向量", len(doc.Vectors))
	}
	byKey := make(map[string]idVector, len(doc.Vectors))
	for _, v := range doc.Vectors {
		byKey[v.Workspace+"|"+v.Environment+"|"+v.Kind+"|"+v.Key] = v
	}
	for _, d := range documentedVectors {
		v, ok := byKey["ymall|prod|"+d.kind+"|"+d.key]
		if !ok || v.ID != d.id {
			t.Errorf("id-vectors.json 缺少或不一致于文档向量 %s/%s", d.kind, d.key)
		}
	}
	for _, v := range doc.Vectors {
		t.Run(v.Name, func(t *testing.T) {
			testkit.Expect(t, pythonJSONList(v.Workspace, v.Environment, v.Kind, v.Key), v.Serialized)
			testkit.Expect(t, EntityID(v.Workspace, v.Environment, v.Kind, v.Key), v.ID)
		})
	}
}

func TestEntityIDFormat(t *testing.T) {
	format := regexp.MustCompile(`^[0-9a-f]{32}$`)
	base := EntityID("ymall", "prod", "service", "yshop-mall")
	if !format.MatchString(base) {
		t.Fatalf("EntityID 输出不是 32 位小写十六进制: %q", base)
	}
	testkit.Expect(t, EntityID("ymall", "prod", "service", "yshop-mall"), base) // 同一输入结果相同
	// 四个分量任一变化，结果都不同
	for _, alt := range [][4]string{
		{"ymall-test", "prod", "service", "yshop-mall"},
		{"ymall", "test", "service", "yshop-mall"},
		{"ymall", "prod", "resource", "yshop-mall"},
		{"ymall", "prod", "service", "yshop-gateway"},
	} {
		got := EntityID(alt[0], alt[1], alt[2], alt[3])
		if !format.MatchString(got) || got == base {
			t.Errorf("EntityID(%v) = %q，应为与 %q 不同的 32 位小写十六进制", alt, got, base)
		}
	}
}

// 原型导出的 graph.json 用清单记录的工作空间 ymall-test 计算 ID；同一业务键在 ymall 下的 ID 不同。
func TestEntityIDMatchesFixtureGraph(t *testing.T) {
	graph := testkit.Load(t, "aiops/graph.json")
	var g struct {
		Entities []struct {
			ID         string `json:"__entity_id__"`
			ServiceKey string `json:"service_key"`
		} `json:"entities"`
	}
	if err := graph.JSON(&g); err != nil {
		t.Fatal(err)
	}
	m := graph.Manifest
	testkit.Expect(t, []string{m.Workspace, m.Environment}, []string{"ymall-test", "prod"})
	var ids []string
	for _, e := range g.Entities {
		if e.ServiceKey == "yshop-mall" {
			ids = append(ids, e.ID)
		}
	}
	testkit.Expect(t, ids, []string{EntityID(m.Workspace, m.Environment, "service", "yshop-mall")})
	testkit.Expect(t, ids[0] == EntityID("ymall", "prod", "service", "yshop-mall"), false)
}
