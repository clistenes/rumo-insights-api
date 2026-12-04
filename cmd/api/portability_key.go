package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
)

// Competing processes publish only a fully written key. The development volume
// persists independently of container replacement and of customer archives.
func (api accountDesk) portableKey() (ed25519.PrivateKey, error) {
	if !api.demo {
		path := os.Getenv("RUMO_PORTABILITY_SIGNING_KEY_FILE")
		if path == "" {
			return nil, errors.New("identidade de portabilidade individual não configurada")
		}
		return readPortabilityKey(path)
	}

	dir := os.Getenv("RUMO_PORTABILITY_KEY_DIR")
	if dir == "" {
		return nil, errors.New("diretório da identidade de portabilidade ausente")
	}
	keyPath := filepath.Join(dir, "signing.seed")
	data, err := os.ReadFile(keyPath)
	if errors.Is(err, os.ErrNotExist) {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		file, err := os.CreateTemp(dir, ".identity-")
		if err != nil {
			return nil, err
		}
		defer os.Remove(file.Name())
		if _, err = file.Write(key.Seed()); err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
		err = os.Link(file.Name(), keyPath)
		if err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		return readPortabilityKey(keyPath)
	}
	return decodePortabilityKey(data, err)
}
func readPortabilityKey(path string) (ed25519.PrivateKey, error) {
	data, err := os.ReadFile(path)
	return decodePortabilityKey(data, err)
}
func decodePortabilityKey(data []byte, err error) (ed25519.PrivateKey, error) {
	if err != nil {
		return nil, err
	}
	if len(data) != ed25519.SeedSize {
		return nil, errors.New("identidade de portabilidade inválida")
	}
	return ed25519.NewKeyFromSeed(data), nil
}
