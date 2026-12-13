// Runner de migraciones: aplica a Oracle los scripts versionados que falten.
//
//	migrar                 aplica los scripts incluidos en el binario
//	migrar -dir ruta       aplica los scripts de una carpeta
//	migrar -esperar 3m     espera hasta 3 minutos a que la base acepte conexiones
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"io/fs"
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
	flag.Parse()

	if err := ejecutar(context.Background(), *dsn, *dir, *esperar); err != nil {
		log.Fatalf("migración fallida: %v", err)
	}
}

func ejecutar(ctx context.Context, dsn, dir string, esperar time.Duration) error {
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

	var origen fs.FS = oracle.Migraciones()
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
