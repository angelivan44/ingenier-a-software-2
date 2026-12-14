// Prueba de carga y volumen contra Oracle. Compara dos formas de hacer el
// mismo trabajo:
//
//   - antes: SQL escrito en la aplicación, una sentencia por viaje de red.
//   - después: procedimientos almacenados de pkg_enlaces.
//
// Mide la importación masiva de enlaces y el registro de clics simultáneos,
// comprueba que ambos caminos dejan los mismos datos y borra lo que creó.
//
//	carga -registros 10000 -clics 2000 -concurrencia 20 -repeticiones 3
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
	"github.com/angelivan44/ingenier-a-software-2/internal/oracledb"
)

type opciones struct {
	registros    int
	clics        int
	concurrencia int
	repeticiones int
	mejoraMinima float64
}

// medicion es el resultado de un escenario en una de sus dos formas.
type medicion struct {
	operaciones int
	duracion    time.Duration
	// latencias de cada operación; vacío en la importación, que es una sola.
	latencias []time.Duration
}

func (m medicion) porSegundo() float64 {
	return float64(m.operaciones) / m.duracion.Seconds()
}

func (m medicion) percentil(p float64) time.Duration {
	if len(m.latencias) == 0 {
		return 0
	}
	ordenadas := append([]time.Duration(nil), m.latencias...)
	sort.Slice(ordenadas, func(i, j int) bool { return ordenadas[i] < ordenadas[j] })
	return ordenadas[int(float64(len(ordenadas)-1)*p)]
}

