// Package secret 管理主密钥与凭据加密（docs/development/01-architecture.md 第 6 节、
// docs/product/global-settings.md G3）：
//   - 主密钥来自 SYNC_MASTER_KEY_FILE；未指定且空库时在数据目录自动生成（0600）；
//     已有数据缺密钥拒绝启动，绝不生成新密钥覆盖旧数据；
//   - 凭据仅以 AES-256-GCM 密文入库（key_id、nonce、ciphertext），AAD 绑定目标与 owner。
//
// 本包不读环境变量：SYNC_MASTER_KEY_FILE 的取值由入口装配层解析后注入。
package secret

import (
	"bufio"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// keySize 是主密钥长度（AES-256）。
const keySize = 32

// DefaultKeyFile 是未指定 SYNC_MASTER_KEY_FILE 时的数据目录内默认密钥文件名。
const DefaultKeyFile = "master.key"

var (
	// ErrMissingKeyForData 表示已有数据但找不到主密钥，必须拒绝启动。
	ErrMissingKeyForData = errors.New("secret: 已有数据但缺少主密钥，拒绝启动")
	// ErrUnknownKeyID 表示密文使用的 key_id 与当前主密钥不符（密钥已轮换或库与密钥不匹配）。
	ErrUnknownKeyID = errors.New("secret: 密文 key_id 与当前主密钥不匹配")
)

// Manager 持有主密钥，提供加密与解密。
type Manager struct {
	key   []byte
	keyID string
}

// Load 按启动顺序规则取得主密钥：
//   - keyFile 非空：只从该文件读取；不存在或内容非法直接报错（操作员显式指定的路径
//     不允许被程序悄悄改写）；
//   - keyFile 为空：默认 dataDir/DefaultKeyFile；存在则读取；缺失时仅当 dbHasData=false
//     才生成新密钥（0600），否则按 ErrMissingKeyForData 拒绝启动。
//
// dbHasData 由入口装配层依据迁移探测结果传入（user_version>=1 即已有数据）。
func Load(_ context.Context, dataDir, keyFile string, dbHasData bool) (*Manager, error) {
	path := keyFile
	generateIfMissing := false
	if path == "" {
		path = filepath.Join(dataDir, DefaultKeyFile)
		generateIfMissing = !dbHasData
	}
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
	case errors.Is(err, os.ErrNotExist):
		if !generateIfMissing {
			if keyFile == "" {
				return nil, fmt.Errorf("secret: %w (文件 %s 不存在)", ErrMissingKeyForData, path)
			}
			return nil, fmt.Errorf("secret: 指定的密钥文件不存在: %s", keyFile)
		}
		if err := writeNewKeyFile(path); err != nil {
			return nil, err
		}
		if raw, err = os.ReadFile(path); err != nil {
			return nil, fmt.Errorf("secret: 读取新生成的密钥文件: %w", err)
		}
	default:
		return nil, fmt.Errorf("secret: 读取密钥文件 %s: %w", path, err)
	}

	key, err := decodeKey(raw)
	if err != nil {
		return nil, fmt.Errorf("secret: 密钥文件 %s 内容非法: %w", path, err)
	}
	id := sha256.Sum256(key)
	return &Manager{key: key, keyID: "k" + base64.RawURLEncoding.EncodeToString(id[:8])}, nil
}

// writeNewKeyFile 生成 32 字节随机密钥并以 base64 文本落盘，权限 0600（仅服务账号可读）。
func writeNewKeyFile(path string) error {
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return fmt.Errorf("secret: 生成随机密钥: %w", err)
	}
	encoded := base64.StdEncoding.EncodeToString(key) + "\n"
	if err := os.WriteFile(path, []byte(encoded), 0o600); err != nil {
		return fmt.Errorf("secret: 写入密钥文件 %s: %w", path, err)
	}
	// 已存在的目录可能是宽松权限，文件本身按 0600 复核（umask 兜底）。
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("secret: 收紧密钥文件权限: %w", err)
	}
	return nil
}

// decodeKey 接受 base64 单行（含可选注释行）或 32 字节原始内容。
func decodeKey(raw []byte) ([]byte, error) {
	scanner := bufio.NewScanner(strings.NewReader(string(raw)))
	scanner.Buffer(make([]byte, 0, 64), 4096)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, err := base64.StdEncoding.DecodeString(line)
		if err != nil {
			return nil, fmt.Errorf("解码 base64: %w", err)
		}
		if len(key) != keySize {
			return nil, fmt.Errorf("密钥长度 %d 字节，应为 %d", len(key), keySize)
		}
		return key, nil
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(raw) == keySize { // 原始二进制格式
		return raw, nil
	}
	return nil, errors.New("文件中没有可用的密钥行")
}

// KeyID 返回当前主密钥的稳定标识，随凭据一同落库；不含密钥材料。
func (m *Manager) KeyID() string { return m.keyID }

// Encrypt 以 AES-256-GCM 加密明文，返回一次性 nonce 与密文。aad 绑定上下文
// （建议 target_id + "\x00" + owner），防止密文被挪用。
func (m *Manager) Encrypt(aad string, plaintext []byte) (nonce, ciphertext []byte, err error) {
	gcm, err := m.cipher()
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, fmt.Errorf("secret: 生成 nonce: %w", err)
	}
	return nonce, gcm.Seal(nil, nonce, plaintext, []byte(aad)), nil
}

// Decrypt 校验 AAD 后解密；密文被篡改、nonce 长度非法或 key_id 不匹配均返回错误。
func (m *Manager) Decrypt(keyID, aad string, nonce, ciphertext []byte) ([]byte, error) {
	if keyID != m.keyID {
		return nil, ErrUnknownKeyID
	}
	gcm, err := m.cipher()
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, fmt.Errorf("secret: nonce 长度 %d 非法，应为 %d", len(nonce), gcm.NonceSize())
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, []byte(aad))
	if err != nil {
		return nil, fmt.Errorf("secret: 解密失败（密文损坏或 AAD 不匹配）: %w", err)
	}
	return plain, nil
}

func (m *Manager) cipher() (cipher.AEAD, error) {
	block, err := aes.NewCipher(m.key)
	if err != nil {
		return nil, fmt.Errorf("secret: 初始化 AES: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secret: 初始化 GCM: %w", err)
	}
	return gcm, nil
}
