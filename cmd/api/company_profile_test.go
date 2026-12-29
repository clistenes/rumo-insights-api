package main

import "testing"

func TestCompanyRecord(t *testing.T) {
	ok := companyRecord{Name: " Empresa ", Document: "12345678000190", CNAE: "1234567", Matrix: 5}
	if err := ok.normalize(true); err != nil || ok.Document != "12.345.678/0001-90" || ok.CNAE != "1234-5/67" || ok.Name != "Empresa" {
		t.Fatalf("cadastro simples: %v %+v", err, ok)
	}
	ok.Document = "ab.345.678/0001-90"
	ok.Secondary = "5678912, 4567-8/91"
	if err := ok.normalize(true); err != nil || ok.Document != "AB.345.678/0001-90" || ok.Secondary != "5678-9/12, 4567-8/91" {
		t.Fatalf("cadastro completo: %v %+v", err, ok)
	}
	for _, bad := range []func(*companyRecord){
		func(p *companyRecord) { p.Document = "123" },
		func(p *companyRecord) { p.CNAE = "12345" },
		func(p *companyRecord) { p.Secondary = "1234567" },
		func(p *companyRecord) { p.RiskGrade = "2" },
		func(p *companyRecord) { p.Matrix = 6 },
		func(p *companyRecord) { p.TradeName = "com\x00controle" },
	} {
		rec := ok
		bad(&rec)
		if rec.normalize(true) == nil {
			t.Errorf("cadastro inválido aceito: %+v", rec)
		}
	}
	draft := companyRecord{Document: "1234", Matrix: 4}
	if err := draft.normalize(false); err != nil {
		t.Fatal(err)
	}
}
