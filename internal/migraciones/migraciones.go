// Package migraciones aplica en orden los scripts versionados de la base de
// datos Oracle y recuerda cuáles ya se aplicaron, al estilo de Flyway.
package migraciones

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// separador es la línea que termina cada sentencia, igual que en sqlplus.
const separador = "/"

const crearHistorial = `
CREATE TABLE historial_esquema (
    version      NUMBER(6)          NOT NULL,
    descripcion  VARCHAR2(200 CHAR) NOT NULL,
    archivo      VARCHAR2(200 CHAR) NOT NULL,
    checksum     VARCHAR2(64 CHAR)  NOT NULL,
    duracion_ms  NUMBER             NOT NULL,
    aplicado_en  TIMESTAMP(6) WITH TIME ZONE DEFAULT SYSTIMESTAMP NOT NULL,
    CONSTRAINT pk_historial_esquema PRIMARY KEY (version)
)`

// nombreValido reconoce V001__crea_tablas.sql: versión y descripción.
var nombreValido = regexp.MustCompile(`^V(\d+)__([A-Za-z0-9_]+)\.sql$`)

// ErrScriptModificado indica que un script ya aplicado cambió en el
// repositorio: el esquema real ya no coincide con lo versionado.
var ErrScriptModificado = errors.New("un script ya aplicado fue modificado")

// ErrCompilacion indica que un script dejó objetos PL/SQL con errores.
var ErrCompilacion = errors.New("el script dejó objetos con errores de compilación")

// Script es un archivo de migración ya leído.
type Script struct {
	Version     int
	Descripcion string
	Archivo     string
	Sentencias  []string
	Checksum    string
}

// Resultado resume una ejecución del runner.
type Resultado struct {
	Aplicados []Script
	Omitidos  int
}

// Leer carga los scripts del directorio, ordenados por versión. Rechaza
// nombres que no siguen el formato y versiones repetidas.
func Leer(directorio fs.FS) ([]Script, error) {
	archivos, err := fs.Glob(directorio, "*.sql")
	if err != nil {
		return nil, fmt.Errorf("listar scripts: %w", err)
	}

	scripts := make([]Script, 0, len(archivos))
	vistos := make(map[int]string)
	for _, archivo := range archivos {
		partes := nombreValido.FindStringSubmatch(archivo)
		if partes == nil {
			return nil, fmt.Errorf("%s: el nombre debe ser V<número>__<descripción>.sql", archivo)
		}
		version, err := strconv.Atoi(partes[1])
		if err != nil {
			return nil, fmt.Errorf("%s: versión inválida: %w", archivo, err)
		}
		if otro, repetida := vistos[version]; repetida {
			return nil, fmt.Errorf("la versión %d está en %s y en %s", version, otro, archivo)
		}
		vistos[version] = archivo

		contenido, err := fs.ReadFile(directorio, archivo)
		if err != nil {
			return nil, fmt.Errorf("leer %s: %w", archivo, err)
		}
		suma := sha256.Sum256(contenido)
		scripts = append(scripts, Script{
			Version:     version,
			Descripcion: strings.ReplaceAll(partes[2], "_", " "),
			Archivo:     archivo,
			Sentencias:  Dividir(string(contenido)),
			Checksum:    hex.EncodeToString(suma[:]),
		})
	}
	sort.Slice(scripts, func(i, j int) bool { return scripts[i].Version < scripts[j].Version })
	return scripts, nil
}

