// Package domain 定义架构文档 2.1 节的共享类型。M0 只落地实体 ID 算法；核心接口类型随 M2 首个消费者一起加入。
package domain

import (
	"crypto/sha1"
	"encoding/hex"
	"strings"

	"uuid"
)

// namespaceURL 是 RFC 9562 附录 C.2 的 NAMESPACE_URL。
var namespaceURL = uuid.MustParse("6ba7b811-9dad-11d1-80b4-00c04fd430c8")

// EntityID 按 docs/product/umodel-model.md 第 7 节计算实体 ID，等价于参考工程的
//
//	uuid.uuid5(uuid.NAMESPACE_URL, json.dumps([workspace, environment, kind, key], ensure_ascii=False)).hex
//
// 返回 32 位小写十六进制，不含连字符。kind 是实体类型短名（如 service），key 是业务键。
// 标准库 uuid 不提供 v5 派生，这里按 RFC 9562 第 5.5 节完成：NAMESPACE_URL 字节接序列化后的名字，
// SHA-1 取前 16 字节，再置版本位 5 与 RFC 4122 变体位。SHA-1 是规范要求，不用于安全目的。
func EntityID(workspace, environment, kind, key string) string {
	name := pythonJSONList(workspace, environment, kind, key)
	input := make([]byte, 0, len(namespaceURL)+len(name))
	input = append(input, namespaceURL[:]...)
	input = append(input, name...)
	sum := sha1.Sum(input)
	var id uuid.UUID
	copy(id[:], sum[:])           // 取 SHA-1 前 16 字节
	id[6] = (id[6] & 0x0f) | 0x50 // 版本 5
	id[8] = (id[8] & 0x3f) | 0x80
	return hex.EncodeToString(id[:])
}

// pythonJSONList 复刻 Python json.dumps(list, ensure_ascii=False) 的默认格式，返回值是 UTF-8 文本：
// 元素之间用逗号加空格分隔；字符串只转义 " \ \b \f \n \r \t，其余 U+0000–U+001F 写成小写 \u00xx；
// U+0020 及以上的字符（含 < > &、U+2028 和非 ASCII）原样输出，不做 Unicode 归一化。
// 不能用 encoding/json 代替：它会转义 < > & 和 U+2028，与参考工程不一致。
func pythonJSONList(parts ...string) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, p := range parts {
		if i > 0 {
			b.WriteString(", ")
		}
		writePythonJSONString(&b, p)
	}
	b.WriteByte(']')
	return b.String()
}

func writePythonJSONString(b *strings.Builder, s string) {
	const hexDigits = "0123456789abcdef"
	b.WriteByte('"')
	for _, r := range s { // 无效 UTF-8 字节按 Go 的 range 语义写成 U+FFFD，与参考工程一致
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				b.WriteString(`\u00`)
				b.WriteByte(hexDigits[r>>4])
				b.WriteByte(hexDigits[r&0x0f])
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}
