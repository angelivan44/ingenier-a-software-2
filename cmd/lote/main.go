// Procesos por lotes del acortador sobre Oracle. Se ejecutan desde un job
// programado, no desde la API.
//
//	lote importar -archivo enlaces.csv   importa enlaces (url[,alias[,días]])
//	lote listar -pagina 1 -tamano 20     lista los enlaces más recientes
//	lote cierre -dia 2026-12-13          consolida los clics del día (UTC)
//	lote top -dia 2026-12-13 -limite 10  enlaces más visitados del día
//	lote purgar -retencion 30            borra enlaces vencidos hace más de 30 días
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/angelivan44/ingenier-a-software-2/internal/importacion"
	"github.com/angelivan44/ingenier-a-software-2/internal/links"
	"github.com/angelivan44/ingenier-a-software-2/internal/oracledb"
)

const formatoDia = "2006-01-02"

// errUso indica que el comando se invocó mal: se muestra la ayuda.
var errUso = errors.New("uso: lote <importar|listar|cierre|top|purgar> [opciones]")

func main() {
	if err := ejecutar(context.Background(), os.Args[1:], os.Stdout, os.Getenv); err != nil {
		escribir(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

// ejecutar abre el pool, corre el proceso pedido y lo cierra al terminar.
func ejecutar(ctx context.Context, args []string, salida io.Writer, variable func(string) string) error {
	if len(args) == 0 {
		return errUso
	}
	proceso, existe := procesos[args[0]]
	if !existe {
		return fmt.Errorf("proceso desconocido %q; %w", args[0], errUso)
	}

	config, err := oracledb.ConfigDesdeEntorno(variable)
	if err != nil {
		return err
	}
	db, err := oracledb.Abrir(ctx, config)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	return proceso(ctx, db, args[1:], salida, variable)
}

type proceso func(ctx context.Context, db *sql.DB, args []string, salida io.Writer, variable func(string) string) error

var procesos = map[string]proceso{
	"importar": importar,
	"listar":   listar,
	"cierre":   cierre,
	"top":      top,
	"purgar":   purgar,
}

func importar(ctx context.Context, db *sql.DB, args []string, salida io.Writer, variable func(string) string) error {
	opciones := flag.NewFlagSet("importar", flag.ContinueOnError)
	ruta := opciones.String("archivo", "", "archivo CSV: url[,alias[,días de vigencia]]")
	if err := opciones.Parse(args); err != nil {
		return err
	}
	if *ruta == "" {
		return errors.New("falta -archivo")
	}
	enlaces := oracledb.NuevoEnlaces(db)
	lote, rechazos, err := leerArchivo(*ruta, links.NewService(enlaces), variable("SERVICE_HOST"))
	if err != nil {
		return err
	}
	for _, rechazo := range rechazos {
		escribir(salida, "línea %d rechazada: %s\n", rechazo.Linea, rechazo.Motivo)
	}
	if lote.Cantidad() == 0 {
		return errors.New("el archivo no tiene ninguna fila válida")
	}

	inicio := time.Now()
	resultado, err := enlaces.Importar(ctx, lote)
	if err != nil {
		return err
	}
	escribir(salida, "lote %d: %d insertados, %d rechazados por la base, %d rechazados al leer, en %s\n",
		resultado.LoteID, resultado.Insertados, resultado.Rechazados, len(rechazos),
		time.Since(inicio).Round(time.Millisecond))
	return nil
}

// leerArchivo abre el CSV, arma el lote y cierra el archivo.
func leerArchivo(ruta string, preparador importacion.Preparador, dominio string) (*oracledb.Lote, []importacion.Rechazo, error) {
	archivo, err := os.Open(ruta)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = archivo.Close() }()
	return importacion.LeerCSV(archivo, preparador, dominio)
}

func listar(ctx context.Context, db *sql.DB, args []string, salida io.Writer, _ func(string) string) error {
	opciones := flag.NewFlagSet("listar", flag.ContinueOnError)
	pagina := opciones.Int("pagina", 1, "número de página, desde 1")
	tamano := opciones.Int("tamano", 20, "enlaces por página, de 1 a 100")
	if err := opciones.Parse(args); err != nil {
		return err
	}

	resultado, err := oracledb.NuevoEnlaces(db).Listar(ctx, *pagina, *tamano)
	if err != nil {
		return err
	}
	for _, enlace := range resultado.Enlaces {
		escribir(salida, "%-30s %8d  %s  %s\n", enlace.Code, enlace.Clicks,
			enlace.CreatedAt.Format(time.RFC3339), enlace.URL)
	}
	escribir(salida, "página %d: %d de %d enlaces\n", *pagina, len(resultado.Enlaces), resultado.Total)
	return nil
}

func cierre(ctx context.Context, db *sql.DB, args []string, salida io.Writer, _ func(string) string) error {
	opciones := flag.NewFlagSet("cierre", flag.ContinueOnError)
	dia := opciones.String("dia", "", "día a cerrar (AAAA-MM-DD, UTC); por defecto, ayer")
	if err := opciones.Parse(args); err != nil {
		return err
	}
	fecha, err := leerDia(*dia)
	if err != nil {
		return err
	}

	resultado, err := oracledb.NuevoMantenimiento(db).CierreDiario(ctx, fecha)
	if err != nil {
		return err
	}
	escribir(salida, "cierre del %s: %d clics consolidados en %d enlaces\n",
		fecha.Format(formatoDia), resultado.Clics, resultado.Enlaces)
	return nil
}

func top(ctx context.Context, db *sql.DB, args []string, salida io.Writer, _ func(string) string) error {
	opciones := flag.NewFlagSet("top", flag.ContinueOnError)
	dia := opciones.String("dia", "", "día a consultar (AAAA-MM-DD, UTC); por defecto, ayer")
	limite := opciones.Int("limite", 10, "cuántos enlaces mostrar, de 1 a 100")
	if err := opciones.Parse(args); err != nil {
		return err
	}
	fecha, err := leerDia(*dia)
	if err != nil {
		return err
	}

	visitas, err := oracledb.NuevoMantenimiento(db).TopDelDia(ctx, fecha, *limite)
	if err != nil {
		return err
	}
	for i, visita := range visitas {
		escribir(salida, "%2d. %-30s %8d  %s\n", i+1, visita.Codigo, visita.Clics, visita.URL)
	}
	escribir(salida, "%d enlaces con clics consolidados el %s\n", len(visitas), fecha.Format(formatoDia))
	return nil
}

func purgar(ctx context.Context, db *sql.DB, args []string, salida io.Writer, _ func(string) string) error {
	opciones := flag.NewFlagSet("purgar", flag.ContinueOnError)
	retencion := opciones.Int("retencion", 30, "días que se conserva un enlace después de vencer")
	tamano := opciones.Int("lote", 1000, "enlaces por transacción, de 1 a 10000")
	if err := opciones.Parse(args); err != nil {
		return err
	}

	eliminados, err := oracledb.NuevoMantenimiento(db).PurgarExpirados(ctx,
		oracledb.Purga{DiasRetencion: *retencion, TamanoLote: *tamano})
	if err != nil {
		return err
	}
	escribir(salida, "purga: %d enlaces vencidos eliminados\n", eliminados)
	return nil
}

// leerDia interpreta AAAA-MM-DD. Vacío significa ayer en UTC: el cierre se
// corre de madrugada sobre el día que acaba de terminar.
func leerDia(texto string) (time.Time, error) {
	if texto == "" {
		return time.Now().UTC().AddDate(0, 0, -1), nil
	}
	dia, err := time.Parse(formatoDia, texto)
	if err != nil {
		return time.Time{}, fmt.Errorf("el día debe tener el formato AAAA-MM-DD y llegó %q", texto)
	}
	return dia, nil
}

// escribir imprime en la salida. Si la salida falla (por ejemplo, una tubería
// cerrada) no hay nada útil que hacer con ese error.
func escribir(salida io.Writer, formato string, valores ...any) {
	_, _ = fmt.Fprintf(salida, formato, valores...)
}
