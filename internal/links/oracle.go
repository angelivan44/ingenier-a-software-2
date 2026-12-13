package links

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	go_ora "github.com/sijms/go-ora/v2"
)

// formatoFecha es el formato de fecha que espera pkg_enlaces.importar_lote.
const formatoFecha = "2006-01-02T15:04:05.000000-07:00"

// OracleStore guarda los enlaces en Oracle Database. No contiene SQL de
// negocio: cada operación es una llamada a un procedimiento de pkg_enlaces.
type OracleStore struct {
	db *sql.DB
}

// Valores del pool cuando OracleConfig no los indica. Están pensados para un
// servidor con muchas peticiones simultáneas y cortas.
const (
	defaultMaxOpen     = 20
	defaultMaxIdle     = 5
	defaultMaxLifetime = 30 * time.Minute
	defaultMaxIdleTime = 5 * time.Minute
)

// OracleConfig reúne los datos de conexión y del pool. Solo DSN es
// obligatorio: los campos en cero toman el valor por defecto.
type OracleConfig struct {
	DSN string
	// MaxOpen es el máximo de conexiones abiertas a la vez.
	MaxOpen int
	// MaxIdle es cuántas conexiones sin uso se conservan listas.
	MaxIdle int
	// MaxLifetime es cuánto vive una conexión antes de renovarse.
	MaxLifetime time.Duration
	// MaxIdleTime es cuánto puede estar sin uso antes de cerrarse.
	MaxIdleTime time.Duration
}

// withDefaults completa los campos que llegaron en cero.
func (c OracleConfig) withDefaults() OracleConfig {
	if c.MaxOpen <= 0 {
		c.MaxOpen = defaultMaxOpen
	}
	if c.MaxIdle <= 0 {
		c.MaxIdle = defaultMaxIdle
	}
	if c.MaxLifetime <= 0 {
		c.MaxLifetime = defaultMaxLifetime
	}
	if c.MaxIdleTime <= 0 {
		c.MaxIdleTime = defaultMaxIdleTime
	}
	return c
}

// NewOracleStore se conecta a Oracle y configura el pool de conexiones.
func NewOracleStore(ctx context.Context, config OracleConfig) (*OracleStore, error) {
	if config.DSN == "" {
		return nil, errors.New("falta la conexión a Oracle (DSN)")
	}
	config = config.withDefaults()

	db, err := sql.Open("oracle", config.DSN)
	if err != nil {
		return nil, fmt.Errorf("abrir conexión a Oracle: %w", err)
	}
	db.SetMaxOpenConns(config.MaxOpen)
	db.SetMaxIdleConns(config.MaxIdle)
	db.SetConnMaxLifetime(config.MaxLifetime)
	db.SetConnMaxIdleTime(config.MaxIdleTime)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("conectar a Oracle: %w", err)
	}
	return &OracleStore{db: db}, nil
}

// Close libera las conexiones.
func (o *OracleStore) Close() {
	_ = o.db.Close()
}

// Save guarda el enlace o devuelve ErrCodeExists si el código ya existe.
func (o *OracleStore) Save(ctx context.Context, link Link) error {
	var id sql.NullInt64
	_, err := o.db.ExecContext(ctx, `BEGIN pkg_enlaces.crear(:1, :2, :3, :4, :5, :6); END;`,
		link.Code, link.URL, link.CreatedAt, oracleTime(link.ExpiresAt), oracleString(link.DeleteTokenHash),
		sql.Out{Dest: &id})
	return oracleError(err)
}

