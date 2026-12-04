package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
)

type checkedPackage struct {
	manifest portableManifest
	hash     string
	entries  map[string]*zip.File
}

const invalidBundle = cycleError("O ZIP, a assinatura ou a integridade do pacote é inválida.")
const maxZipSize = portableMaxBytes + portableMaxManifest + (16 << 20)

// Only local managed identities are trusted. A successor installation can pin a
// previous issuer's public key independently, without receiving its signing seed.
func (api accountDesk) trustedPortableKey(id string) (ed25519.PublicKey, error) {
	if len(id) != 64 {
		return nil, invalidBundle
	}
	if _, err := hex.DecodeString(id); err != nil {
		return nil, invalidBundle
	}
	key, err := api.portableKey()
	if err != nil {
		return nil, err
	}
	pub := key.Public().(ed25519.PublicKey)
	if digest(pub) == id {
		return pub, nil
	}
	dir := os.Getenv("RUMO_PORTABILITY_TRUST_DIR")
	if dir == "" {
		return nil, invalidBundle
	}
	pinned, err := os.ReadFile(filepath.Join(dir, id+".pub"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, invalidBundle
	}
	if err != nil {
		return nil, err
	}
	if len(pinned) != ed25519.PublicKeySize || digest(pinned) != id {
		return nil, invalidBundle
	}
	return ed25519.PublicKey(pinned), nil
}

func readPortableEntry(f *zip.File, limit int) ([]byte, error) {
	if f == nil || f.UncompressedSize64 > uint64(limit) {
		return nil, invalidBundle
	}
	reader, err := f.Open()
	if err != nil {
		return nil, invalidBundle
	}
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	if err != nil || len(data) > limit || uint64(len(data)) != f.UncompressedSize64 {
		return nil, invalidBundle
	}
	return data, nil
}

func (api accountDesk) verifyPortableFile(file *os.File, size int64, org pgtype.UUID) (*checkedPackage, error) {
	// Our bounded schema-1 export uses a single disk, classic end record and no comment.
	var end [22]byte
	if size < 22 || size > maxZipSize {
		return nil, invalidBundle
	}
	if _, err := file.ReadAt(end[:], size-22); err != nil {
		return nil, err
	}
	if !bytes.Equal(end[:4], []byte{'P', 'K', 5, 6}) || binary.LittleEndian.Uint16(end[20:]) != 0 ||
		binary.LittleEndian.Uint16(end[10:]) > portableMaxFiles+2 || binary.LittleEndian.Uint32(end[12:]) > 16<<20 {
		return nil, invalidBundle
	}
	z, err := zip.NewReader(file, size)
	if err != nil || len(z.File) > portableMaxFiles+2 || len(z.File) < 2 {
		return nil, invalidBundle
	}
	checked := &checkedPackage{entries: map[string]*zip.File{}}
	var total uint64
	for _, f := range z.File {
		if !fs.ValidPath(f.Name) || f.Name == "." || strings.ContainsAny(f.Name, "\\:\x00") || !f.Mode().IsRegular() || len(f.Name) > 1024 || checked.entries[f.Name] != nil ||
			(f.Method != zip.Store && f.Method != zip.Deflate) || f.UncompressedSize64 > portableMaxBytes {
			return nil, invalidBundle
		}
		total += f.UncompressedSize64
		if total > portableMaxBytes+portableMaxManifest+ed25519.SignatureSize {
			return nil, invalidBundle
		}
		checked.entries[f.Name] = f
	}
	data, err := readPortableEntry(checked.entries["manifesto.json"], portableMaxManifest)
	if err != nil {
		return nil, err
	}
	sig, err := readPortableEntry(checked.entries["assinatura.ed25519"], ed25519.SignatureSize)
	if err != nil {
		return nil, err
	}
	var header struct {
		Schema int
		KeyID  string
	}
	if json.Unmarshal(data, &header) != nil {
		return nil, invalidBundle
	}
	pub, err := api.trustedPortableKey(header.KeyID)
	if err != nil {
		return nil, err
	}
	if !ed25519.Verify(pub, data, sig) {
		return nil, invalidBundle
	}
	if header.Schema != 1 {
		return nil, cycleError("A versão do manifesto ainda é incompatível.")
	}
	if json.Unmarshal(data, &checked.manifest) != nil || checked.manifest.Organization != org.String() || len(checked.manifest.Cycles) == 0 {
		return nil, invalidBundle
	}
	checked.hash = digest(data)
	delete(checked.entries, "manifesto.json")
	delete(checked.entries, "assinatura.ed25519")
	cycles := map[string]bool{}
	seen := map[string]bool{}
	for _, c := range checked.manifest.Cycles {
		var parsed pgtype.UUID
		if parsed.Scan(c.ID) != nil || !parsed.Valid || cycles[c.ID] || len(c.Snapshot) == 0 || c.Snapshot[0] != '{' {
			return nil, invalidBundle
		}
		cycles[c.ID] = true
		for _, f := range c.Files {
			entry := checked.entries[f.Entry]
			if entry == nil || seen[f.Entry] || f.Size < 1 || uint64(f.Size) != entry.UncompressedSize64 {
				return nil, invalidBundle
			}
			seen[f.Entry] = true
			h := sha256.New()
			r, err := entry.Open()
			if err != nil {
				return nil, invalidBundle
			}
			n, err := io.Copy(h, io.LimitReader(r, int64(f.Size)+1))
			r.Close()
			if err != nil || n != int64(f.Size) || hex.EncodeToString(h.Sum(nil)) != f.SHA256 {
				return nil, invalidBundle
			}
		}
	}
	if len(seen) != len(checked.entries) {
		return nil, invalidBundle
	}
	return checked, nil
}