// Dividir separa el script en sentencias. Cada una termina con una línea que
// solo contiene "/". Los trozos que solo tienen comentarios se descartan.
func Dividir(texto string) []string {
	var sentencias []string
	var actual []string
	cerrar := func() {
		if tieneCodigo(actual) {
			sentencias = append(sentencias, strings.TrimSpace(strings.Join(actual, "\n")))
		}
		actual = nil
	}
	for _, linea := range strings.Split(strings.ReplaceAll(texto, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(linea) == separador {
			cerrar()
			continue
		}
		actual = append(actual, linea)
	}
	cerrar()
	return sentencias
}

// tieneCodigo indica si alguna línea es algo más que espacio o comentario.
func tieneCodigo(lineas []string) bool {
	for _, linea := range lineas {
		limpia := strings.TrimSpace(linea)
		if limpia != "" && !strings.HasPrefix(limpia, "--") {
			return true
		}
	}
	return false
}

// Aplicar ejecuta, en orden, los scripts que faltan y los anota en
// historial_esquema. Si un script ya aplicado cambió, se detiene sin tocar
// nada. Si un script falla, los anteriores quedan aplicados y anotados.
func Aplicar(ctx context.Context, db *sql.DB, scripts []Script) (Resultado, error) {
	var resultado Resultado
	if err := asegurarHistorial(ctx, db); err != nil {
		return resultado, err
	}
	aplicados, err := leerHistorial(ctx, db)
	if err != nil {
		return resultado, err
	}

	if err := verificarAplicados(scripts, aplicados); err != nil {
		return resultado, err
	}
	for _, script := range scripts {
		if _, ya := aplicados[script.Version]; ya {
			resultado.Omitidos++
			continue
		}
		if err := aplicarUno(ctx, db, script); err != nil {
			return resultado, err
		}
		resultado.Aplicados = append(resultado.Aplicados, script)
	}
	return resultado, nil
}

// verificarAplicados falla si algún script ya aplicado tiene ahora otro
// contenido. Se revisan todos antes de ejecutar el primero.
func verificarAplicados(scripts []Script, aplicados map[int]string) error {
	for _, script := range scripts {
		if checksum, ya := aplicados[script.Version]; ya && checksum != script.Checksum {
			return fmt.Errorf("%w: %s", ErrScriptModificado, script.Archivo)
		}
	}
	return nil
}

// aplicarUno ejecuta un script y lo anota en el historial con su duración.
func aplicarUno(ctx context.Context, db *sql.DB, script Script) error {
	inicio := time.Now()
	if err := Ejecutar(ctx, db, script); err != nil {
		return err
	}
	return anotar(ctx, db, script, time.Since(inicio))
}

// Ejecutar corre las sentencias del script sin anotarlo en el historial y
// comprueba que no haya dejado objetos PL/SQL inválidos.
func Ejecutar(ctx context.Context, db *sql.DB, script Script) error {
	for i, sentencia := range script.Sentencias {
		if _, err := db.ExecContext(ctx, sentencia); err != nil {
			return fmt.Errorf("%s, sentencia %d: %w", script.Archivo, i+1, err)
		}
	}
	return revisarCompilacion(ctx, db, script.Archivo)
}

// revisarCompilacion falla si quedó algún objeto con errores. Oracle crea el
// paquete aunque no compile, así que un CREATE "exitoso" no basta.
func revisarCompilacion(ctx context.Context, db *sql.DB, archivo string) error {
	filas, err := db.QueryContext(ctx,
		`SELECT name, type, line, text FROM user_errors WHERE attribute = 'ERROR' ORDER BY name, type, sequence`)
	if err != nil {
		return fmt.Errorf("revisar compilación: %w", err)
	}
	defer func() { _ = filas.Close() }()

	var errores []string
	for filas.Next() {
		var nombre, tipo, texto string
		var linea int
		if err := filas.Scan(&nombre, &tipo, &linea, &texto); err != nil {
			return fmt.Errorf("revisar compilación: %w", err)
		}
		errores = append(errores, fmt.Sprintf("%s %s, línea %d: %s", tipo, nombre, linea, strings.TrimSpace(texto)))
	}
	if err := filas.Err(); err != nil {
		return fmt.Errorf("revisar compilación: %w", err)
	}
	if len(errores) > 0 {
		return fmt.Errorf("%w (%s):\n  %s", ErrCompilacion, archivo, strings.Join(errores, "\n  "))
	}
	return nil
}

func asegurarHistorial(ctx context.Context, db *sql.DB) error {
	var existe int
	err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM user_tables WHERE table_name = 'HISTORIAL_ESQUEMA'`).Scan(&existe)
	if err != nil {
		return fmt.Errorf("buscar historial: %w", err)
	}
	if existe > 0 {
		return nil
	}
	if _, err := db.ExecContext(ctx, crearHistorial); err != nil {
		return fmt.Errorf("crear historial: %w", err)
	}
	return nil
}

// leerHistorial devuelve el checksum de cada versión ya aplicada.
func leerHistorial(ctx context.Context, db *sql.DB) (map[int]string, error) {
	filas, err := db.QueryContext(ctx, `SELECT version, checksum FROM historial_esquema`)
	if err != nil {
		return nil, fmt.Errorf("leer historial: %w", err)
	}
	defer func() { _ = filas.Close() }()

	aplicados := make(map[int]string)
	for filas.Next() {
		var version int
		var checksum string
		if err := filas.Scan(&version, &checksum); err != nil {
			return nil, fmt.Errorf("leer historial: %w", err)
		}
		aplicados[version] = checksum
	}
	if err := filas.Err(); err != nil {
		return nil, fmt.Errorf("leer historial: %w", err)
	}
	return aplicados, nil
}

func anotar(ctx context.Context, db *sql.DB, script Script, duracion time.Duration) error {
	_, err := db.ExecContext(ctx,
		`INSERT INTO historial_esquema (version, descripcion, archivo, checksum, duracion_ms)
		 VALUES (:1, :2, :3, :4, :5)`,
		script.Version, script.Descripcion, script.Archivo, script.Checksum, duracion.Milliseconds())
	if err != nil {
		return fmt.Errorf("anotar %s en el historial: %w", script.Archivo, err)
	}
	return nil
}

// Esperar reintenta la conexión hasta que la base responda o venza el plazo.
// Oracle tarda en aceptar conexiones después de que el contenedor arranca.
func Esperar(ctx context.Context, db *sql.DB, plazo time.Duration) error {
	limite := time.Now().Add(plazo)
	for {
		intento, cancelar := context.WithTimeout(ctx, 5*time.Second)
		err := db.PingContext(intento)
		cancelar()
		if err == nil {
			return nil
		}
		if time.Now().After(limite) {
			return fmt.Errorf("la base no respondió en %s: %w", plazo, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}
