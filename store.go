package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	op "github.com/1password/onepassword-sdk-go"
)

// store is everything afv knows: the one credential and the last pulled state.
// On disk it is a single AES-256-GCM sealed file; the key lives in a separate file.
type store struct {
	Token  string  `json:"token"`
	Vaults []vault `json:"vaults"`
}

type vault struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Version  uint32    `json:"version"`  // content version of the last complete pull
	Complete bool      `json:"complete"` // false: something failed, look again next time
	Items    []op.Item `json:"items"`
}

const magic = "AFV1"

type paths struct {
	key, store, lock string
	memKey           []byte // set by the bridge: the key itself, instead of the key file
}

func xdg(env, fallback string) string {
	if d := os.Getenv(env); filepath.IsAbs(d) {
		return d
	}
	return filepath.Join(os.Getenv("HOME"), fallback)
}

func defaultPaths() paths {
	data := filepath.Join(xdg("XDG_DATA_HOME", ".local/share"), "afv")
	return paths{
		key:   filepath.Join(xdg("XDG_CONFIG_HOME", ".config"), "afv", "key"),
		store: filepath.Join(data, "store"),
		lock:  filepath.Join(data, "lock"),
	}
}

// lockStore serialises writers. Readers need no lock: the store is replaced by rename.
func (p paths) lockStore() (release func(), err error) {
	if err := os.MkdirAll(filepath.Dir(p.lock), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(p.lock, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fail(exitBusy, "another afv is writing the store")
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}

func (p paths) aead(create bool) (cipher.AEAD, error) {
	if p.memKey != nil {
		return sealer(p.memKey)
	}
	raw, err := os.ReadFile(p.key)
	if errors.Is(err, fs.ErrNotExist) && create {
		key := make([]byte, 32)
		rand.Read(key)
		raw = []byte(hex.EncodeToString(key) + "\n")
		err = writeFile(p.key, raw)
	}
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(p.key); err != nil {
		return nil, err
	} else if info.Mode().Perm()&0o077 != 0 {
		return nil, fail(exitFailure, "%s is readable by other users; run: chmod 600 %s", p.key, p.key)
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(key) != 32 {
		return nil, fail(exitFailure, "%s is not an afv key", p.key)
	}
	return sealer(key)
}

func sealer(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (p paths) load() (*store, error) {
	sealed, err := os.ReadFile(p.store)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fail(exitLoggedOut, "not logged in; run: afv login")
	}
	if err != nil {
		return nil, err
	}
	aead, err := p.aead(false)
	if err != nil {
		return nil, err
	}
	body, ok := strings.CutPrefix(string(sealed), magic)
	if !ok {
		return nil, fail(exitFailure, "%s is not an afv store", p.store)
	}
	plain, err := aead.Open(nil, nil, []byte(body), []byte(magic))
	if err != nil {
		return nil, fail(exitFailure, "%s does not open with %s; run: afv logout, then afv login", p.store, p.key)
	}
	s := new(store)
	if err := json.Unmarshal(plain, s); err != nil {
		return nil, fmt.Errorf("reading the store: %w", err)
	}
	return s, nil
}

func (p paths) save(s *store) error {
	plain, err := json.Marshal(s)
	if err != nil {
		return err
	}
	aead, err := p.aead(true)
	if err != nil {
		return err
	}
	return writeFile(p.store, aead.Seal([]byte(magic), nil, plain, []byte(magic)))
}

// writeFile replaces path atomically with a file only its owner can read.
func writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".afv-*") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
