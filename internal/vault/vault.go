// Package vault encrypts what the database must not hold in the open, such as the password of a mail server.
package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
)

// ErrLost is a saved secret that cannot be read, because APP_SECRET is not the one it was saved with.
var ErrLost = errors.New("the saved secret cannot be read")

// Vault has a key that is derived from APP_SECRET. What it encrypts for one company and one use cannot be read as
// that of another.
type Vault struct{ sealer cipher.AEAD }

func New(appSecret string) (Vault, error) {
	key, err := hkdf.Key(sha256.New, []byte(appSecret), nil, "connections", 32)
	if err != nil {
		return Vault{}, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return Vault{}, err
	}
	sealer, err := cipher.NewGCM(block)
	return Vault{sealer}, err
}

// Seal encrypts text. use says what it is for, such as the id of the storage it opens.
func (v Vault) Seal(text, companyID, use string) []byte {
	nonce := make([]byte, v.sealer.NonceSize())
	rand.Read(nonce)
	return v.sealer.Seal(nonce, nonce, []byte(text), []byte(companyID+"\n"+use))
}

func (v Vault) Open(sealed []byte, companyID, use string) (string, error) {
	size := v.sealer.NonceSize()
	if len(sealed) < size {
		return "", ErrLost
	}
	text, err := v.sealer.Open(nil, sealed[:size], sealed[size:], []byte(companyID+"\n"+use))
	if err != nil {
		return "", ErrLost
	}
	return string(text), nil
}
