package migraciones

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	_ "github.com/sijms/go-ora/v2"

	"github.com/angelivan44/ingenier-a-software-2/database/oracle"
)

func TestDividirSeparaPorBarra(t *testing.T) {
	texto := "-- comentario\nCREATE TABLE a (x NUMBER)\n/\n\nCREATE OR REPLACE PROCEDURE p AS\nBEGIN\n    NULL; -- a / b\nEND p;\n/\n"

	sentencias := Dividir(texto)

	esperadas := []string{
		"-- comentario\nCREATE TABLE a (x NUMBER)",
		"CREATE OR REPLACE PROCEDURE p AS\nBEGIN\n    NULL; -- a / b\nEND p;",
	}
	if !reflect.DeepEqual(sentencias, esperadas) {
		t.Errorf("sentencias = %q, se esperaban %q", sentencias, esperadas)
	}
}

func TestDividirDescartaTrozosSinCodigo(t *testing.T) {
	casos := map[string]string{
		"vacío":             "",
		"solo comentarios":  "-- nada\n/\n-- tampoco\n",
		"solo separadores":  "/\n/\n",
		"espacios y saltos": "  \n\t\n",
	}
	for nombre, texto := range casos {
		t.Run(nombre, func(t *testing.T) {
			if sentencias := Dividir(texto); len(sentencias) != 0 {
				t.Errorf("sentencias = %q, no se esperaba ninguna", sentencias)
			}
		})
	}
}

func TestDividirAceptaSaltosDeWindows(t *testing.T) {
	sentencias := Dividir("CREATE TABLE a (x NUMBER)\r\n/\r\nCREATE TABLE b (y NUMBER)\r\n/\r\n")
	if len(sentencias) != 2 || strings.Contains(sentencias[0], "\r") {
		t.Errorf("sentencias = %q", sentencias)
	}
}

func TestLeerOrdenaPorVersion(t *testing.T) {
	directorio := fstest.MapFS{
		"V010__indices.sql":      {Data: []byte("CREATE INDEX i ON a (x)\n/\n")},
		"V002__crea_tablas.sql":  {Data: []byte("CREATE TABLE a (x NUMBER)\n/\n")},
		"notas.txt":              {Data: []byte("no es un script")},
		"V001__usuario_base.sql": {Data: []byte("CREATE TABLE u (x NUMBER)\n/\n")},
	}

	scripts, err := Leer(directorio)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if len(scripts) != 3 || scripts[0].Version != 1 || scripts[1].Version != 2 || scripts[2].Version != 10 {
		t.Fatalf("orden inesperado: %+v", scripts)
	}
	if scripts[1].Descripcion != "crea tablas" || len(scripts[1].Sentencias) != 1 || len(scripts[1].Checksum) != 64 {
		t.Errorf("script inesperado: %+v", scripts[1])
	}
}

func TestLeerRechazaNombresYVersionesInvalidas(t *testing.T) {
	casos := map[string]fstest.MapFS{
		"sin versión":       {"tablas.sql": {Data: []byte("x")}},
		"un solo guion":     {"V001_tablas.sql": {Data: []byte("x")}},
		"versión repetida":  {"V001__a.sql": {Data: []byte("x")}, "V01__b.sql": {Data: []byte("y")}},
		"versión con letra": {"V1a__a.sql": {Data: []byte("x")}},
	}
	for nombre, directorio := range casos {
		t.Run(nombre, func(t *testing.T) {
			if _, err := Leer(directorio); err == nil {
				t.Error("se esperaba un error")
			}
		})
	}
}

func TestLosScriptsDelRepositorioSeLeen(t *testing.T) {
	scripts, err := Leer(oracle.Migraciones())
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(scripts) == 0 {
		t.Fatal("no hay scripts de migración")
	}
	for i, script := range scripts {
		if script.Version != i+1 {
			t.Errorf("%s: se esperaba la versión %d, las versiones deben ser consecutivas", script.Archivo, i+1)
		}
		if len(script.Sentencias) == 0 {
			t.Errorf("%s no tiene sentencias", script.Archivo)
		}
	}
}

