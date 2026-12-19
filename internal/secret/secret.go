// Package secret provides AES-GCM encryption with a master key stored in the secret directory,
// and an encrypted key/value store for hook secrets (webhook URLs, tokens).
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

var NameRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

type Box struct {
	dir string
	gcm cipher.AEAD
}

// Open loads (or creates on first start when create is true) the master key in dir.
func Open(dir string, create bool) (*Box, error) {
	keyFile := filepath.Join(dir, "master.key")
	key, err := os.ReadFile(keyFile)
	if os.IsNotExist(err) && create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := os.WriteFile(keyFile, key, 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, fmt.Errorf("读取主密钥失败: %w", err)
	}
	if len(key) != 32 {
		return nil, errors.New("主密钥长度无效")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{dir: dir, gcm: gcm}, nil
}

func (b *Box) Encrypt(plain string) (string, error) {
	nonce := make([]byte, b.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	out := b.gcm.Seal(nonce, nonce, []byte(plain), nil)
	return base64.StdEncoding.EncodeToString(out), nil
}

func (b *Box) Decrypt(enc string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", err
	}
	n := b.gcm.NonceSize()
	if len(raw) < n {
		return "", errors.New("密文无效")
	}
	plain, err := b.gcm.Open(nil, raw[:n], raw[n:], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func (b *Box) file(name string) string { return filepath.Join(b.dir, name+".enc") }

// Put stores a named secret value encrypted on disk.
func (b *Box) Put(name, value string) error {
	if !NameRe.MatchString(name) {
		return errors.New("密钥名称只能包含大写字母、数字和下划线，且以字母开头")
	}
	enc, err := b.Encrypt(value)
	if err != nil {
		return err
	}
	return os.WriteFile(b.file(name), []byte(enc), 0o600)
}

func (b *Box) Get(name string) (string, error) {
	if !NameRe.MatchString(name) {
		return "", errors.New("密钥名称无效")
	}
	data, err := os.ReadFile(b.file(name))
	if err != nil {
		return "", err
	}
	return b.Decrypt(string(data))
}

func (b *Box) Delete(name string) error {
	if !NameRe.MatchString(name) {
		return errors.New("密钥名称无效")
	}
	err := os.Remove(b.file(name))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
