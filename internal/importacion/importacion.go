// Package importacion convierte un archivo CSV de enlaces en un lote listo
// para guardar en Oracle, aplicando las reglas de negocio a cada fila.
package importacion

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
	"github.com/angelivan44/ingenier-a-software-2/internal/oracledb"
)

// Rechazo es una fila del archivo que no entró al lote y el motivo.
type Rechazo struct {
	Linea  int
	Motivo string
}

// Preparador arma un enlace validado sin guardarlo. Lo cumple *links.Service.
type Preparador interface {
	Prepare(input links.NewLink) (links.Link, error)
}

// LeerCSV arma un lote con las filas válidas del archivo. Cada fila es
//
//	url[,alias[,días de vigencia]]
//
// Las líneas vacías y las que empiezan con # se ignoran. Una fila inválida
// se devuelve como Rechazo y no detiene la lectura. Los enlaces importados no
// llevan token de eliminación: nadie lo recibiría.
func LeerCSV(archivo io.Reader, preparador Preparador, dominio string) (*oracledb.Lote, []Rechazo, error) {
	lector := csv.NewReader(archivo)
	lector.FieldsPerRecord = -1
	lector.Comment = '#'
	lector.TrimLeadingSpace = true

	lote := oracledb.NuevoLote()
	var rechazos []Rechazo
	for {
		campos, err := lector.Read()
		if errors.Is(err, io.EOF) {
			return lote, rechazos, nil
		}
		var formato *csv.ParseError
		if errors.As(err, &formato) {
			rechazos = append(rechazos, Rechazo{Linea: formato.Line, Motivo: "la fila no es CSV válido"})
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("leer el archivo: %w", err)
		}
		// Solo después de una lectura correcta: FieldPos entra en pánico si
		// la fila no se pudo leer.
		linea, _ := lector.FieldPos(0)

		err = agregarFila(lote, campos, preparador, dominio)
		if errors.Is(err, oracledb.ErrLoteLleno) {
			return nil, nil, fmt.Errorf("línea %d: %w", linea, err)
		}
		if err != nil {
			rechazos = append(rechazos, Rechazo{Linea: linea, Motivo: err.Error()})
		}
	}
}

// agregarFila valida la fila y, si es válida, la suma al lote.
func agregarFila(lote *oracledb.Lote, campos []string, preparador Preparador, dominio string) error {
	enlace, err := prepararFila(campos, preparador, dominio)
	if err != nil {
		return err
	}
	return lote.Agregar(enlace)
}

// prepararFila valida una fila y arma su enlace.
func prepararFila(campos []string, preparador Preparador, dominio string) (links.Link, error) {
	if len(campos) > 3 {
		return links.Link{}, fmt.Errorf("la fila tiene %d columnas y el máximo es 3", len(campos))
	}
	// Completa las columnas opcionales para leerlas sin preguntar cuántas hay.
	campos = append(campos, "", "")
	dias, err := diasDeVigencia(campos[2])
	if err != nil {
		return links.Link{}, err
	}
	entrada := links.NewLink{
		URL:           campos[0],
		Alias:         strings.TrimSpace(campos[1]),
		ExpiresInDays: dias,
		ServiceHost:   dominio,
	}

	enlace, err := preparador.Prepare(entrada)
	if err != nil {
		return links.Link{}, err
	}
	enlace.DeleteToken = ""
	enlace.DeleteTokenHash = ""
	return enlace, nil
}

// diasDeVigencia interpreta la tercera columna. Vacía significa que el
// enlace no vence.
func diasDeVigencia(texto string) (int, error) {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return 0, nil
	}
	dias, err := strconv.Atoi(texto)
	if err != nil {
		return 0, fmt.Errorf("los días de vigencia deben ser un número y llegó %q", texto)
	}
	return dias, nil
}
