package oracledb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
)

// abrirPrueba se conecta a TEST_ORACLE_DSN y omite la prueba si no está
// definida. La base debe tener el esquema ya migrado (go run ./cmd/migrar).
func abrirPrueba(t *testing.T) *sql.DB {
	t.Helper()

	dsn := os.Getenv("TEST_ORACLE_DSN")
	if dsn == "" {
		t.Skip("TEST_ORACLE_DSN no está definida")
	}
	db, err := Abrir(context.Background(), Config{DSN: dsn})
	if err != nil {
		t.Fatalf("no se pudo conectar: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

var consecutivo atomic.Int64

// codigoDePrueba devuelve un código único que empieza con "go_", así la
// limpieza nunca toca datos que no sean de estas pruebas.
func codigoDePrueba() string {
	return fmt.Sprintf("go_%d_%d", time.Now().UnixNano()%1_000_000_000, consecutivo.Add(1))
}

// enlaceDePrueba arma un enlace y programa su borrado al terminar la prueba.
func enlaceDePrueba(t *testing.T, db *sql.DB) links.Link {
	t.Helper()

	enlace := links.Link{
		Code:            codigoDePrueba(),
		URL:             "https://example.com",
		CreatedAt:       time.Now().UTC().Truncate(time.Microsecond),
		DeleteTokenHash: "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
	}
	t.Cleanup(func() {
		if _, err := db.Exec(`DELETE FROM enlaces WHERE codigo = :1`, enlace.Code); err != nil {
			t.Errorf("no se pudo limpiar: %v", err)
		}
	})
	return enlace
}

// guardado crea un enlace de prueba ya guardado.
func guardado(t *testing.T, db *sql.DB) links.Link {
	t.Helper()

	enlace := enlaceDePrueba(t, db)
	if err := NuevoEnlaces(db).Save(context.Background(), enlace); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	return enlace
}

func TestEnlacesGuardaYBusca(t *testing.T) {
	db := abrirPrueba(t)
	enlace := guardado(t, db)

	encontrado, err := NuevoEnlaces(db).Find(context.Background(), enlace.Code)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if encontrado.URL != enlace.URL || encontrado.Clicks != 0 || encontrado.DeleteTokenHash != enlace.DeleteTokenHash ||
		!encontrado.CreatedAt.Equal(enlace.CreatedAt) || !encontrado.ExpiresAt.IsZero() {
		t.Errorf("enlace inesperado: %+v, se guardó %+v", encontrado, enlace)
	}
}

func TestEnlacesRechazaCodigoDuplicado(t *testing.T) {
	db := abrirPrueba(t)
	enlace := guardado(t, db)

	if err := NuevoEnlaces(db).Save(context.Background(), enlace); !errors.Is(err, links.ErrCodeExists) {
		t.Fatalf("error = %v, se esperaba ErrCodeExists", err)
	}
}

func TestEnlacesRechazaDatosQueElEsquemaNoAcepta(t *testing.T) {
	db := abrirPrueba(t)
	casos := map[string]func(*links.Link){
		"URL sin http":            func(l *links.Link) { l.URL = "ftp://example.com" },
		"URL de 2049 caracteres":  func(l *links.Link) { l.URL = fmt.Sprintf("https://example.com/%02029d", 0) },
		"expira antes de crearse": func(l *links.Link) { l.ExpiresAt = l.CreatedAt.Add(-time.Hour) },
		"código con espacios":     func(l *links.Link) { l.Code = "con espacio" },
	}
	for nombre, alterar := range casos {
		t.Run(nombre, func(t *testing.T) {
			enlace := enlaceDePrueba(t, db)
			alterar(&enlace)

			if err := NuevoEnlaces(db).Save(context.Background(), enlace); !errors.Is(err, ErrDatoInvalido) {
				t.Fatalf("error = %v, se esperaba ErrDatoInvalido", err)
			}
		})
	}
}

func TestEnlacesDevuelveNotFound(t *testing.T) {
	enlaces := NuevoEnlaces(abrirPrueba(t))

	if _, err := enlaces.Find(context.Background(), "noexiste"); !errors.Is(err, links.ErrNotFound) {
		t.Fatalf("Find: error = %v, se esperaba ErrNotFound", err)
	}
	if _, err := enlaces.IncrementClicks(context.Background(), "noexiste"); !errors.Is(err, links.ErrNotFound) {
		t.Fatalf("IncrementClicks: error = %v, se esperaba ErrNotFound", err)
	}
	if err := enlaces.Delete(context.Background(), "noexiste"); !errors.Is(err, links.ErrNotFound) {
		t.Fatalf("Delete: error = %v, se esperaba ErrNotFound", err)
	}
}

func TestEnlacesElimina(t *testing.T) {
	db := abrirPrueba(t)
	enlace := guardado(t, db)
	enlaces := NuevoEnlaces(db)

	if err := enlaces.Delete(context.Background(), enlace.Code); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if _, err := enlaces.Find(context.Background(), enlace.Code); !errors.Is(err, links.ErrNotFound) {
		t.Fatalf("error = %v, el enlace sigue guardado", err)
	}
}

func TestEnlacesSumaElClicYLoAnota(t *testing.T) {
	db := abrirPrueba(t)
	enlace := guardado(t, db)

	visitado, err := NuevoEnlaces(db).IncrementClicks(context.Background(), enlace.Code)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if visitado.Clicks != 1 || visitado.URL != enlace.URL {
		t.Errorf("enlace inesperado: %+v", visitado)
	}

	var anotados int
	err = db.QueryRow(`SELECT COUNT(*) FROM clics c JOIN enlaces e ON e.id = c.enlace_id WHERE e.codigo = :1`,
		enlace.Code).Scan(&anotados)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if anotados != 1 {
		t.Errorf("clics anotados = %d, se esperaba 1", anotados)
	}
}

func TestEnlacesNoCuentaClicsDeUnEnlaceVencido(t *testing.T) {
	db := abrirPrueba(t)
	enlace := enlaceDePrueba(t, db)
	enlace.CreatedAt = time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Microsecond)
	enlace.ExpiresAt = enlace.CreatedAt.Add(24 * time.Hour)
	enlaces := NuevoEnlaces(db)
	if err := enlaces.Save(context.Background(), enlace); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if _, err := enlaces.IncrementClicks(context.Background(), enlace.Code); !errors.Is(err, links.ErrExpired) {
		t.Fatalf("error = %v, se esperaba ErrExpired", err)
	}
	encontrado, err := enlaces.Find(context.Background(), enlace.Code)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if encontrado.Clicks != 0 || !encontrado.ExpiresAt.Equal(enlace.ExpiresAt) {
		t.Errorf("enlace inesperado: %+v", encontrado)
	}
}

func TestEnlacesNoPierdeClicsSimultaneos(t *testing.T) {
	const visitas = 50
	db := abrirPrueba(t)
	enlace := guardado(t, db)
	enlaces := NuevoEnlaces(db)

	var wg sync.WaitGroup
	for range visitas {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := enlaces.IncrementClicks(context.Background(), enlace.Code); err != nil {
				t.Errorf("error inesperado: %v", err)
			}
		}()
	}
	wg.Wait()

	final, err := enlaces.Find(context.Background(), enlace.Code)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if final.Clicks != visitas {
		t.Errorf("clics = %d, se esperaban %d", final.Clicks, visitas)
	}
}

func TestEnlacesNoDejaCursoresNiConexionesAbiertas(t *testing.T) {
	db := abrirPrueba(t)
	enlace := guardado(t, db)
	enlaces := NuevoEnlaces(db)

	// Más lecturas que el límite OPEN_CURSORS por defecto (300): si algún
	// cursor quedara abierto, Oracle respondería ORA-01000.
	for i := range 400 {
		if _, err := enlaces.Find(context.Background(), enlace.Code); err != nil {
			t.Fatalf("lectura %d: %v", i, err)
		}
		if _, err := enlaces.Find(context.Background(), "noexiste"); !errors.Is(err, links.ErrNotFound) {
			t.Fatalf("lectura %d: error = %v", i, err)
		}
	}
	if enUso := db.Stats().InUse; enUso != 0 {
		t.Errorf("conexiones en uso = %d, todas debieron volver al pool", enUso)
	}
}

// loteDePrueba arma un lote de enlaces nuevos que se borran al terminar.
func loteDePrueba(t *testing.T, db *sql.DB, cantidad int) *Lote {
	t.Helper()

	lote := NuevoLote()
	prefijo := codigoDePrueba()
	t.Cleanup(func() {
		if _, err := db.Exec(`DELETE FROM enlaces WHERE codigo LIKE :1`, prefijo+"%"); err != nil {
			t.Errorf("no se pudo limpiar: %v", err)
		}
	})
	creado := time.Now().UTC().Truncate(time.Microsecond)
	for i := range cantidad {
		enlace := links.Link{Code: fmt.Sprintf("%s_%d", prefijo, i), URL: "https://example.com/lote", CreatedAt: creado}
		if err := lote.Agregar(enlace); err != nil {
			t.Fatalf("error inesperado: %v", err)
		}
	}
	return lote
}

func contarLote(t *testing.T, db *sql.DB, loteID int64) int {
	t.Helper()

	var total int
	if err := db.QueryRow(`SELECT COUNT(*) FROM enlaces WHERE lote_id = :1`, loteID).Scan(&total); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	return total
}

func TestImportarGuardaElLoteEnVariosTrozos(t *testing.T) {
	db := abrirPrueba(t)
	// Un enlace más que dos trozos completos: obliga a tres llamadas.
	lote := loteDePrueba(t, db, 2*tamanoTrozo+1)

	resultado, err := NuevoEnlaces(db).Importar(context.Background(), lote)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if resultado.Insertados != lote.Cantidad() || resultado.Rechazados != 0 || resultado.LoteID == 0 {
		t.Errorf("resultado inesperado: %+v", resultado)
	}
	if guardados := contarLote(t, db, resultado.LoteID); guardados != lote.Cantidad() {
		t.Errorf("enlaces con el número de lote = %d, se esperaban %d", guardados, lote.Cantidad())
	}
}

func TestImportarApartaLosRechazados(t *testing.T) {
	db := abrirPrueba(t)
	existente := guardado(t, db)
	lote := loteDePrueba(t, db, 3)
	if err := lote.Agregar(existente); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	invalido := enlaceDePrueba(t, db)
	invalido.URL = "sin-esquema"
	if err := lote.Agregar(invalido); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	resultado, err := NuevoEnlaces(db).Importar(context.Background(), lote)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if resultado.Insertados != 3 || resultado.Rechazados != 2 {
		t.Errorf("resultado = %+v, se esperaban 3 insertados y 2 rechazados", resultado)
	}
}

func TestImportarRechazaUnLoteVacio(t *testing.T) {
	db := abrirPrueba(t)

	if _, err := NuevoEnlaces(db).Importar(context.Background(), NuevoLote()); !errors.Is(err, ErrLoteInvalido) {
		t.Fatalf("error = %v, se esperaba ErrLoteInvalido", err)
	}
}

func TestImportarDeshaceTodoSiSeCancela(t *testing.T) {
	db := abrirPrueba(t)
	lote := loteDePrueba(t, db, tamanoTrozo+1)
	ctx, cancelar := context.WithCancel(context.Background())
	// Se cancela antes de empezar: ningún trozo debe quedar guardado.
	cancelar()

	if _, err := NuevoEnlaces(db).Importar(ctx, lote); err == nil {
		t.Fatal("se esperaba un error por la cancelación")
	}

	var guardados int
	prefijo := lote.filas[0].Codigo[:len(lote.filas[0].Codigo)-2]
	if err := db.QueryRow(`SELECT COUNT(*) FROM enlaces WHERE codigo LIKE :1`, prefijo+"%").Scan(&guardados); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if guardados != 0 {
		t.Errorf("quedaron %d enlaces de un lote cancelado", guardados)
	}
}

// El servicio de reglas de negocio funciona igual sobre Oracle que sobre los
// otros almacenamientos: crear, visitar, expirar y eliminar con token.
func TestElServicioFuncionaSobreOracle(t *testing.T) {
	db := abrirPrueba(t)
	servicio := links.NewService(NuevoEnlaces(db))
	ctx := context.Background()

	creado, err := servicio.Create(ctx, links.NewLink{URL: "https://example.com/oracle", ExpiresInDays: 7})
	if err != nil {
		t.Fatalf("crear: %v", err)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM enlaces WHERE codigo = :1`, creado.Code) })

	visitado, err := servicio.Visit(ctx, creado.Code)
	if err != nil || visitado.Clicks != 1 || !visitado.ExpiresAt.Equal(creado.ExpiresAt) {
		t.Fatalf("visitar: enlace = %+v, error = %v", visitado, err)
	}
	if err := servicio.Delete(ctx, creado.Code, "token-incorrecto"); !errors.Is(err, links.ErrForbidden) {
		t.Fatalf("eliminar con token incorrecto: error = %v", err)
	}
	if err := servicio.Delete(ctx, creado.Code, creado.DeleteToken); err != nil {
		t.Fatalf("eliminar: %v", err)
	}
	if _, err := servicio.Resolve(ctx, creado.Code); !errors.Is(err, links.ErrNotFound) {
		t.Fatalf("el enlace sigue guardado: %v", err)
	}
}
