package migraciones

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"sort"

	go_ora "github.com/sijms/go-ora/v2"
)

// tamanoReporte es el espacio reservado para el texto que devuelve
// pkg_pruebas.ejecutar: una línea por prueba.
const tamanoReporte = 64 * 1024

// ReportePruebas es el resultado de correr las pruebas PL/SQL.
type ReportePruebas struct {
	Total    int
	Fallidas int
	// Detalle trae una línea por prueba: "PASA nombre" o "FALLA nombre: motivo".
	Detalle string
}

// CorrerPruebas instala los paquetes de prueba del directorio y ejecuta
// pkg_pruebas.ejecutar. Los paquetes se reinstalan en cada corrida y no se
// anotan en el historial: no son parte del esquema.
func CorrerPruebas(ctx context.Context, db *sql.DB, directorio fs.FS) (ReportePruebas, error) {
	var reporte ReportePruebas
	archivos, err := fs.Glob(directorio, "*.sql")
	if err != nil {
		return reporte, fmt.Errorf("listar pruebas: %w", err)
	}
	sort.Strings(archivos)
	for _, archivo := range archivos {
		contenido, err := fs.ReadFile(directorio, archivo)
		if err != nil {
			return reporte, fmt.Errorf("leer %s: %w", archivo, err)
		}
		script := Script{Archivo: archivo, Sentencias: Dividir(string(contenido))}
		if err := Ejecutar(ctx, db, script); err != nil {
			return reporte, err
		}
	}

	var total, fallidas sql.NullInt64
	var detalle go_ora.Clob
	_, err = db.ExecContext(ctx, `BEGIN pkg_pruebas.ejecutar(:1, :2, :3); END;`,
		sql.Out{Dest: &total}, sql.Out{Dest: &fallidas}, go_ora.Out{Dest: &detalle, Size: tamanoReporte})
	if err != nil {
		return reporte, fmt.Errorf("ejecutar pkg_pruebas: %w", err)
	}
	reporte.Total = int(total.Int64)
	reporte.Fallidas = int(fallidas.Int64)
	reporte.Detalle = detalle.String
	return reporte, nil
}
