package secure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

type Identity struct {
	Owner      string
	ManagerID  uuid.UUID
	Generation uuid.UUID
	Field      string
}

func ParseKey(encoded string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		key, err = base64.RawStdEncoding.DecodeString(encoded)
	}
	if err != nil || len(key) != 32 {
		return nil, errors.New("encryption key must be base64 encoded 32-byte data")
	}
	return key, nil
}
func Seal(key []byte, id Identity, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("invalid encryption key")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, err
	}
	out := make([]byte, 1, 1+len(nonce)+len(plaintext)+aead.Overhead())
	out[0] = 1
	out = append(out, nonce...)
	out = aead.Seal(out, nonce, plaintext, aad(id))
	return out, nil
}
func Open(key []byte, id Identity, sealed []byte) ([]byte, error) {
	if len(sealed) < 1 || sealed[0] != 1 {
		return nil, errors.New("unsupported ciphertext version")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errors.New("invalid encryption key")
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(sealed) < 1+aead.NonceSize()+aead.Overhead() {
		return nil, errors.New("invalid ciphertext")
	}
	nonce := sealed[1 : 1+aead.NonceSize()]
	plain, err := aead.Open(nil, nonce, sealed[1+aead.NonceSize():], aad(id))
	if err != nil {
		return nil, errors.New("ciphertext authentication failed")
	}
	return plain, nil
}
func aad(id Identity) []byte {
	var out []byte
	appendField := func(s string) {
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(len(s)))
		out = append(out, b[:]...)
		out = append(out, s...)
	}
	appendField("deploy-commander-oauth")
	appendField("1")
	appendField(id.Owner)
	appendField(id.ManagerID.String())
	appendField(id.Generation.String())
	appendField(id.Field)
	return out
}

var _ = fmt.Sprintf
