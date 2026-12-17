package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
)

// fileDigest returns the hex SHA-256 digest and byte count of path.
func fileDigest(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
