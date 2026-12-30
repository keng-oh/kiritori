package store

import (
	"crypto/rand"
	"math/big"
)

const (
	idAlphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	idLength   = 10

	// 読み間違えやすい 0 1 i l o を除く
	tagAlphabet = "23456789abcdefghjkmnpqrstuvwxyz"
	tagLength   = 6
)

// newID returns a random base62 string. Collisions are handled by the caller
// retrying on a unique violation.
func newID() (string, error) { return randomString(idAlphabet, idLength) }

// newTag returns a random user tag. Collisions are handled like newID's.
func newTag() (string, error) { return randomString(tagAlphabet, tagLength) }

func randomString(alphabet string, length int) (string, error) {
	max := big.NewInt(int64(len(alphabet)))
	b := make([]byte, length)
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = alphabet[n.Int64()]
	}
	return string(b), nil
}