func main() {
	var o opciones
	flag.IntVar(&o.registros, "registros", 10000, "enlaces a importar en cada medición")
	flag.IntVar(&o.clics, "clics", 2000, "visitas a registrar en cada medición")
	flag.IntVar(&o.concurrencia, "concurrencia", 20, "visitas simultáneas")
	flag.IntVar(&o.repeticiones, "repeticiones", 3, "veces que se repite cada medición; se informa la mediana")
	flag.Float64Var(&o.mejoraMinima, "mejora-minima", 1, "falla si la importación por lote no es al menos tantas veces más rápida")
	flag.Parse()

	if err := ejecutar(context.Background(), o, os.Stdout); err != nil {
		escribir(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func ejecutar(ctx context.Context, o opciones, salida io.Writer) error {
	config, err := oracledb.ConfigDesdeEntorno(os.Getenv)
	if err != nil {
		return err
	}
	config.MaxAbiertas = max(o.concurrencia, 5)
	config.MaxInactivas = config.MaxAbiertas
	db, err := oracledb.Abrir(ctx, config)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	prefijo := fmt.Sprintf("carga%d", time.Now().Unix()%100000)
	defer limpiar(db, prefijo)

	var importarAntes, importarDespues, clicAntes, clicDespues []medicion
	for repeticion := range o.repeticiones {
		antes, despues, err := medirImportacion(ctx, db, o, fmt.Sprintf("%s_%d", prefijo, repeticion))
		if err != nil {
			return fmt.Errorf("importación: %w", err)
		}
		importarAntes, importarDespues = append(importarAntes, antes), append(importarDespues, despues)

		antes, despues, err = medirClics(ctx, db, o, fmt.Sprintf("%s_c%d", prefijo, repeticion))
		if err != nil {
			return fmt.Errorf("clics: %w", err)
		}
		clicAntes, clicDespues = append(clicAntes, antes), append(clicDespues, despues)
	}

	ia, id := mediana(importarAntes), mediana(importarDespues)
	ca, cd := mediana(clicAntes), mediana(clicDespues)
	mejora := ia.duracion.Seconds() / id.duracion.Seconds()

	escribir(salida, "Prueba de carga contra Oracle (mediana de %d repeticiones)\n\n", o.repeticiones)
	escribir(salida, "| Escenario | Forma | Operaciones | Tiempo total | Operaciones/s | p50 | p95 |\n")
	escribir(salida, "|---|---|---:|---:|---:|---:|---:|\n")
	fila(salida, fmt.Sprintf("Importar %d enlaces", o.registros), "Antes: INSERT fila por fila", ia)
	fila(salida, fmt.Sprintf("Importar %d enlaces", o.registros), "Después: pkg_enlaces.importar_lote", id)
	fila(salida, fmt.Sprintf("%d clics, %d simultáneos", o.clics, o.concurrencia), "Antes: 3 sentencias + COMMIT", ca)
	fila(salida, fmt.Sprintf("%d clics, %d simultáneos", o.clics, o.concurrencia), "Después: pkg_enlaces.registrar_clic", cd)
	escribir(salida, "\nImportación por lote: %.1f veces más rápida.\n", mejora)
	escribir(salida, "Registro de clics: %.1f veces más operaciones por segundo.\n", cd.porSegundo()/ca.porSegundo())

	escribir(salida, "\nTiempo total de cada repetición:\n")
	detalle(salida, "Importar, antes", importarAntes)
	detalle(salida, "Importar, después", importarDespues)
	detalle(salida, "Clics, antes", clicAntes)
	detalle(salida, "Clics, después", clicDespues)

	if mejora < o.mejoraMinima {
		return fmt.Errorf("la importación por lote fue %.1f veces más rápida y el mínimo exigido es %.1f", mejora, o.mejoraMinima)
	}
	return nil
}

func fila(salida io.Writer, escenario, forma string, m medicion) {
	p50, p95 := "—", "—"
	if len(m.latencias) > 0 {
		p50, p95 = milisegundos(m.percentil(0.50)), milisegundos(m.percentil(0.95))
	}
	escribir(salida, "| %s | %s | %d | %s | %.0f | %s | %s |\n",
		escenario, forma, m.operaciones, milisegundos(m.duracion), m.porSegundo(), p50, p95)
}

// detalle muestra todas las repeticiones, no solo la mediana, para que se
// vea cuánto varían.
func detalle(salida io.Writer, nombre string, mediciones []medicion) {
	escribir(salida, "- %s:", nombre)
	for _, m := range mediciones {
		escribir(salida, " %s", milisegundos(m.duracion))
	}
	escribir(salida, "\n")
}

func milisegundos(d time.Duration) string {
	return fmt.Sprintf("%.1f ms", float64(d.Microseconds())/1000)
}

// mediana devuelve la medición con el tiempo total del medio.
func mediana(mediciones []medicion) medicion {
	ordenadas := append([]medicion(nil), mediciones...)
	sort.Slice(ordenadas, func(i, j int) bool { return ordenadas[i].duracion < ordenadas[j].duracion })
	return ordenadas[len(ordenadas)/2]
}

// medirImportacion guarda la misma cantidad de enlaces de las dos formas y
// comprueba que las dos dejaron todas las filas.
func medirImportacion(ctx context.Context, db *sql.DB, o opciones, prefijo string) (antes, despues medicion, err error) {
	filaPorFila := generar(prefijo+"a", o.registros)
	inicio := time.Now()
	if err := guardarFilaPorFila(ctx, db, filaPorFila); err != nil {
		return antes, despues, err
	}
	antes = medicion{operaciones: o.registros, duracion: time.Since(inicio)}

	lote := oracledb.NuevoLote()
	for _, enlace := range generar(prefijo+"d", o.registros) {
		if err := lote.Agregar(enlace); err != nil {
			return antes, despues, err
		}
	}
	inicio = time.Now()
	resultado, err := oracledb.NuevoEnlaces(db).Importar(ctx, lote)
	if err != nil {
		return antes, despues, err
	}
	despues = medicion{operaciones: o.registros, duracion: time.Since(inicio)}

	if resultado.Rechazados != 0 {
		return antes, despues, fmt.Errorf("el lote rechazó %d enlaces", resultado.Rechazados)
	}
	return antes, despues, verificarImportacion(ctx, db, prefijo, o.registros)
}

// verificarImportacion comprueba que las dos formas guardaron todas las filas.
func verificarImportacion(ctx context.Context, db *sql.DB, prefijo string, esperados int) error {
	for _, forma := range []string{"a", "d"} {
		guardados, err := contar(ctx, db, prefijo+forma)
		if err != nil {
			return err
		}
		if guardados != esperados {
			return fmt.Errorf("la forma %q dejó %d enlaces de %d", forma, guardados, esperados)
		}
	}
	return nil
}

// medirClics registra visitas simultáneas repartidas entre 50 enlaces y
// comprueba que no se perdió ninguna.
func medirClics(ctx context.Context, db *sql.DB, o opciones, prefijo string) (antes, despues medicion, err error) {
	const enlacesVisitados = 50
	repositorio := oracledb.NuevoEnlaces(db)
	lote := oracledb.NuevoLote()
	destinos := generar(prefijo, enlacesVisitados)
	for _, enlace := range destinos {
		if err := lote.Agregar(enlace); err != nil {
			return antes, despues, err
		}
	}
	if _, err := repositorio.Importar(ctx, lote); err != nil {
		return antes, despues, err
	}

	antes, err = visitarEnParalelo(o, destinos, func(codigo string) error {
		return clicConSQLEmbebido(ctx, db, codigo)
	})
	if err != nil {
		return antes, despues, err
	}
	despues, err = visitarEnParalelo(o, destinos, func(codigo string) error {
		_, err := repositorio.IncrementClicks(ctx, codigo)
		return err
	})
	if err != nil {
		return antes, despues, err
	}

	return antes, despues, verificarClics(ctx, db, prefijo, int64(2*o.clics))
}

// verificarClics comprueba que el contador de los enlaces y la bitácora de
// clics suman lo mismo que las visitas hechas.
func verificarClics(ctx context.Context, db *sql.DB, prefijo string, esperados int64) error {
	var contados, anotados int64
	err := db.QueryRowContext(ctx, `SELECT NVL(SUM(clics), 0) FROM enlaces WHERE codigo LIKE :1`, prefijo+"%").Scan(&contados)
	if err != nil {
		return err
	}
	err = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM clics c JOIN enlaces e ON e.id = c.enlace_id WHERE e.codigo LIKE :1`, prefijo+"%").Scan(&anotados)
	if err != nil {
		return err
	}
	if contados != esperados || anotados != esperados {
		return fmt.Errorf("se perdieron clics: contador %d, bitácora %d, esperados %d", contados, anotados, esperados)
	}
	return nil
}

// visitarEnParalelo reparte las visitas entre o.concurrencia trabajadores.
func visitarEnParalelo(o opciones, destinos []links.Link, visitar func(codigo string) error) (medicion, error) {
	latencias := make([]time.Duration, o.clics)
	trabajos := make(chan int)
	var grupo sync.WaitGroup
	var unaVez sync.Once
	var primerError error

	inicio := time.Now()
	for range o.concurrencia {
		grupo.Add(1)
		go func() {
			defer grupo.Done()
			for i := range trabajos {
				comienzo := time.Now()
				if err := visitar(destinos[i%len(destinos)].Code); err != nil {
					unaVez.Do(func() { primerError = err })
				}
				latencias[i] = time.Since(comienzo)
			}
		}()
	}
	for i := range o.clics {
		trabajos <- i
	}
	close(trabajos)
	grupo.Wait()

	return medicion{operaciones: o.clics, duracion: time.Since(inicio), latencias: latencias}, primerError
}

// generar arma enlaces con códigos consecutivos a partir del prefijo.
func generar(prefijo string, cantidad int) []links.Link {
	creado := time.Now().UTC().Truncate(time.Microsecond)
	enlaces := make([]links.Link, cantidad)
	for i := range enlaces {
		enlaces[i] = links.Link{
			Code:      fmt.Sprintf("%s_%d", prefijo, i),
			URL:       fmt.Sprintf("https://example.com/campana/producto-%d?origen=carga", i),
			CreatedAt: creado,
		}
	}
	return enlaces
}

func contar(ctx context.Context, db *sql.DB, prefijo string) (int, error) {
	var total int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM enlaces WHERE codigo LIKE :1`, prefijo+"%").Scan(&total)
	return total, err
}

// limpiar borra todo lo que creó la prueba; los clics se van en cascada.
func limpiar(db *sql.DB, prefijo string) {
	if _, err := db.Exec(`DELETE FROM enlaces WHERE codigo LIKE :1`, prefijo+"%"); err != nil {
		escribir(os.Stderr, "no se pudo limpiar: %v\n", err)
	}
}

// escribir imprime en la salida. Si la salida falla (por ejemplo, una tubería
// cerrada) no hay nada útil que hacer con ese error.
func escribir(salida io.Writer, formato string, valores ...any) {
	_, _ = fmt.Fprintf(salida, formato, valores...)
}
