package links

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"
)

// newTestOracle se conecta a TEST_ORACLE_DSN y omite la prueba si no está
// definida. La base debe tener el esquema ya migrado (go run ./cmd/migrar).
func newTestOracle(t *testing.T) *OracleStore {
	t.Helper()

	dsn := os.Getenv("TEST_ORACLE_DSN")
	if dsn == "" {
		t.Skip("TEST_ORACLE_DSN no está definida")
	}

	store, err := NewOracleStore(context.Background(), OracleConfig{DSN: dsn})
	if err != nil {
		t.Fatalf("no se pudo conectar: %v", err)
	}
	t.Cleanup(store.Close)
	return store
}

// saveOracleLink crea un enlace con código aleatorio y lo borra al terminar.
func saveOracleLink(t *testing.T, store *OracleStore) Link {
	t.Helper()

	code, err := generateCode()
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	link := Link{
		Code:            code,
		URL:             "https://example.com",
		CreatedAt:       time.Now().UTC().Truncate(time.Microsecond),
		DeleteTokenHash: hashToken("token"),
	}
	if err := store.Save(context.Background(), link); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	t.Cleanup(func() {
		if _, err := store.db.Exec(`DELETE FROM enlaces WHERE codigo = :1`, code); err != nil {
			t.Errorf("no se pudo limpiar: %v", err)
		}
	})
	return link
}

func TestOracleGuardaYBusca(t *testing.T) {
	store := newTestOracle(t)
	link := saveOracleLink(t, store)

	found, err := store.Find(context.Background(), link.Code)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if found.URL != link.URL || found.Clicks != 0 || found.DeleteTokenHash != link.DeleteTokenHash ||
		!found.CreatedAt.Equal(link.CreatedAt) || !found.ExpiresAt.IsZero() {
		t.Errorf("enlace inesperado: %+v, se guardó %+v", found, link)
	}
}

func TestOracleRechazaCodigoDuplicado(t *testing.T) {
	store := newTestOracle(t)
	link := saveOracleLink(t, store)

	if err := store.Save(context.Background(), link); !errors.Is(err, ErrCodeExists) {
		t.Fatalf("error = %v, se esperaba ErrCodeExists", err)
	}
}

func TestOracleDevuelveNotFound(t *testing.T) {
	store := newTestOracle(t)

	if _, err := store.Find(context.Background(), "noexiste"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Find: error = %v, se esperaba ErrNotFound", err)
	}
	if _, err := store.IncrementClicks(context.Background(), "noexiste"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("IncrementClicks: error = %v, se esperaba ErrNotFound", err)
	}
	if err := store.Delete(context.Background(), "noexiste"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete: error = %v, se esperaba ErrNotFound", err)
	}
}

func TestOracleElimina(t *testing.T) {
	store := newTestOracle(t)
	link := saveOracleLink(t, store)

	if err := store.Delete(context.Background(), link.Code); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if _, err := store.Find(context.Background(), link.Code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, el enlace sigue guardado", err)
	}
}

func TestOracleNoPierdeClicsSimultaneos(t *testing.T) {
	const visitas = 50
	store := newTestOracle(t)
	link := saveOracleLink(t, store)

	var wg sync.WaitGroup
	for range visitas {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := store.IncrementClicks(context.Background(), link.Code); err != nil {
				t.Errorf("error inesperado: %v", err)
			}
		}()
	}
	wg.Wait()

	final, err := store.Find(context.Background(), link.Code)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if final.Clicks != visitas {
		t.Errorf("clics = %d, se esperaban %d", final.Clicks, visitas)
	}
}

func TestOracleGuardaLaExpiracion(t *testing.T) {
	store := newTestOracle(t)

	code, err := generateCode()
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	creado := time.Date(2026, 11, 22, 12, 0, 0, 123456000, time.UTC)
	vence := creado.AddDate(0, 0, 7)
	if err := store.Save(context.Background(), Link{Code: code, URL: "https://example.com", CreatedAt: creado, ExpiresAt: vence}); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Delete(context.Background(), code); err != nil {
			t.Errorf("no se pudo limpiar: %v", err)
		}
	})

	found, err := store.Find(context.Background(), code)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if !found.ExpiresAt.Equal(vence) || !found.CreatedAt.Equal(creado) {
		t.Errorf("fechas = %v / %v, se esperaban %v / %v", found.CreatedAt, found.ExpiresAt, creado, vence)
	}
	if found.DeleteTokenHash != "" {
		t.Errorf("hash = %q, se esperaba vacío (NULL en Oracle)", found.DeleteTokenHash)
	}
}

func TestOracleGuardaVarios(t *testing.T) {
	store := newTestOracle(t)
	existente := saveOracleLink(t, store)

	nuevos := []Link{existente}
	for range 3 {
		code, err := generateCode()
		if err != nil {
			t.Fatalf("error inesperado: %v", err)
		}
		nuevos = append(nuevos, Link{Code: code, URL: "https://example.com", CreatedAt: time.Now().UTC()})
		t.Cleanup(func() { _, _ = store.db.Exec(`DELETE FROM enlaces WHERE codigo = :1`, code) })
	}

	guardados, err := store.SaveAll(context.Background(), nuevos)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if guardados != 3 {
		t.Errorf("guardados = %d, se esperaban 3 (el repetido se salta)", guardados)
	}
}

func TestOracleConfigCompletaLosValoresPorDefecto(t *testing.T) {
	config := OracleConfig{DSN: "oracle://x", MaxOpen: 50}.withDefaults()

	if config.MaxOpen != 50 {
		t.Errorf("MaxOpen = %d, se debe respetar el valor indicado", config.MaxOpen)
	}
	if config.MaxIdle != defaultMaxIdle || config.MaxLifetime != defaultMaxLifetime || config.MaxIdleTime != defaultMaxIdleTime {
		t.Errorf("valores por defecto incompletos: %+v", config)
	}
}

func TestOracleExigeLaConexion(t *testing.T) {
	if _, err := NewOracleStore(context.Background(), OracleConfig{}); err == nil {
		t.Fatal("se esperaba un error por DSN vacío")
	}
}
