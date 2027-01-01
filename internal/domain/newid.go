package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// NewID 生成平台内部对象（用户、目标、审计行等）的不透明字符串 ID：
// 12 字节 crypto/rand 随机数的十六进制，24 字符小写。远端实体 ID 走 EntityID 规则，
// 两者用途不同，不共享生成逻辑。
func NewID() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("domain: 生成随机 ID: %v", err)) // crypto/rand 不可用属于进程级故障
	}
	return hex.EncodeToString(buf)
}
