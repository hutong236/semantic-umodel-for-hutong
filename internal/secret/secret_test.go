package secret

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/hutong236/semantic-umodel-for-hutong/internal/testkit"
)

func writeKeyFile(t *testing.T, path string, content []byte, perm os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, content, perm); err != nil {
		t.Fatalf("写密钥文件: %v", err)
	}
}

func TestLoadGeneratesKeyForEmptyDatabase(t *testing.T) {
	dir := t.TempDir()
	m, err := Load(context.Background(), dir, "", false)
	if err != nil {
		t.Fatalf("空库自动生成密钥失败: %v", err)
	}
	keyPath := filepath.Join(dir, DefaultKeyFile)
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("密钥文件未生成: %v", err)
	}
	testkit.Expect(t, info.Mode().Perm().String(), "-rw-------") // 0600，仅服务账号可读
	if len(m.KeyID()) == 0 {
		t.Fatalf("key_id 为空")
	}
	// 重启复用同一密钥文件。
	again, err := Load(context.Background(), dir, "", false)
	if err != nil {
		t.Fatalf("重启加载密钥: %v", err)
	}
	testkit.Expect(t, again.KeyID(), m.KeyID())
}

func TestLoadRefusesWhenDataExistsWithoutKey(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(context.Background(), dir, "", true); err == nil {
		t.Fatalf("已有数据缺密钥应拒绝启动")
	}
	// 不生成新密钥覆盖。
	if _, err := os.Stat(filepath.Join(dir, DefaultKeyFile)); !os.IsNotExist(err) {
		t.Fatalf("拒绝启动时不得生成密钥文件")
	}
}

func TestLoadUsesConfiguredKeyFile(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "custom.key")
	writeKeyFile(t, keyPath, []byte("AAECAwQFBgcICQ==\n"), 0o600) // 不是合法密钥内容也不该被改写
	if _, err := Load(context.Background(), dir, keyPath, true); err == nil {
		t.Fatalf("非法密钥内容应报错")
	}
	// 内容不变（缺密钥/坏密钥路径不得自动改写既有文件）。
	got, err := os.ReadFile(keyPath)
	if err != nil || !bytes.Equal(got, []byte("AAECAwQFBgcICQ==\n")) {
		t.Fatalf("既有密钥文件被改写: %q err=%v", got, err)
	}
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	dir := t.TempDir()
	m, err := Load(context.Background(), dir, "", false)
	if err != nil {
		t.Fatalf("加载密钥: %v", err)
	}
	aad := "t1\x00umodel"
	nonce, ciphertext, err := m.Encrypt(aad, []byte("s3cret-password"))
	if err != nil {
		t.Fatalf("加密: %v", err)
	}
	plain, err := m.Decrypt(m.KeyID(), aad, nonce, ciphertext)
	if err != nil {
		t.Fatalf("解密: %v", err)
	}
	testkit.Expect(t, string(plain), "s3cret-password")
	// nonce 不复用。
	nonce2, _, err := m.Encrypt(aad, []byte("s3cret-password"))
	if err != nil {
		t.Fatalf("二次加密: %v", err)
	}
	testkit.Expect(t, bytes.Equal(nonce, nonce2), false)
}

func TestDecryptRejectsTamperedCiphertext(t *testing.T) {
	dir := t.TempDir()
	m, err := Load(context.Background(), dir, "", false)
	if err != nil {
		t.Fatalf("加载密钥: %v", err)
	}
	aad := "t1\x00cmdb"
	nonce, ciphertext, err := m.Encrypt(aad, []byte("payload"))
	if err != nil {
		t.Fatalf("加密: %v", err)
	}
	tampered := append([]byte{}, ciphertext...)
	tampered[0] ^= 0x01
	if _, err := m.Decrypt(m.KeyID(), aad, nonce, tampered); err == nil {
		t.Fatalf("密文篡改应解密失败")
	}
	if _, err := m.Decrypt(m.KeyID(), "t1\x00alert", nonce, ciphertext); err == nil {
		t.Fatalf("AAD 不匹配应解密失败")
	}
	if _, err := m.Decrypt(m.KeyID(), aad, nonce[:11], ciphertext); err == nil {
		t.Fatalf("nonce 长度非法应解密失败")
	}
}

func TestDecryptRejectsUnknownKeyID(t *testing.T) {
	dir := t.TempDir()
	m, err := Load(context.Background(), dir, "", false)
	if err != nil {
		t.Fatalf("加载密钥: %v", err)
	}
	nonce, ciphertext, err := m.Encrypt("a\x00b", []byte("x"))
	if err != nil {
		t.Fatalf("加密: %v", err)
	}
	// 用另一把密钥的 Manager 模拟密钥轮换后读取旧凭据。
	other, err := Load(context.Background(), t.TempDir(), "", false)
	if err != nil {
		t.Fatalf("加载第二把密钥: %v", err)
	}
	testkit.Expect(t, other.KeyID() == m.KeyID(), false)
	if _, err := other.Decrypt(m.KeyID(), "a\x00b", nonce, ciphertext); err == nil {
		t.Fatalf("未知 key_id 应解密失败")
	}
}
