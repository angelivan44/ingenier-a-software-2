package oracledb

import (
	"context"
	"database/sql"
	"time"

	go_ora "github.com/sijms/go-ora/v2"
)

// Mantenimiento ejecuta los procesos por lotes de pkg_mantenimiento. Esos
// procedimientos confirman y deshacen su propia transacción: aquí no se abre
// ninguna.
type Mantenimiento struct {
	db *sql.DB
}

// NuevoMantenimiento crea el repositorio sobre un pool abierto con Abrir.
func NuevoMantenimiento(db *sql.DB) *Mantenimiento {
	return &Mantenimiento{db: db}
}

// Purga indica qué enlaces vencidos borrar.
type Purga struct {
	// Ahora es el instante de referencia. Si es cero se usa la hora actual.
	Ahora time.Time
	// DiasRetencion es cuántos días se conserva un enlace después de vencer.
	DiasRetencion int
	// TamanoLote es cuántos enlaces se borran por transacción (1 a 10 000).
	TamanoLote int
}

// PurgarExpirados borra los enlaces que vencieron hace más de DiasRetencion
// días y devuelve cuántos borró.
func (m *Mantenimiento) PurgarExpirados(ctx context.Context, purga Purga) (int64, error) {
	if purga.Ahora.IsZero() {
		purga.Ahora = time.Now()
	}
	var eliminados sql.NullInt64
	_, err := m.db.ExecContext(ctx, `BEGIN pkg_mantenimiento.purgar_expirados(:1, :2, :3, :4); END;`,
		purga.Ahora.UTC(), purga.DiasRetencion, purga.TamanoLote, sql.Out{Dest: &eliminados})
	if err != nil {
		return 0, traducir(err)
	}
	return eliminados.Int64, nil
}

// Cierre es el resultado de consolidar los clics de un día.
type Cierre struct {
	// Enlaces es cuántos enlaces recibieron clics nuevos.
	Enlaces int64
	// Clics es cuántos clics se consolidaron en esta ejecución.
	Clics int64
}

// CierreDiario consolida los clics pendientes del día (UTC) en las
// estadísticas diarias. Se puede repetir: solo toma los clics nuevos. Si
// falla devuelve ErrProcesoFallido y no queda nada a medias.
func (m *Mantenimiento) CierreDiario(ctx context.Context, dia time.Time) (Cierre, error) {
	var enlaces, clics sql.NullInt64
	_, err := m.db.ExecContext(ctx, `BEGIN pkg_mantenimiento.cierre_diario(:1, :2, :3); END;`,
		soloDia(dia), sql.Out{Dest: &enlaces}, sql.Out{Dest: &clics})
	if err != nil {
		return Cierre{}, traducir(err)
	}
	return Cierre{Enlaces: enlaces.Int64, Clics: clics.Int64}, nil
}

// ClicsDelDia devuelve los clics del enlace en ese día (UTC), consolidados o
// no. Devuelve links.ErrNotFound si el código no existe.
func (m *Mantenimiento) ClicsDelDia(ctx context.Context, codigo string, dia time.Time) (int64, error) {
	var clics sql.NullInt64
	_, err := m.db.ExecContext(ctx, `BEGIN :1 := pkg_mantenimiento.clics_del_dia(:2, :3); END;`,
		sql.Out{Dest: &clics}, codigo, soloDia(dia))
	if err != nil {
		return 0, traducir(err)
	}
	return clics.Int64, nil
}

// Visitas son los clics consolidados de un enlace en un día.
type Visitas struct {
	Codigo string
	URL    string
	Clics  int64
}

// TopDelDia devuelve los enlaces con más clics consolidados en el día, de
// mayor a menor. El límite va de 1 a 100.
func (m *Mantenimiento) TopDelDia(ctx context.Context, dia time.Time, limite int) ([]Visitas, error) {
	var top []Visitas
	err := leerCursor(ctx, m.db, `BEGIN :1 := pkg_mantenimiento.top_del_dia(:2, :3); END;`,
		func(cursor *go_ora.RefCursor) []any { return []any{sql.Out{Dest: cursor}, soloDia(dia), limite} },
		func(filas *sql.Rows) error {
			var visitas Visitas
			err := filas.Scan(&visitas.Codigo, &visitas.URL, &visitas.Clics)
			top = append(top, visitas)
			return err
		})
	if err != nil {
		return nil, err
	}
	return top, nil
}

// soloDia devuelve la medianoche UTC del día, que es como Oracle recibe un DATE.
func soloDia(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
