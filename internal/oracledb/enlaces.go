package oracledb

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	go_ora "github.com/sijms/go-ora/v2"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
)

// formatoFecha es el formato de fecha que espera pkg_enlaces.importar_lote.
const formatoFecha = "2006-01-02T15:04:05.000000-07:00"

// tamanoTrozo es cuántos enlaces viajan en cada llamada a importar_lote.
// Acota el tamaño del CLOB y la memoria que usa el motor por llamada.
const tamanoTrozo = 5000

// Enlaces guarda los enlaces en Oracle llamando a pkg_enlaces. Cumple
// links.Store, así las reglas de negocio no saben qué base hay detrás.
type Enlaces struct {
	db *sql.DB
}

var _ links.Store = (*Enlaces)(nil)

// NuevoEnlaces crea el repositorio sobre un pool abierto con Abrir.
func NuevoEnlaces(db *sql.DB) *Enlaces {
	return &Enlaces{db: db}
}

// Save guarda el enlace o devuelve links.ErrCodeExists si el código ya existe.
func (e *Enlaces) Save(ctx context.Context, enlace links.Link) error {
	var id sql.NullInt64
	_, err := e.db.ExecContext(ctx, `BEGIN pkg_enlaces.crear(:1, :2, :3, :4, :5, :6); END;`,
		enlace.Code, enlace.URL, enlace.CreatedAt, fechaONull(enlace.ExpiresAt), textoONull(enlace.DeleteTokenHash),
		sql.Out{Dest: &id})
	return traducir(err)
}

// ResultadoLote resume una importación.
type ResultadoLote struct {
	// LoteID es el número que Oracle asignó al lote.
	LoteID int64
	// Insertados son los enlaces guardados.
	Insertados int
	// Rechazados son los que Oracle no aceptó: código ya existente o un dato
	// que no cumple las reglas del esquema. El motivo queda en la auditoría.
	Rechazados int
}

// Importar guarda el lote llamando a pkg_enlaces.importar_lote. Lo envía en
// trozos dentro de una sola transacción: si un trozo falla no queda nada del
// lote. Los enlaces rechazados no impiden guardar los demás.
func (e *Enlaces) Importar(ctx context.Context, lote *Lote) (ResultadoLote, error) {
	var resultado ResultadoLote
	trozos, err := lote.trozos(tamanoTrozo)
	if err != nil {
		return resultado, err
	}
	if len(trozos) == 0 {
		return resultado, fmt.Errorf("%w: está vacío", ErrLoteInvalido)
	}

	transaccion, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		return resultado, fmt.Errorf("iniciar transacción: %w", err)
	}
	// Rollback no hace nada si la transacción ya se confirmó.
	defer func() { _ = transaccion.Rollback() }()

	var loteID sql.NullInt64
	for _, trozo := range trozos {
		var insertados, rechazados sql.NullInt64
		_, err := transaccion.ExecContext(ctx, `BEGIN pkg_enlaces.importar_lote(:1, :2, :3, :4); END;`,
			go_ora.Clob{String: trozo, Valid: true},
			sql.Out{Dest: &loteID, In: true}, sql.Out{Dest: &insertados}, sql.Out{Dest: &rechazados})
		if err != nil {
			return ResultadoLote{}, traducir(err)
		}
		resultado.Insertados += int(insertados.Int64)
		resultado.Rechazados += int(rechazados.Int64)
	}
	if err := transaccion.Commit(); err != nil {
		return ResultadoLote{}, fmt.Errorf("confirmar el lote: %w", err)
	}
	resultado.LoteID = loteID.Int64
	return resultado, nil
}

// Find devuelve el enlace o links.ErrNotFound si el código no existe.
func (e *Enlaces) Find(ctx context.Context, codigo string) (links.Link, error) {
	return e.unEnlace(ctx, `BEGIN :1 := pkg_enlaces.buscar(:2); END;`,
		func(cursor *go_ora.RefCursor) []any { return []any{sql.Out{Dest: cursor}, codigo} })
}

// IncrementClicks suma un clic, lo anota para el cierre diario y devuelve el
// enlace actualizado. Todo ocurre dentro de pkg_enlaces.registrar_clic.
func (e *Enlaces) IncrementClicks(ctx context.Context, codigo string) (links.Link, error) {
	return e.unEnlace(ctx, `BEGIN pkg_enlaces.registrar_clic(:1, :2, :3); END;`,
		argumentosDeClic(codigo, time.Now()))
}

// argumentosDeClic arma los parámetros de registrar_clic: código, instante
// de la visita en UTC y el cursor de salida.
func argumentosDeClic(codigo string, cuando time.Time) func(*go_ora.RefCursor) []any {
	return func(cursor *go_ora.RefCursor) []any {
		return []any{codigo, cuando.UTC(), sql.Out{Dest: cursor}}
	}
}

// Delete borra el enlace o devuelve links.ErrNotFound si el código no existe.
func (e *Enlaces) Delete(ctx context.Context, codigo string) error {
	_, err := e.db.ExecContext(ctx, `BEGIN pkg_enlaces.eliminar(:1); END;`, codigo)
	return traducir(err)
}

// Pagina es una página del listado de enlaces.
type Pagina struct {
	Enlaces []links.Link
	// Total es la cantidad de enlaces en toda la base, no solo en la página.
	Total int64
}

// Listar devuelve una página de enlaces, del más reciente al más antiguo.
// La primera página es la 1. Devuelve ErrDatoInvalido si la página es menor
// a 1 o el tamaño no está entre 1 y 100.
func (e *Enlaces) Listar(ctx context.Context, pagina, tamano int) (Pagina, error) {
	var resultado Pagina
	err := leerCursor(ctx, e.db, `BEGIN :1 := pkg_enlaces.listar(:2, :3); END;`,
		func(cursor *go_ora.RefCursor) []any { return []any{sql.Out{Dest: cursor}, pagina, tamano} },
		func(filas *sql.Rows) error {
			enlace, err := leerEnlace(filas)
			resultado.Enlaces = append(resultado.Enlaces, enlace)
			return err
		})
	if err != nil {
		return Pagina{}, err
	}

	var total sql.NullInt64
	if _, err := e.db.ExecContext(ctx, `BEGIN :1 := pkg_enlaces.contar; END;`, sql.Out{Dest: &total}); err != nil {
		return Pagina{}, traducir(err)
	}
	resultado.Total = total.Int64
	return resultado, nil
}

// unEnlace ejecuta un bloque que devuelve un cursor de cero o una fila.
func (e *Enlaces) unEnlace(ctx context.Context, bloque string, argumentos func(*go_ora.RefCursor) []any) (links.Link, error) {
	var enlace links.Link
	encontrado := false
	err := leerCursor(ctx, e.db, bloque, argumentos, func(filas *sql.Rows) error {
		var err error
		enlace, err = leerEnlace(filas)
		encontrado = err == nil
		return err
	})
	if err != nil {
		return links.Link{}, err
	}
	if !encontrado {
		return links.Link{}, links.ErrNotFound
	}
	return enlace, nil
}

// fechaONull convierte la hora cero en NULL.
func fechaONull(t time.Time) sql.NullTime {
	return sql.NullTime{Time: t, Valid: !t.IsZero()}
}

// textoONull convierte la cadena vacía en NULL.
func textoONull(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}
