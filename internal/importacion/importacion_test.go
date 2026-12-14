package importacion

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
)

func servicio() *links.Service {
	ahora := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	return links.NewServiceWithClock(links.NewMemoryStore(), func() time.Time { return ahora })
}

func TestLeerCSVArmaElLoteConLasFilasValidas(t *testing.T) {
	archivo := strings.NewReader(`# campaña de diciembre
https://example.com/uno
https://example.com/dos, promo-dos
https://example.com/tres, promo-tres, 30

https://example.com/cuatro,,7
`)

	lote, rechazos, err := LeerCSV(archivo, servicio(), "corto.pe")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if lote.Cantidad() != 4 || len(rechazos) != 0 {
		t.Fatalf("cantidad = %d, rechazos = %+v; se esperaban 4 y ninguno", lote.Cantidad(), rechazos)
	}
	if !lote.Contiene("promo-dos") || !lote.Contiene("promo-tres") {
		t.Error("el lote debe conservar los alias pedidos")
	}
}

func TestLeerCSVApartaLasFilasInvalidasConSuLinea(t *testing.T) {
	archivo := strings.NewReader(`https://example.com/ok
ftp://example.com/archivo
https://example.com/dup,promo
https://example.com/otra,promo
https://corto.pe/abc
https://example.com/vence,vence,muchos
https://example.com/vence,vence2,400
https://example.com/a,b,c,d
`)

	lote, rechazos, err := LeerCSV(archivo, servicio(), "corto.pe")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if lote.Cantidad() != 2 {
		t.Errorf("cantidad = %d, se esperaban 2 filas válidas", lote.Cantidad())
	}
	lineas := make([]int, 0, len(rechazos))
	for _, rechazo := range rechazos {
		lineas = append(lineas, rechazo.Linea)
		if rechazo.Motivo == "" {
			t.Errorf("la línea %d no tiene motivo", rechazo.Linea)
		}
	}
	esperadas := []int{2, 4, 5, 6, 7, 8}
	if len(lineas) != len(esperadas) {
		t.Fatalf("líneas rechazadas = %v, se esperaban %v", lineas, esperadas)
	}
	for i := range esperadas {
		if lineas[i] != esperadas[i] {
			t.Fatalf("líneas rechazadas = %v, se esperaban %v", lineas, esperadas)
		}
	}
}

func TestLeerCSVPreparaCadaFilaUnaSolaVez(t *testing.T) {
	espia := &preparadorEspia{real: servicio()}

	if _, _, err := LeerCSV(strings.NewReader("https://example.com/uno\n"), espia, ""); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if espia.llamadas != 1 {
		t.Fatalf("llamadas a Prepare = %d, se esperaba 1", espia.llamadas)
	}
}

func TestLeerCSVRechazaComillasMalCerradas(t *testing.T) {
	archivo := strings.NewReader("https://example.com/uno\n\"https://example.com/dos\nhttps://example.com/tres\n")

	lote, rechazos, err := LeerCSV(archivo, servicio(), "")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if lote.Cantidad() != 1 || len(rechazos) != 1 {
		t.Errorf("cantidad = %d, rechazos = %+v", lote.Cantidad(), rechazos)
	}
}

func TestLeerCSVPropagaErroresDeLectura(t *testing.T) {
	if _, _, err := LeerCSV(lectorRoto{}, servicio(), ""); err == nil {
		t.Fatal("se esperaba el error de lectura")
	}
}

type preparadorEspia struct {
	real     *links.Service
	llamadas int
}

func (p *preparadorEspia) Prepare(input links.NewLink) (links.Link, error) {
	p.llamadas++
	return p.real.Prepare(input)
}

type lectorRoto struct{}

func (lectorRoto) Read([]byte) (int, error) { return 0, errors.New("disco dañado") }
