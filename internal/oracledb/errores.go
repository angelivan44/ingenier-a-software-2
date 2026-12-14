package oracledb

import (
	"errors"
	"fmt"
	"strings"

	"github.com/sijms/go-ora/v2/network"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
)

// Códigos de pkg_errores. Son el contrato entre el PL/SQL y la aplicación:
// la aplicación decide por el número, nunca por el texto del mensaje.
const (
	oraCodigoDuplicado = 20001
	oraNoEncontrado    = 20002
	oraDatoInvalido    = 20003
	oraExpirado        = 20004
	oraLoteInvalido    = 20005
	oraProcesoFallido  = 20006
)

var (
	// ErrDatoInvalido indica que Oracle rechazó un dato por una regla del esquema.
	ErrDatoInvalido = errors.New("la base de datos rechazó un dato")
	// ErrLoteInvalido indica que el lote no se pudo leer, está vacío o es muy grande.
	ErrLoteInvalido = errors.New("el lote no es válido")
	// ErrProcesoFallido indica que un proceso masivo falló y se deshizo.
	ErrProcesoFallido = errors.New("el proceso por lotes falló y se deshizo")
)

// erroresDeNegocio relaciona cada código de pkg_errores con el error que
// entiende el resto de la aplicación.
var erroresDeNegocio = map[int]error{
	oraCodigoDuplicado: links.ErrCodeExists,
	oraNoEncontrado:    links.ErrNotFound,
	oraDatoInvalido:    ErrDatoInvalido,
	oraExpirado:        links.ErrExpired,
	oraLoteInvalido:    ErrLoteInvalido,
	oraProcesoFallido:  ErrProcesoFallido,
}

// traducir convierte un error de pkg_errores en el error de dominio que le
// corresponde. Conserva el mensaje de Oracle como detalle. Cualquier otro
// error se devuelve tal cual.
func traducir(err error) error {
	var oracle *network.OracleError
	if !errors.As(err, &oracle) {
		return err
	}
	dominio, conocido := erroresDeNegocio[oracle.ErrCode]
	if !conocido {
		return err
	}
	return fmt.Errorf("%w: %s", dominio, primeraLinea(oracle.ErrMsg))
}

// primeraLinea deja solo el mensaje de negocio. Oracle agrega después una
// línea ORA-06512 por cada nivel de la pila de llamadas PL/SQL.
func primeraLinea(mensaje string) string {
	linea, _, _ := strings.Cut(mensaje, "\n")
	return strings.TrimSpace(linea)
}
