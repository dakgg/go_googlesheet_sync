package main

import (
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

// aes128 mirrors libs/aes128.js: AES-128-CBC with PKCS#7 padding,
// hex key/iv, base64 output.
type aes128 struct {
	key []byte
	iv  []byte
}

func newAES128(keyHex, ivHex string) (*aes128, error) {
	key, err := hex.DecodeString(keyHex)
	if err != nil {
		return nil, fmt.Errorf("decode key: %w", err)
	}
	iv, err := hex.DecodeString(ivHex)
	if err != nil {
		return nil, fmt.Errorf("decode iv: %w", err)
	}
	if len(key) != 16 || len(iv) != 16 {
		return nil, fmt.Errorf("key/iv must be 16 bytes (got %d/%d)", len(key), len(iv))
	}
	return &aes128{key: key, iv: iv}, nil
}

// encrypt takes a UTF-8 string, AES-128-CBC encrypts it and returns base64.
func (a *aes128) encrypt(input string) (string, error) {
	block, err := aes.NewCipher(a.key)
	if err != nil {
		return "", err
	}
	plain := pkcs7Pad([]byte(input), block.BlockSize())
	out := make([]byte, len(plain))
	cipher.NewCBCEncrypter(block, a.iv).CryptBlocks(out, plain)
	return base64.StdEncoding.EncodeToString(out), nil
}

func pkcs7Pad(data []byte, blockSize int) []byte {
	pad := blockSize - len(data)%blockSize
	return append(data, bytes.Repeat([]byte{byte(pad)}, pad)...)
}

// decrypt reverses encrypt: base64 input → AES-128-CBC → unpadded UTF-8.
func (a *aes128) decrypt(b64 string) (string, error) {
	ct, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(a.key)
	if err != nil {
		return "", err
	}
	if len(ct) == 0 || len(ct)%block.BlockSize() != 0 {
		return "", fmt.Errorf("invalid ciphertext length %d", len(ct))
	}
	out := make([]byte, len(ct))
	cipher.NewCBCDecrypter(block, a.iv).CryptBlocks(out, ct)
	pad := int(out[len(out)-1])
	if pad < 1 || pad > block.BlockSize() || pad > len(out) {
		return "", fmt.Errorf("invalid padding")
	}
	return string(out[:len(out)-pad]), nil
}

// gzipBytes returns the gzip-compressed form of data.
func gzipBytes(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// encodeAndEncrypt reproduces the gen_tbl payload pipeline:
//
//	AES( base64( gzip( base64( raw ) ) ) )
//
// matching: gzip(Buffer(raw).toString('base64')) → zip.toString('base64') → aes.encrypt(...)
func (a *aes128) encodeAndEncrypt(raw []byte) (string, error) {
	b64 := base64.StdEncoding.EncodeToString(raw)
	gz, err := gzipBytes([]byte(b64))
	if err != nil {
		return "", err
	}
	return a.encrypt(base64.StdEncoding.EncodeToString(gz))
}

// hashKey mirrors utils.getHashKey: strip CR/LF/TAB/spaces, then md5 hex.
func hashKey(text string) string {
	r := strings.NewReplacer("\r", "", "\n", "", "\t", "", " ", "")
	sum := md5.Sum([]byte(r.Replace(text)))
	return hex.EncodeToString(sum[:])
}
