package links

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	// Registra el driver "oracle" en database/sql.
	_ "github.com/sijms/go-ora/v2"
)

// oracleColumns son las columnas de cada enlace, en el orden de scanOracle.
const oracleColumns = `codigo, url, clics, creado_en, expira_en, token_hash`

// OracleStore guarda los enlaces en Oracle Database.
type OracleStore struct {
	db *sql.DB
}

// NewOracleStore se conecta a Oracle y configura el pool de conexiones.
func NewOracleStore(ctx context.Context, dsn string, maxOpen, maxIdle int, maxLifetime, maxIdleTime time.Duration) (*OracleStore, error) {
	db, err := sql.Open("oracle", dsn)
	if err != nil {
		return nil, fmt.Errorf("abrir conexión a Oracle: %w", err)
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)
	db.SetConnMaxLifetime(maxLifetime)
	db.SetConnMaxIdleTime(maxIdleTime)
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
	var expiresAt sql.NullTime
	if !link.ExpiresAt.IsZero() {
		expiresAt = sql.NullTime{Time: link.ExpiresAt, Valid: true}
	}
	var tokenHash sql.NullString
	if link.DeleteTokenHash != "" {
		tokenHash = sql.NullString{String: link.DeleteTokenHash, Valid: true}
	}
	_, err := o.db.ExecContext(ctx,
		`INSERT INTO enlaces (codigo, url, clics, creado_en, expira_en, token_hash)
		 VALUES (:1, :2, :3, :4, :5, :6)`,
		link.Code, link.URL, link.Clicks, link.CreatedAt, expiresAt, tokenHash)
	if err != nil {
		// ORA-00001: se violó la restricción única del código.
		if strings.Contains(err.Error(), "ORA-00001") {
			return ErrCodeExists
		}
		return err
	}
	return nil
}

// SaveAll guarda varios enlaces, uno por uno, y devuelve cuántos guardó. Los
// que ya existen se saltan.
func (o *OracleStore) SaveAll(ctx context.Context, all []Link) (int, error) {
	saved := 0
	for _, link := range all {
		err := o.Save(ctx, link)
		if errors.Is(err, ErrCodeExists) {
			continue
		}
		if err != nil {
			return saved, err
		}
		saved++
	}
	return saved, nil
}

// Find devuelve el enlace o ErrNotFound si el código no existe.
func (o *OracleStore) Find(ctx context.Context, code string) (Link, error) {
	row := o.db.QueryRowContext(ctx,
		`SELECT `+oracleColumns+` FROM enlaces WHERE codigo = :1`, code)
	return scanOracle(row)
}

// IncrementClicks suma un clic, lo anota en la bitácora de clics y devuelve
// el enlace actualizado.
func (o *OracleStore) IncrementClicks(ctx context.Context, code string) (Link, error) {
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return Link{}, err
	}
	defer func() { _ = tx.Rollback() }()

	result, err := tx.ExecContext(ctx, `UPDATE enlaces SET clics = clics + 1 WHERE codigo = :1`, code)
	if err != nil {
		return Link{}, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return Link{}, ErrNotFound
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO clics (enlace_id, ocurrido_en)
		 SELECT id, :1 FROM enlaces WHERE codigo = :2`, time.Now().UTC(), code)
	if err != nil {
		return Link{}, err
	}
	link, err := scanOracle(tx.QueryRowContext(ctx,
		`SELECT `+oracleColumns+` FROM enlaces WHERE codigo = :1`, code))
	if err != nil {
		return Link{}, err
	}
	return link, tx.Commit()
}

// Delete borra el enlace o devuelve ErrNotFound si el código no existe.
func (o *OracleStore) Delete(ctx context.Context, code string) error {
	result, err := o.db.ExecContext(ctx, `DELETE FROM enlaces WHERE codigo = :1`, code)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	_, err = o.db.ExecContext(ctx,
		`INSERT INTO auditoria (operacion, codigo, filas) VALUES ('ELIMINAR', :1, 1)`, code)
	return err
}

func scanOracle(row *sql.Row) (Link, error) {
	var link Link
	var expiresAt sql.NullTime
	var tokenHash sql.NullString
	err := row.Scan(&link.Code, &link.URL, &link.Clicks, &link.CreatedAt, &expiresAt, &tokenHash)
	if errors.Is(err, sql.ErrNoRows) {
		return Link{}, ErrNotFound
	}
	if err != nil {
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
