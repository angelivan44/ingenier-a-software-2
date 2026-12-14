package oracledb

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
)

// Las pruebas de procesos por lotes usan fechas del año 2002: los
// procedimientos reciben la fecha como parámetro y así solo ven estos datos,
// sin cruzarse con las pruebas PL/SQL (años 2000 y 2001) ni con datos reales.
var diaDePrueba = time.Date(2002, 5, 20, 0, 0, 0, 0, time.UTC)

// visitar registra clics en un instante fijo llamando al procedimiento.
func visitar(t *testing.T, db *sql.DB, codigo string, cuando time.Time, veces int) {
	t.Helper()

	for range veces {
		err := leerCursor(context.Background(), db, `BEGIN pkg_enlaces.registrar_clic(:1, :2, :3); END;`,
			argumentosDeClic(codigo, cuando), func(*sql.Rows) error { return nil })
		if err != nil {
			t.Fatalf("no se pudo registrar el clic: %v", err)
		}
	}
}

// antiguo guarda un enlace creado en 2002, con vencimiento opcional.
func antiguo(t *testing.T, db *sql.DB, vence time.Time) links.Link {
	t.Helper()

	enlace := enlaceDePrueba(t, db)
	enlace.CreatedAt = time.Date(2002, 1, 1, 0, 0, 0, 0, time.UTC)
	enlace.ExpiresAt = vence
	if err := NuevoEnlaces(db).Save(context.Background(), enlace); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	return enlace
}

func TestCierreDiarioConsolidaYSePuedeRepetir(t *testing.T) {
	db := abrirPrueba(t)
	mantenimiento := NuevoMantenimiento(db)
	muyVisitado := antiguo(t, db, time.Time{})
	pocoVisitado := antiguo(t, db, time.Time{})
	mediodia := diaDePrueba.Add(12 * time.Hour)
	visitar(t, db, muyVisitado.Code, mediodia, 4)
	visitar(t, db, pocoVisitado.Code, mediodia, 1)
	ctx := context.Background()

	cierre, err := mantenimiento.CierreDiario(ctx, mediodia)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if cierre.Enlaces != 2 || cierre.Clics != 5 {
		t.Errorf("cierre = %+v, se esperaban 2 enlaces y 5 clics", cierre)
	}

	repetido, err := mantenimiento.CierreDiario(ctx, mediodia)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if repetido.Clics != 0 {
		t.Errorf("el segundo cierre consolidó %d clics, se esperaba 0", repetido.Clics)
	}

	top, err := mantenimiento.TopDelDia(ctx, diaDePrueba, 1)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(top) != 1 || top[0].Codigo != muyVisitado.Code || top[0].Clics != 4 || top[0].URL != muyVisitado.URL {
		t.Errorf("top inesperado: %+v", top)
	}
}

func TestClicsDelDiaSumaPendientesYConsolidados(t *testing.T) {
	db := abrirPrueba(t)
	mantenimiento := NuevoMantenimiento(db)
	enlace := antiguo(t, db, time.Time{})
	otroDia := diaDePrueba.AddDate(0, 0, 3)
	visitar(t, db, enlace.Code, otroDia.Add(time.Hour), 2)
	ctx := context.Background()
	if _, err := mantenimiento.CierreDiario(ctx, otroDia); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	visitar(t, db, enlace.Code, otroDia.Add(2*time.Hour), 1)

	clics, err := mantenimiento.ClicsDelDia(ctx, enlace.Code, otroDia)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if clics != 3 {
		t.Errorf("clics = %d, se esperaban 3 (2 consolidados y 1 pendiente)", clics)
	}

	if _, err := mantenimiento.ClicsDelDia(ctx, "noexiste", otroDia); !errors.Is(err, links.ErrNotFound) {
		t.Errorf("error = %v, se esperaba ErrNotFound", err)
	}
}

