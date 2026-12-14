package oracledb

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
)

func enlaceDeLote(codigo string) links.Link {
	return links.Link{Code: codigo, URL: "https://example.com", CreatedAt: time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)}
}

func TestLoteAgregaYCuenta(t *testing.T) {
	lote := NuevoLote()

	for _, codigo := range []string{"uno", "dos", "tres"} {
		if err := lote.Agregar(enlaceDeLote(codigo)); err != nil {
			t.Fatalf("error inesperado: %v", err)
		}
	}

	if lote.Cantidad() != 3 || !lote.Contiene("dos") || lote.Contiene("cuatro") {
		t.Errorf("lote inesperado: cantidad = %d", lote.Cantidad())
	}
}

func TestLoteRechazaCodigosRepetidos(t *testing.T) {
	lote := NuevoLote()
	if err := lote.Agregar(enlaceDeLote("promo")); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	err := lote.Agregar(enlaceDeLote("promo"))

	if !errors.Is(err, ErrCodigoRepetido) {
		t.Fatalf("error = %v, se esperaba ErrCodigoRepetido", err)
	}
	if lote.Cantidad() != 1 {
		t.Errorf("cantidad = %d, el repetido no debe agregarse", lote.Cantidad())
	}
}

func TestLoteNoSuperaElMaximo(t *testing.T) {
	lote := NuevoLote()
	for i := range MaximoPorLote {
		if err := lote.Agregar(enlaceDeLote(fmt.Sprintf("c%d", i))); err != nil {
			t.Fatalf("enlace %d: %v", i, err)
		}
	}

	// Borde: el enlace 50 001 ya no cabe.
	if err := lote.Agregar(enlaceDeLote("uno-mas")); !errors.Is(err, ErrLoteLleno) {
		t.Fatalf("error = %v, se esperaba ErrLoteLleno", err)
	}
	if lote.Cantidad() != MaximoPorLote {
		t.Errorf("cantidad = %d, se esperaba %d", lote.Cantidad(), MaximoPorLote)
	}
}

func TestLoteSeParteEnTrozosEnOrden(t *testing.T) {
	lote := NuevoLote()
	for i := range 5 {
		if err := lote.Agregar(enlaceDeLote(fmt.Sprintf("c%d", i))); err != nil {
			t.Fatalf("error inesperado: %v", err)
		}
	}

	trozos, err := lote.trozos(2)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if len(trozos) != 3 {
		t.Fatalf("trozos = %d, se esperaban 3 (2 + 2 + 1)", len(trozos))
	}
	var ultimo []filaDeLote
	if err := json.Unmarshal([]byte(trozos[2]), &ultimo); err != nil {
		t.Fatalf("el trozo no es JSON válido: %v", err)
	}
	if len(ultimo) != 1 || ultimo[0].Codigo != "c4" {
		t.Errorf("último trozo inesperado: %+v", ultimo)
	}
}

func TestLoteEscribeLasFechasEnElFormatoDeOracle(t *testing.T) {
	lote := NuevoLote()
	enlace := enlaceDeLote("fechas")
	// Hora de Lima: debe viajar convertida a UTC.
	enlace.CreatedAt = time.Date(2026, 12, 13, 5, 0, 0, 123456000, time.FixedZone("Lima", -5*3600))
	enlace.ExpiresAt = enlace.CreatedAt.AddDate(0, 0, 1)
	enlace.DeleteTokenHash = "abc"
	if err := lote.Agregar(enlace); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	trozos, err := lote.trozos(10)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	esperado := `[{"codigo":"fechas","url":"https://example.com","creado_en":"2026-12-13T10:00:00.123456+00:00",` +
		`"expira_en":"2026-12-14T10:00:00.123456+00:00","token_hash":"abc"}]`
	if trozos[0] != esperado {
		t.Errorf("JSON = %s\nse esperaba %s", trozos[0], esperado)
	}
}

func TestLoteSinExpiracionNiTokenEnviaNull(t *testing.T) {
	lote := NuevoLote()
	if err := lote.Agregar(enlaceDeLote("simple")); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	trozos, err := lote.trozos(10)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	var filas []filaDeLote
	if err := json.Unmarshal([]byte(trozos[0]), &filas); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if filas[0].ExpiraEn != nil || filas[0].TokenHash != nil {
		t.Errorf("se esperaba null en expira_en y token_hash: %s", trozos[0])
	}
}
