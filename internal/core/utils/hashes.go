package utils

import "crypto/sha256"

// Sha256Of hashes a secret, such as a Session token or a Sync Key, for storing.
func Sha256Of(secret string) []byte {
	hash := sha256.Sum256([]byte(secret))
	return hash[:]
}
