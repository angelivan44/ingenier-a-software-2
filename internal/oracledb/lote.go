package oracledb

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
)

// MaximoPorLote es el máximo de enlaces de una importación. Coincide con
// pkg_enlaces.c_lote_maximo.
const MaximoPorLote = 50000

var (
	// ErrLoteLleno indica que el lote ya tiene el máximo de enlaces.
	ErrLoteLleno = fmt.Errorf("el lote admite como máximo %d enlaces", MaximoPorLote)
	// ErrCodigoRepetido indica que el lote ya tiene un enlace con ese código.
	ErrCodigoRepetido = errors.New("el código está repetido dentro del lote")
)

// filaDeLote es un enlace tal como lo lee pkg_enlaces.importar_lote.
type filaDeLote struct {
	Codigo    string  `json:"codigo"`
	URL       string  `json:"url"`
	CreadoEn  string  `json:"creado_en"`
	ExpiraEn  *string `json:"expira_en"`
	TokenHash *string `json:"token_hash"`
}

// Lote es un conjunto de enlaces para importar de una vez. La colección es
// privada: solo crece con Agregar, que garantiza que nunca supere el máximo
// ni tenga códigos repetidos. Así Importar recibe siempre un lote válido.
type Lote struct {
	filas   []filaDeLote
	codigos map[string]struct{}
}

// NuevoLote crea un lote vacío.
func NuevoLote() *Lote {
	return &Lote{codigos: make(map[string]struct{})}
}

// Agregar suma un enlace al lote. Devuelve ErrLoteLleno si ya no cabe y
// ErrCodigoRepetido si el lote ya tiene ese código.
func (l *Lote) Agregar(enlace links.Link) error {
	if len(l.filas) >= MaximoPorLote {
		return ErrLoteLleno
	}
	if _, repetido := l.codigos[enlace.Code]; repetido {
		return fmt.Errorf("%w: %s", ErrCodigoRepetido, enlace.Code)
	}

	fila := filaDeLote{
		Codigo:   enlace.Code,
		URL:      enlace.URL,
		CreadoEn: enlace.CreatedAt.UTC().Format(formatoFecha),
	}
	if !enlace.ExpiresAt.IsZero() {
		expira := enlace.ExpiresAt.UTC().Format(formatoFecha)
		fila.ExpiraEn = &expira
	}
	if enlace.DeleteTokenHash != "" {
		hash := enlace.DeleteTokenHash
		fila.TokenHash = &hash
	}
	l.codigos[enlace.Code] = struct{}{}
	l.filas = append(l.filas, fila)
	return nil
}

// Cantidad devuelve cuántos enlaces tiene el lote.
func (l *Lote) Cantidad() int {
	return len(l.filas)
}

// Contiene indica si el lote ya tiene un enlace con ese código.
func (l *Lote) Contiene(codigo string) bool {
	_, existe := l.codigos[codigo]
	return existe
}

// trozos devuelve el lote como arreglos JSON de hasta tamano enlaces cada uno,
// en el orden en que se agregaron.
func (l *Lote) trozos(tamano int) ([]string, error) {
	var resultado []string
	for inicio := 0; inicio < len(l.filas); inicio += tamano {
		fin := min(inicio+tamano, len(l.filas))
		texto, err := json.Marshal(l.filas[inicio:fin])
		if err != nil {
			return nil, fmt.Errorf("armar el lote: %w", err)
		}
		resultado = append(resultado, string(texto))
	}
	return resultado, nil
}
