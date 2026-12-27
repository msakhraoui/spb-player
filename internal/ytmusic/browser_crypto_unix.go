//go:build !windows

package ytmusic

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

func pbkdf2SHA1(password, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(sha1.New, password)
	hashLen := prf.Size()
	numBlocks := (keyLen + hashLen - 1) / hashLen
	var buf [4]byte
	dk := make([]byte, 0, numBlocks*hashLen)
	U := make([]byte, hashLen)
	for block := 1; block <= numBlocks; block++ {
		prf.Reset()
		prf.Write(salt)
		buf[0] = byte(block >> 24)
		buf[1] = byte(block >> 16)
		buf[2] = byte(block >> 8)
		buf[3] = byte(block)
		prf.Write(buf[:4])
		dk = prf.Sum(dk)
		T := dk[len(dk)-hashLen:]
		copy(U, T)
		for n := 2; n <= iter; n++ {
			prf.Reset()
			prf.Write(U)
			U = U[:0]
			U = prf.Sum(U)
			for x := range U {
				T[x] ^= U[x]
			}
		}
	}
	return dk[:keyLen]
}

func aesCBCDecrypt(key, iv, ciphertext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return nil, errors.New("invalid ciphertext length")
	}
	mode := cipher.NewCBCDecrypter(block, iv)
	out := make([]byte, len(ciphertext))
	mode.CryptBlocks(out, ciphertext)

	if len(out) == 0 {
		return nil, errors.New("empty plaintext")
	}
	pad := int(out[len(out)-1])
	if pad < 1 || pad > aes.BlockSize || pad > len(out) {
		return nil, errors.New("invalid padding")
	}
	for i := len(out) - pad; i < len(out); i++ {
		if int(out[i]) != pad {
			return nil, errors.New("invalid padding")
		}
	}
	return out[:len(out)-pad], nil
}

func safeStorageName(browserID string) string {
	switch strings.ToLower(browserID) {
	case "brave":
		return "Brave Safe Storage"
	case "edge":
		return "Microsoft Edge Safe Storage"
	case "vivaldi":
		return "Vivaldi Safe Storage"
	case "chromium":
		return "Chromium Safe Storage"
	case "opera":
		return "Opera Safe Storage"
	default:
		return "Chrome Safe Storage"
	}
}

var (
	chromiumKeyMu    sync.Mutex
	chromiumKeyCache = map[string]string{}
)

func trySecretTool(args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "secret-tool", args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func linuxChromiumPassword(browserID string) string {
	app := strings.ToLower(browserID)
	names := []string{app, "chrome", "chromium", "brave", "microsoft-edge", "vivaldi", "opera"}
	if app != "" {
		names = append(names, strings.ToUpper(app[:1])+app[1:])
	}
	seen := map[string]bool{}
	for _, n := range names {
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		if pw := trySecretTool("lookup", "application", n); pw != "" {
			return pw
		}
		if pw := trySecretTool("lookup", "xdg:schema", "chrome_libsecret_os_crypt_password_v2", "application", n); pw != "" {
			return pw
		}
	}
	return ""
}

func chromiumPassword(browserID, userData string) (string, int, error) {
	cacheKey := browserID + "|" + userData
	chromiumKeyMu.Lock()
	if pw, ok := chromiumKeyCache[cacheKey]; ok {
		chromiumKeyMu.Unlock()
		if runtime.GOOS == "darwin" {
			return pw, 1003, nil
		}
		return pw, 1, nil
	}
	chromiumKeyMu.Unlock()

	if env := os.Getenv("SPB_CHROME_PASSWORD"); env != "" {
		chromiumKeyMu.Lock()
		chromiumKeyCache[cacheKey] = env
		chromiumKeyMu.Unlock()
		if runtime.GOOS == "darwin" {
			return env, 1003, nil
		}
		return env, 1, nil
	}

	if runtime.GOOS == "darwin" {
		svc := safeStorageName(browserID)
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "security", "find-generic-password", "-w", "-s", svc).Output()
		if err != nil {
			return "", 0, fmt.Errorf("could not read macOS keychain entry %q: %v", svc, err)
		}
		pw := strings.TrimSpace(string(out))
		if pw == "" {
			return "", 0, fmt.Errorf("empty macOS keychain entry %q", svc)
		}
		chromiumKeyMu.Lock()
		chromiumKeyCache[cacheKey] = pw
		chromiumKeyMu.Unlock()
		return pw, 1003, nil
	}

	pw := linuxChromiumPassword(browserID)
	if pw == "" {
		pw = "peanuts"
	}
	chromiumKeyMu.Lock()
	chromiumKeyCache[cacheKey] = pw
	chromiumKeyMu.Unlock()
	return pw, 1, nil
}

func decryptChromiumValue(enc []byte, hostKey, browserID, userData string) (string, error) {
	if len(enc) == 0 {
		return "", nil
	}
	if len(enc) >= 3 && (string(enc[:3]) == "v10" || string(enc[:3]) == "v11") {
		ct := enc[3:]
		pw, iter, err := chromiumPassword(browserID, userData)
		if err != nil {
			return "", err
		}
		key := pbkdf2SHA1([]byte(pw), []byte("saltysalt"), iter, 16)
		iv := []byte("                ")
		pt, err := aesCBCDecrypt(key, iv, ct)
		if err != nil {
			return "", err
		}
		if len(pt) >= 32 && hostKey != "" {
			h := sha256.Sum256([]byte(hostKey))
			if bytes.Equal(pt[:32], h[:]) {
				pt = pt[32:]
			}
		}
		return string(pt), nil
	}
	return string(enc), nil
}