// SaveAll guarda varios enlaces en una sola llamada y devuelve cuántos guardó.
// Los que ya existen se saltan.
func (o *OracleStore) SaveAll(ctx context.Context, all []Link) (int, error) {
	type fila struct {
		Codigo    string  `json:"codigo"`
		URL       string  `json:"url"`
		CreadoEn  string  `json:"creado_en"`
		ExpiraEn  *string `json:"expira_en"`
		TokenHash *string `json:"token_hash"`
	}
	filas := make([]fila, 0, len(all))
	for _, link := range all {
		f := fila{Codigo: link.Code, URL: link.URL, CreadoEn: link.CreatedAt.UTC().Format(formatoFecha)}
		if !link.ExpiresAt.IsZero() {
			expira := link.ExpiresAt.UTC().Format(formatoFecha)
			f.ExpiraEn = &expira
		}
		if link.DeleteTokenHash != "" {
			f.TokenHash = &link.DeleteTokenHash
		}
		filas = append(filas, f)
	}
	lote, err := json.Marshal(filas)
	if err != nil {
		return 0, err
	}

	var loteID, insertados, rechazados sql.NullInt64
	_, err = o.db.ExecContext(ctx, `BEGIN pkg_enlaces.importar_lote(:1, :2, :3, :4); END;`,
		go_ora.Clob{String: string(lote), Valid: true},
		sql.Out{Dest: &loteID, In: true}, sql.Out{Dest: &insertados}, sql.Out{Dest: &rechazados})
	if err != nil {
		return 0, oracleError(err)
	}
	return int(insertados.Int64), nil
}

// Find devuelve el enlace o ErrNotFound si el código no existe.
func (o *OracleStore) Find(ctx context.Context, code string) (Link, error) {
	return o.callForLink(ctx, `BEGIN :1 := pkg_enlaces.buscar(:2); END;`,
		func(cursor *go_ora.RefCursor) []any { return []any{sql.Out{Dest: cursor}, code} })
}

// IncrementClicks suma un clic, lo anota en la bitácora de clics y devuelve
// el enlace actualizado. Todo ocurre dentro de pkg_enlaces.registrar_clic.
func (o *OracleStore) IncrementClicks(ctx context.Context, code string) (Link, error) {
	return o.callForLink(ctx, `BEGIN pkg_enlaces.registrar_clic(:1, :2, :3); END;`,
		func(cursor *go_ora.RefCursor) []any { return []any{code, time.Now().UTC(), sql.Out{Dest: cursor}} })
}

// Delete borra el enlace o devuelve ErrNotFound si el código no existe.
func (o *OracleStore) Delete(ctx context.Context, code string) error {
	_, err := o.db.ExecContext(ctx, `BEGIN pkg_enlaces.eliminar(:1); END;`, code)
	return oracleError(err)
}

// callForLink ejecuta un bloque que devuelve un cursor con un enlace y lo lee.
// La llamada y la lectura usan la misma conexión: el cursor vive en la sesión
// que lo abrió. Cursor y conexión se cierran siempre, también si hay error.
func (o *OracleStore) callForLink(ctx context.Context, block string, args func(*go_ora.RefCursor) []any) (Link, error) {
	conn, err := o.db.Conn(ctx)
	if err != nil {
		return Link{}, err
	}
	defer func() { _ = conn.Close() }()

	var cursor go_ora.RefCursor
	if _, err := conn.ExecContext(ctx, block, args(&cursor)...); err != nil {
		return Link{}, oracleError(err)
	}
	defer func() { _ = cursor.Close() }()

	rows, err := go_ora.WrapRefCursor(ctx, conn, &cursor)
	if err != nil {
		return Link{}, err
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Link{}, err
		}
		return Link{}, ErrNotFound
	}
	var link Link
	var expiresAt sql.NullTime
	var tokenHash sql.NullString
	if err := rows.Scan(&link.Code, &link.URL, &link.Clicks, &link.CreatedAt, &expiresAt, &tokenHash); err != nil {
		return Link{}, err
	}
	link.CreatedAt = link.CreatedAt.UTC()
	if expiresAt.Valid {
		link.ExpiresAt = expiresAt.Time.UTC()
	}
	// Oracle guarda la cadena vacía como NULL.
	link.DeleteTokenHash = tokenHash.String
	return link, nil
}

// oracleError convierte los códigos de pkg_errores en los errores del dominio.
func oracleError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case strings.Contains(err.Error(), "ORA-20001"):
		return ErrCodeExists
	case strings.Contains(err.Error(), "ORA-20002"):
		return ErrNotFound
	case strings.Contains(err.Error(), "ORA-20004"):
		return ErrExpired
	}
	return err
}

// oracleTime convierte la hora cero en NULL.
func oracleTime(t time.Time) sql.NullTime {
	return sql.NullTime{Time: t, Valid: !t.IsZero()}
}

// oracleString convierte la cadena vacía en NULL.
func oracleString(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}
