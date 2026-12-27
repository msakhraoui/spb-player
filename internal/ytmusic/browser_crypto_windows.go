//go:build windows

package ytmusic

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	crypt32                = syscall.NewLazyDLL("crypt32.dll")
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procCryptUnprotectData = crypt32.NewProc("CryptUnprotectData")
	procLocalFree          = kernel32.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func dpapiUnprotect(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty dpapi data")
	}
	var in, out dataBlob
	in.cbData = uint32(len(data))
	in.pbData = &data[0]

	r1, _, err := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&in)),
		0, 0, 0, 0, 0,
		uintptr(unsafe.Pointer(&out)),
	)
	if r1 == 0 {
		return nil, err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(out.pbData)))

	res := make([]byte, out.cbData)
	copy(res, unsafe.Slice(out.pbData, out.cbData))
	return res, nil
}

var (
	localStateMu    sync.Mutex
	localStateCache = map[string][]byte{}
)

func windowsLocalStateKey(userData string) ([]byte, error) {
	localStateMu.Lock()
	if k, ok := localStateCache[userData]; ok {
		localStateMu.Unlock()
		return k, nil
	}
	localStateMu.Unlock()

	p := filepath.Join(userData, "Local State")
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var root struct {
		OSCrypt struct {
			EncryptedKey string `json:"encrypted_key"`
		} `json:"os_crypt"`
	}
	if err := json.Unmarshal(b, &root); err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(root.OSCrypt.EncryptedKey)
	if err != nil || len(raw) <= 5 {
		return nil, errors.New("invalid Local State os_crypt key")
	}
	if !strings.HasPrefix(string(raw[:5]), "DPAPI") {
		return nil, errors.New("unexpected os_crypt key prefix")
	}
	key, err := dpapiUnprotect(raw[5:])
	if err != nil {
		return nil, err
	}
	localStateMu.Lock()
	localStateCache[userData] = key
	localStateMu.Unlock()
	return key, nil
}

func decryptChromiumValue(enc []byte, hostKey, browserID, userData string) (string, error) {
	if len(enc) == 0 {
		return "", nil
	}
	if len(enc) >= 3 && (string(enc[:3]) == "v10" || string(enc[:3]) == "v11") {
		key, err := windowsLocalStateKey(userData)
		if err != nil {
			return "", err
		}
		block, err := aes.NewCipher(key)
		if err != nil {
			return "", err
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			return "", err
		}
		nonceSize := gcm.NonceSize()
		if len(enc) < 3+nonceSize {
			return "", errors.New("short v10 ciphertext")
		}
		nonce := enc[3 : 3+nonceSize]
		ct := enc[3+nonceSize:]
		pt, err := gcm.Open(nil, nonce, ct, nil)
		if err != nil {
			return "", err
		}
		return string(pt), nil
	}
	pt, err := dpapiUnprotect(enc)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}
