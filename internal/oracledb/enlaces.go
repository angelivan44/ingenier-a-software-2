package oracledb

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	go_ora "github.com/sijms/go-ora/v2"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
)

// formatoFecha es el formato de fecha que espera pkg_enlaces.importar_lote.
const formatoFecha = "2006-01-02T15:04:05.000000-07:00"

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

// GuardarVarios guarda varios enlaces en una sola llamada y devuelve cuántos
// guardó. Los que ya existen se saltan.
func (e *Enlaces) GuardarVarios(ctx context.Context, enlaces []links.Link) (int, error) {
	type fila struct {
		Codigo    string  `json:"codigo"`
		URL       string  `json:"url"`
		CreadoEn  string  `json:"creado_en"`
		ExpiraEn  *string `json:"expira_en"`
		TokenHash *string `json:"token_hash"`
	}
	filas := make([]fila, 0, len(enlaces))
	for _, enlace := range enlaces {
		f := fila{Codigo: enlace.Code, URL: enlace.URL, CreadoEn: enlace.CreatedAt.UTC().Format(formatoFecha)}
		if !enlace.ExpiresAt.IsZero() {
			expira := enlace.ExpiresAt.UTC().Format(formatoFecha)
			f.ExpiraEn = &expira
		}
		if enlace.DeleteTokenHash != "" {
			f.TokenHash = &enlace.DeleteTokenHash
		}
		filas = append(filas, f)
	}
	lote, err := json.Marshal(filas)
	if err != nil {
		return 0, err
	}

	var loteID, insertados, rechazados sql.NullInt64
	_, err = e.db.ExecContext(ctx, `BEGIN pkg_enlaces.importar_lote(:1, :2, :3, :4); END;`,
		go_ora.Clob{String: string(lote), Valid: true},
		sql.Out{Dest: &loteID, In: true}, sql.Out{Dest: &insertados}, sql.Out{Dest: &rechazados})
	if err != nil {
		return 0, traducir(err)
	}
	return int(insertados.Int64), nil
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
		func(cursor *go_ora.RefCursor) []any { return []any{codigo, time.Now().UTC(), sql.Out{Dest: cursor}} })
}

// Delete borra el enlace o devuelve links.ErrNotFound si el código no existe.
func (e *Enlaces) Delete(ctx context.Context, codigo string) error {
	_, err := e.db.ExecContext(ctx, `BEGIN pkg_enlaces.eliminar(:1); END;`, codigo)
	return traducir(err)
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
