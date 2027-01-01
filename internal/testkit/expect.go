package testkit

import (
	"reflect"
	"testing"
)

// Expect 断言 got 与 want 深度相等；失败时打印两者的完整内容并终止测试。
// 典型用法：testkit.Expect(t, []int{len(entities), len(relations), skipped}, []int{7, 7, 1})。
func Expect(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("期望值不一致\n got: %#v\nwant: %#v", got, want)
	}
}
