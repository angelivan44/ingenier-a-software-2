// Runner de migraciones: aplica a Oracle los scripts versionados que falten.
//
//	migrar                 aplica los scripts incluidos en el binario
//	migrar -dir ruta       aplica los scripts de una carpeta
//	migrar -esperar 3m     espera hasta 3 minutos a que la base acepte conexiones
//	migrar -pruebas        además instala y corre las pruebas PL/SQL (pkg_pruebas)
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	_ "github.com/sijms/go-ora/v2"

	"github.com/angelivan44/ingenier-a-software-2/database/oracle"
	"github.com/angelivan44/ingenier-a-software-2/internal/migraciones"
)

func main() {
	dsn := flag.String("dsn", os.Getenv("ORACLE_DSN"), "conexión a Oracle (por defecto, ORACLE_DSN)")
	dir := flag.String("dir", "", "carpeta con los scripts; vacío usa los incluidos en el binario")
	esperar := flag.Duration("esperar", 0, "tiempo máximo a esperar a que la base responda")
	pruebas := flag.Bool("pruebas", false, "corre las pruebas PL/SQL después de migrar; no usar en producción")
	flag.Parse()

	if err := ejecutar(context.Background(), *dsn, *dir, *esperar, *pruebas); err != nil {
		log.Fatalf("migración fallida: %v", err)
	}
}

func ejecutar(ctx context.Context, dsn, dir string, esperar time.Duration, pruebas bool) error {
	if dsn == "" {
		return fmt.Errorf("falta la conexión: define ORACLE_DSN o usa -dsn")
	}
	db, err := sql.Open("oracle", dsn)
	if err != nil {
		return fmt.Errorf("abrir conexión: %w", err)
	}
	defer func() { _ = db.Close() }()

	if err := migraciones.Esperar(ctx, db, esperar); err != nil {
		return err
	}

	if err := migrar(ctx, db, dir); err != nil {
		return err
	}
	if pruebas {
		return correrPruebas(ctx, db)
	}
	return nil
}

// migrar aplica los scripts pendientes e informa cuáles aplicó. Sin dir usa
// los scripts incluidos en el binario.
func migrar(ctx context.Context, db *sql.DB, dir string) error {
	origen := oracle.Migraciones()
	if dir != "" {
		origen = os.DirFS(dir)
	}
	scripts, err := migraciones.Leer(origen)
	if err != nil {
		return err
	}

	resultado, err := migraciones.Aplicar(ctx, db, scripts)
	for _, script := range resultado.Aplicados {
		log.Printf("aplicado %s (%s)", script.Archivo, script.Descripcion)
	}
	if err != nil {
		return err
	}
	log.Printf("esquema al día: %d scripts aplicados ahora, %d ya estaban", len(resultado.Aplicados), resultado.Omitidos)
	return nil
}

// correrPruebas imprime el reporte de pkg_pruebas y falla si alguna no pasó.
func correrPruebas(ctx context.Context, db *sql.DB) error {
	reporte, err := migraciones.CorrerPruebas(ctx, db, oracle.Pruebas())
	if err != nil {
		return err
	}
	fmt.Print(reporte.Detalle)
	fmt.Printf("pruebas PL/SQL: %d ejecutadas, %d fallidas\n", reporte.Total, reporte.Fallidas)
	if reporte.Fallidas > 0 {
		return fmt.Errorf("%d pruebas PL/SQL fallaron", reporte.Fallidas)
	}
	return nil
}