// abrirOracle se conecta a TEST_ORACLE_DSN y omite la prueba si no está definida.
func abrirOracle(t *testing.T) *sql.DB {
	t.Helper()

	dsn := os.Getenv("TEST_ORACLE_DSN")
	if dsn == "" {
		t.Skip("TEST_ORACLE_DSN no está definida")
	}
	db, err := sql.Open("oracle", dsn)
	if err != nil {
		t.Fatalf("no se pudo abrir la conexión: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestAplicarEsIdempotente(t *testing.T) {
	db := abrirOracle(t)
	scripts, err := Leer(oracle.Migraciones())
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if _, err := Aplicar(context.Background(), db, scripts); err != nil {
		t.Fatalf("primera aplicación: %v", err)
	}
	segunda, err := Aplicar(context.Background(), db, scripts)
	if err != nil {
		t.Fatalf("segunda aplicación: %v", err)
	}
	if len(segunda.Aplicados) != 0 || segunda.Omitidos != len(scripts) {
		t.Errorf("segunda aplicación = %d aplicados y %d omitidos, se esperaban 0 y %d",
			len(segunda.Aplicados), segunda.Omitidos, len(scripts))
	}
}

func TestAplicarDetectaUnScriptModificado(t *testing.T) {
	db := abrirOracle(t)
	scripts, err := Leer(oracle.Migraciones())
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if _, err := Aplicar(context.Background(), db, scripts); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	// Simula que alguien editó un script que ya está aplicado.
	scripts[0].Checksum = strings.Repeat("0", 64)
	_, err = Aplicar(context.Background(), db, scripts)

	if !errors.Is(err, ErrScriptModificado) {
		t.Fatalf("error = %v, se esperaba ErrScriptModificado", err)
	}
}

func TestEjecutarDetectaErroresDeCompilacion(t *testing.T) {
	db := abrirOracle(t)
	roto := Script{
		Archivo:    "roto.sql",
		Sentencias: []string{"CREATE OR REPLACE PROCEDURE tst_procedimiento_roto AS\nBEGIN\n    tabla_que_no_existe;\nEND;"},
	}
	t.Cleanup(func() {
		if _, err := db.Exec("DROP PROCEDURE tst_procedimiento_roto"); err != nil {
			t.Errorf("no se pudo limpiar: %v", err)
		}
	})

	err := Ejecutar(context.Background(), db, roto)

	if !errors.Is(err, ErrCompilacion) {
		t.Fatalf("error = %v, se esperaba ErrCompilacion", err)
	}
	if !strings.Contains(err.Error(), "TST_PROCEDIMIENTO_ROTO") {
		t.Errorf("el error debe nombrar el objeto: %v", err)
	}
}

func TestEjecutarInformaLaSentenciaQueFalla(t *testing.T) {
	db := abrirOracle(t)
	script := Script{Archivo: "malo.sql", Sentencias: []string{"SELECT 1 FROM dual", "ESTO NO ES SQL"}}

	err := Ejecutar(context.Background(), db, script)

	if err == nil || !strings.Contains(err.Error(), "malo.sql, sentencia 2") {
		t.Fatalf("error = %v, debe indicar el archivo y la sentencia", err)
	}
}

// TestPruebasPLSQL instala pkg_pruebas y ejecuta todas las pruebas de los
// paquetes dentro de Oracle. Así `go test` también valida el PL/SQL.
func TestPruebasPLSQL(t *testing.T) {
	db := abrirOracle(t)
	scripts, err := Leer(oracle.Migraciones())
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if _, err := Aplicar(context.Background(), db, scripts); err != nil {
		t.Fatalf("no se pudo migrar: %v", err)
	}

	reporte, err := CorrerPruebas(context.Background(), db, oracle.Pruebas())
	if err != nil {
		t.Fatalf("no se pudieron ejecutar las pruebas: %v", err)
	}

	if reporte.Total == 0 {
		t.Fatal("pkg_pruebas no ejecutó ninguna prueba")
	}
	for _, linea := range strings.Split(strings.TrimSpace(reporte.Detalle), "\n") {
		if strings.HasPrefix(linea, "FALLA") {
			t.Error(linea)
		}
	}
	if reporte.Fallidas > 0 {
		t.Errorf("%d de %d pruebas PL/SQL fallaron", reporte.Fallidas, reporte.Total)
	}
	t.Logf("pruebas PL/SQL: %d ejecutadas, %d fallidas", reporte.Total, reporte.Fallidas)
}
