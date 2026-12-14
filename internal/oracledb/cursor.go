package oracledb

import (
	"context"
	"database/sql"

	go_ora "github.com/sijms/go-ora/v2"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
)

// leerCursor ejecuta un bloque PL/SQL que devuelve un SYS_REFCURSOR y pasa
// sus filas a leer.
//
// La llamada y la lectura usan una misma conexión reservada: el cursor vive
// en la sesión que lo abrió, y el pool podría entregar otra a la segunda
// llamada. Filas, cursor y conexión se cierran siempre, en ese orden, también
// cuando hay un error: un cursor sin cerrar cuenta contra OPEN_CURSORS.
func leerCursor(ctx context.Context, db *sql.DB, bloque string, argumentos func(*go_ora.RefCursor) []any, leer func(*sql.Rows) error) error {
	conexion, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conexion.Close() }()

	var cursor go_ora.RefCursor
	if _, err := conexion.ExecContext(ctx, bloque, argumentos(&cursor)...); err != nil {
		return traducir(err)
	}
	defer func() { _ = cursor.Close() }()

	filas, err := go_ora.WrapRefCursor(ctx, conexion, &cursor)
	if err != nil {
		return err
	}
	defer func() { _ = filas.Close() }()

	for filas.Next() {
		if err := leer(filas); err != nil {
			return err
		}
	}
	return filas.Err()
}

// leerEnlace convierte la fila actual del cursor en un enlace. Las columnas
// son las de pkg_enlaces.buscar: codigo, url, clics, creado_en, expira_en y
// token_hash.
func leerEnlace(filas *sql.Rows) (links.Link, error) {
	var enlace links.Link
	var expira sql.NullTime
	var hash sql.NullString
	if err := filas.Scan(&enlace.Code, &enlace.URL, &enlace.Clicks, &enlace.CreatedAt, &expira, &hash); err != nil {
		return links.Link{}, err
	}
	enlace.CreatedAt = enlace.CreatedAt.UTC()
	if expira.Valid {
		enlace.ExpiresAt = expira.Time.UTC()
	}
	// Oracle guarda la cadena vacía como NULL.
	enlace.DeleteTokenHash = hash.String
	return enlace, nil
}
