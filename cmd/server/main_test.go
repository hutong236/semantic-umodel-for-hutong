// main_test.go：SYNC_TRUSTED_PROXIES 解析口径——空值维持不信任任何代理，
// IP 与 CIDR 网段混合按序保留，非法配置拒绝启动。
package main

import (
	"reflect"
	"testing"
)

func TestTrustedProxiesParsing(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    []string
		wantErr bool
	}{
		{name: "空值维持不信任", raw: "", want: nil},
		{name: "空白值维持不信任", raw: "   ", want: nil},
		{name: "单个 IP", raw: "10.0.0.1", want: []string{"10.0.0.1"}},
		{name: "IPv6 网段", raw: "fd00::/8", want: []string{"fd00::/8"}},
		{
			name: "逗号分隔混合 IP 与网段",
			raw:  "10.0.0.1,192.168.0.0/16,  172.17.0.5 ",
			want: []string{"10.0.0.1", "192.168.0.0/16", "172.17.0.5"},
		},
		{name: "非法网段拒绝启动", raw: "10.0.0.0/xx", wantErr: true},
		{name: "非法 IP 拒绝启动", raw: "not-an-ip", wantErr: true},
		{name: "空项只忽略不报错", raw: "10.0.0.1,,10.0.0.2", want: []string{"10.0.0.1", "10.0.0.2"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := trustedProxies(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("应拒绝非法配置 %q: %v", tc.raw, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("解析 %q: %v", tc.raw, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}
