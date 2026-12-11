package pass

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
)

// No 0/O or 1/I, so a code read out over the phone survives the trip.
const codeLetters = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// NewCode is 8 letters from a 32-letter alphabet: 40 bits, plenty for something
// that expires in a week and sits behind the sign-in rate limit.
func NewCode() string {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		panic("crypto/rand is unavailable: " + err.Error())
	}

	out := make([]byte, 0, 9)
	for i, b := range raw {
		if i == 4 {
			out = append(out, '-')
		}
		out = append(out, codeLetters[int(b)%len(codeLetters)])
	}

	return string(out)
}

// CodeHash is what gets stored. A plain hash is enough here, unlike a password:
// the code is random, short-lived and used once, so there is nothing to slow down.
func CodeHash(code string) string {
	sum := sha256.Sum256([]byte(tidyCode(code)))
	return hex.EncodeToString(sum[:])
}

func CodeMatches(storedHash, code string) bool {
	return subtle.ConstantTimeCompare([]byte(storedHash), []byte(CodeHash(code))) == 1
}

// People type codes in lower case, with spaces, or without the dash.
func tidyCode(code string) string {
	keep := strings.Builder{}
	for _, r := range strings.ToUpper(code) {
		if strings.ContainsRune(codeLetters, r) {
			keep.WriteRune(r)
		}
	}
	return keep.String()
}
