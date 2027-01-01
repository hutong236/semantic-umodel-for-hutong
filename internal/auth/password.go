// Package auth 提供口令哈希、会话签发与校验、登录限速。会话令牌服务端只存 SHA-256
// 摘要；口令用固定常量参数的 argon2id。本包不读环境变量、不感知 HTTP。
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// argon2id 固定常量参数（decisions.md 记录）：64 MiB 内存、3 轮、4 线程。
// V1 不做参数在线调整；升级参数需按格式版本迁移所有口令。
const (
	argonTime    = 3
	argonMemory  = 64 * 1024 // KiB
	argonThreads = 4
	argonKeyLen  = 32
	argonSaltLen = 16
)

// PasswordHasher 以 argon2id 哈希与校验口令。
type PasswordHasher struct{}

func NewPasswordHasher() PasswordHasher { return PasswordHasher{} }

// Hash 生成 PHC 字符串：$argon2id$v=19$m=65536,t=3,p=4$<salt>$<hash>。
func (PasswordHasher) Hash(password string) string {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		panic(fmt.Sprintf("auth: 生成口令盐: %v", err)) // crypto/rand 不可用属于进程级故障
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key))
}

// Verify 校验口令；哈希串非法或参数未知时返回 false（不 panic、不区分原因）。
func (PasswordHasher) Verify(hash, password string) bool {
	parts := strings.Split(hash, "$")
	// "": "argon2id", "v=19", "m=...,t=...,p=...", salt, key
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	var memory uint32
	var iterations uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &threads); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, iterations, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// randomToken 返回 32 字节随机数的 URL 安全 base64 字符串。
func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: 生成随机令牌: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
