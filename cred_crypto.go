package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// 查分平台账号密码（zh / pw）在存储层加密：AES-256-GCM，密钥放在独立文件里，
// 与 data.json 分离，单独拿到 data.json 无法还原原始密码。
// 注意：平台登录必须使用明文密码，因此密钥与密文都泄露时仍可还原 —— 这是可逆加密的固有限制。
const credCipherPrefix = "enc:v1:"

var (
	credKeyOnce sync.Once
	credKey     []byte
	credKeyErr  error
)

func credKeyFilePath() string {
	if p := strings.TrimSpace(os.Getenv("CRED_KEY_FILE")); p != "" {
		return p
	}
	storePath := strings.TrimSpace(os.Getenv("JSON_STORE_PATH"))
	if storePath == "" {
		storePath = "data.json"
	}
	if abs, err := filepath.Abs(storePath); err == nil {
		return filepath.Join(filepath.Dir(abs), "cred.key")
	}
	return "cred.key"
}

func decodeCredKey(text string) ([]byte, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, false
	}
	if b, err := hex.DecodeString(text); err == nil && len(b) == 32 {
		return b, true
	}
	if b, err := base64.StdEncoding.DecodeString(text); err == nil && len(b) == 32 {
		return b, true
	}
	return nil, false
}

func credEncryptionKey() ([]byte, error) {
	credKeyOnce.Do(func() {
		if env := strings.TrimSpace(os.Getenv("CRED_KEY")); env != "" {
			if key, ok := decodeCredKey(env); ok {
				credKey = key
				return
			}
			credKeyErr = fmt.Errorf("CRED_KEY 必须是 32 字节密钥的 hex 或 base64")
			return
		}
		path := credKeyFilePath()
		if raw, err := os.ReadFile(path); err == nil {
			if key, ok := decodeCredKey(string(raw)); ok {
				credKey = key
				return
			}
			credKeyErr = fmt.Errorf("凭据密钥文件 %s 格式无效（需 32 字节 hex）", path)
			return
		} else if !os.IsNotExist(err) {
			credKeyErr = fmt.Errorf("读取凭据密钥失败: %w", err)
			return
		}
		buf := make([]byte, 32)
		if _, err := io.ReadFull(rand.Reader, buf); err != nil {
			credKeyErr = fmt.Errorf("生成凭据密钥失败: %w", err)
			return
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			credKeyErr = fmt.Errorf("创建凭据密钥目录失败: %w", err)
			return
		}
		if err := os.WriteFile(path, []byte(hex.EncodeToString(buf)), 0600); err != nil {
			credKeyErr = fmt.Errorf("写入凭据密钥失败: %w", err)
			return
		}
		credKey = buf
	})
	return credKey, credKeyErr
}

func encryptSecret(plain string) string {
	if plain == "" || strings.HasPrefix(plain, credCipherPrefix) {
		return plain
	}
	key, err := credEncryptionKey()
	if err != nil {
		log.Printf("! 凭据加密不可用（保持原值，请检查密钥配置）: %v", err)
		return plain
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		log.Printf("! 凭据加密初始化失败: %v", err)
		return plain
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		log.Printf("! 凭据加密初始化失败: %v", err)
		return plain
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		log.Printf("! 凭据加密随机数失败: %v", err)
		return plain
	}
	sealed := gcm.Seal(nil, nonce, []byte(plain), []byte("scorebot-cred-v1"))
	return credCipherPrefix + base64.RawStdEncoding.EncodeToString(append(nonce, sealed...))
}

func decryptSecret(value string) string {
	if !strings.HasPrefix(value, credCipherPrefix) {
		return value
	}
	key, err := credEncryptionKey()
	if err != nil {
		log.Printf("! 凭据解密不可用: %v", err)
		return ""
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(value, credCipherPrefix))
	if err != nil {
		log.Printf("! 凭据密文格式错误")
		return ""
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return ""
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return ""
	}
	if len(raw) < gcm.NonceSize() {
		return ""
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte("scorebot-cred-v1"))
	if err != nil {
		log.Printf("! 凭据解密失败（密钥不匹配或数据损坏）")
		return ""
	}
	return string(plain)
}

// encryptCredentialFields 就地加密 map 里的 zh / pw，返回是否有改动。
func encryptCredentialFields(m map[string]any) bool {
	changed := false
	for _, field := range []string{"zh", "pw"} {
		raw, ok := m[field]
		if !ok {
			continue
		}
		text, ok := raw.(string)
		if !ok || text == "" || strings.HasPrefix(text, credCipherPrefix) {
			continue
		}
		m[field] = encryptSecret(text)
		changed = true
	}
	return changed
}

// decryptCredentialFields 就地解密 map 里的 zh / pw（兼容历史明文）。
func decryptCredentialFields(m map[string]any) {
	for _, field := range []string{"zh", "pw"} {
		if text, ok := m[field].(string); ok && strings.HasPrefix(text, credCipherPrefix) {
			m[field] = decryptSecret(text)
		}
	}
}

// cloneMapShallow 复制顶层 map，避免加密时改动调用方手里的数据。
func cloneMapShallow(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// cloneUserForWrite 复制用户记录及 bound_accounts 快照，并加密其中的 zh / pw。
// 对已开启零知识保护（存在 vaults）的账号，敏感字段直接剥离，绝不落盘。
func cloneUserForWrite(userKey string, data map[string]any) map[string]any {
	out := cloneMapShallow(data)
	if out == nil {
		return nil
	}
	vaults := vaultIDsForUserWrite(userKey, data)
	if len(vaults) > 0 {
		// 7net token 属于登录凭据，vault 账号只保留在进程内存中，不写入磁盘。
		delete(out, "token")
		curID := asString(out["account_id"])
		if curID == "" {
			curID = vaultStoredCurrentID(userKey)
		}
		if curID != "" && vaults[curID] {
			delete(out, "zh")
			delete(out, "pw")
		}
		if archives, ok := out["bound_accounts"].(map[string]any); ok {
			newArchives := make(map[string]any, len(archives))
			for key, raw := range archives {
				snap := cloneMapShallow(asMap(raw))
				if vaults[key] {
					delete(snap, "zh")
					delete(snap, "pw")
					delete(snap, "token")
				}
				encryptCredentialFields(snap)
				newArchives[key] = snap
			}
			out["bound_accounts"] = newArchives
		}
		encryptCredentialFields(out)
		return out
	}
	encryptCredentialFields(out)
	if archives, ok := out["bound_accounts"].(map[string]any); ok {
		newArchives := make(map[string]any, len(archives))
		for key, raw := range archives {
			snap := cloneMapShallow(asMap(raw))
			encryptCredentialFields(snap)
			newArchives[key] = snap
		}
		out["bound_accounts"] = newArchives
	}
	return out
}

// decryptUserAfterRead 复制用户记录并解密 zh / pw（含 bound_accounts 快照），不修改存储内原对象。
func decryptUserAfterRead(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}
	out := cloneMapShallow(data)
	decryptCredentialFields(out)
	if archives, ok := out["bound_accounts"].(map[string]any); ok {
		newArchives := make(map[string]any, len(archives))
		for key, raw := range archives {
			snap := cloneMapShallow(asMap(raw))
			decryptCredentialFields(snap)
			newArchives[key] = snap
		}
		out["bound_accounts"] = newArchives
	}
	return out
}