func TestPurgarExpiradosRespetaLaRetencion(t *testing.T) {
	db := abrirPrueba(t)
	mantenimiento := NuevoMantenimiento(db)
	vencido := antiguo(t, db, time.Date(2002, 2, 1, 0, 0, 0, 0, time.UTC))
	vigente := antiguo(t, db, time.Time{})
	ahora := time.Date(2002, 2, 11, 0, 0, 0, 0, time.UTC)
	ctx := context.Background()

	// Lleva 10 días vencido: con 30 de retención todavía se conserva.
	eliminados, err := mantenimiento.PurgarExpirados(ctx, Purga{Ahora: ahora, DiasRetencion: 30, TamanoLote: 100})
	if err != nil || eliminados != 0 {
		t.Fatalf("eliminados = %d, error = %v; no debía borrar nada", eliminados, err)
	}

	eliminados, err = mantenimiento.PurgarExpirados(ctx, Purga{Ahora: ahora, DiasRetencion: 10, TamanoLote: 100})
	if err != nil || eliminados != 1 {
		t.Fatalf("eliminados = %d, error = %v; debía borrar el enlace vencido", eliminados, err)
	}
	enlaces := NuevoEnlaces(db)
	if _, err := enlaces.Find(ctx, vencido.Code); !errors.Is(err, links.ErrNotFound) {
		t.Errorf("el enlace vencido sigue guardado: %v", err)
	}
	if _, err := enlaces.Find(ctx, vigente.Code); err != nil {
		t.Errorf("el enlace sin vencimiento no debía borrarse: %v", err)
	}
}

func TestLosProcesosRechazanParametrosFueraDeRango(t *testing.T) {
	mantenimiento := NuevoMantenimiento(abrirPrueba(t))
	ctx := context.Background()

	if _, err := mantenimiento.PurgarExpirados(ctx, Purga{TamanoLote: 0}); !errors.Is(err, ErrDatoInvalido) {
		t.Errorf("purga con lote 0: error = %v, se esperaba ErrDatoInvalido", err)
	}
	if _, err := mantenimiento.PurgarExpirados(ctx, Purga{DiasRetencion: -1, TamanoLote: 10}); !errors.Is(err, ErrDatoInvalido) {
		t.Errorf("purga con retención negativa: error = %v, se esperaba ErrDatoInvalido", err)
	}
	if _, err := mantenimiento.TopDelDia(ctx, diaDePrueba, 101); !errors.Is(err, ErrDatoInvalido) {
		t.Errorf("top con límite 101: error = %v, se esperaba ErrDatoInvalido", err)
	}
}

func TestListarPaginaDelMasRecienteAlMasAntiguo(t *testing.T) {
	db := abrirPrueba(t)
	enlaces := NuevoEnlaces(db)
	ctx := context.Background()
	// Fechas futuras: quedan primeros sin importar qué más haya en la base.
	base := time.Date(2990, 1, 1, 0, 0, 0, 0, time.UTC)
	var codigos []string
	for i := range 3 {
		enlace := enlaceDePrueba(t, db)
		enlace.CreatedAt = base.Add(time.Duration(i) * time.Minute)
		if err := enlaces.Save(ctx, enlace); err != nil {
			t.Fatalf("error inesperado: %v", err)
		}
		codigos = append(codigos, enlace.Code)
	}

	primera, err := enlaces.Listar(ctx, 1, 2)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(primera.Enlaces) != 2 || primera.Enlaces[0].Code != codigos[2] || primera.Enlaces[1].Code != codigos[1] {
		t.Errorf("página 1 inesperada: %+v", primera.Enlaces)
	}
	if primera.Total < 3 {
		t.Errorf("total = %d, debe contar todos los enlaces", primera.Total)
	}

	segunda, err := enlaces.Listar(ctx, 2, 2)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(segunda.Enlaces) == 0 || segunda.Enlaces[0].Code != codigos[0] {
		t.Errorf("página 2 inesperada: %+v", segunda.Enlaces)
	}
}

func TestListarRechazaParametrosFueraDeRango(t *testing.T) {
	enlaces := NuevoEnlaces(abrirPrueba(t))

	for _, caso := range [][2]int{{0, 10}, {1, 0}, {1, 101}} {
		if _, err := enlaces.Listar(context.Background(), caso[0], caso[1]); !errors.Is(err, ErrDatoInvalido) {
			t.Errorf("página %d, tamaño %d: error = %v, se esperaba ErrDatoInvalido", caso[0], caso[1], err)
		}
	}
}

func TestSoloDiaUsaLaFechaEnUTC(t *testing.T) {
	// 20:00 del día 19 en Lima ya es el día 20 en UTC.
	lima := time.Date(2002, 5, 19, 20, 0, 0, 0, time.FixedZone("Lima", -5*3600))

	if dia := soloDia(lima); !dia.Equal(diaDePrueba) {
		t.Errorf("día = %v, se esperaba %v", dia, diaDePrueba)
	}
}
