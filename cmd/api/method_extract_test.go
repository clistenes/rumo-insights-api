package main

import (
	"archive/zip"
	"bytes"
	"testing"
)

func TestMethodExtractWord(t *testing.T) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, err := w.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write([]byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Dimensão </w:t><w:t>4</w:t></w:r></w:p><w:del><w:r><w:t>Removido</w:t></w:r></w:del><w:p><w:t>Soma dos itens 1 &amp; 2</w:t></w:p></w:body></w:document>`))
	if err != nil || w.Close() != nil {
		t.Fatal("falha no pacote de teste")
	}
	got, err := methodWordSource(b.Bytes())
	if err != nil || got != "Dimensão 4\nSoma dos itens 1 & 2\n" {
		t.Fatal(got, err)
	}
	if sourceRole("manual", "Dimensão 4") != "dimension" || sourceRole("manual", "Soma dos itens") != "criterion" || sourceRole("questionnaire", "Texto livre") != "skip" {
		t.Fatal("classificação local")
	}
	if _, err = methodWordSource([]byte("inválido")); err == nil {
		t.Fatal("Word inválido aceito")
	}
}
