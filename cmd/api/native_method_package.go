package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"sync"
)

// The archive binds a review to the exact questionnaire, calculation, disclosure rules and test cases shipped by this build.
//
//go:embed instrument_v8112.json method_v8112.json assessment_method.go assessment_method_test.go survey_answers.go survey_answers_test.go participation.go
var nativeSources embed.FS

const nativeMethodVersion = "COPSOQ II-Br · V8.1.12"

type nativePackage struct {
	Archive       []byte
	Digest        string
	Questionnaire json.RawMessage
}

var currentNativePackage = sync.OnceValues(func() (nativePackage, error) {
	var result nativePackage
	entries, err := nativeSources.ReadDir(".")
	if err != nil {
		return result, err
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	manifest := struct {
		Version string            `json:"version"`
		Files   map[string]string `json:"sha256"`
	}{nativeMethodVersion, map[string]string{}}
	add := func(name string, data []byte) error {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		data, err := nativeSources.ReadFile(name)
		if err != nil {
			return result, err
		}
		if name == "instrument_v8112.json" {
			result.Questionnaire = data
		}
		sum := sha256.Sum256(data)
		manifest.Files[name] = hex.EncodeToString(sum[:])
		if err = add(name, data); err != nil {
			return result, err
		}
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return result, err
	}
	if err = add("manifesto.json", data); err != nil {
		return result, err
	}
	if err = z.Close(); err != nil {
		return result, err
	}
	result.Archive = buf.Bytes()
	digest := sha256.Sum256(result.Archive)
	result.Digest = hex.EncodeToString(digest[:])
	return result, nil
})
