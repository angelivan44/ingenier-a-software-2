package main

import (
	"context"
	"database/sql"
	"time"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
)

// Este archivo conserva, solo para medir, la forma en que la aplicación
// escribía en Oracle antes de usar procedimientos almacenados: SQL escrito en
// Go y un viaje a la base por cada sentencia. Es el mismo código que tenía
// OracleStore antes de la refactorización "Replace Inline SQL with Stored
// Procedure Call". No lo usa el servidor.

// guardarFilaPorFila inserta los enlaces de uno en uno, cada INSERT con su
// propio viaje de red y su propio COMMIT.
func guardarFilaPorFila(ctx context.Context, db *sql.DB, enlaces []links.Link) error {
	for _, enlace := range enlaces {
		_, err := db.ExecContext(ctx,
			`INSERT INTO enlaces (codigo, url, clics, creado_en, expira_en, token_hash)
			 VALUES (:1, :2, 0, :3, NULL, NULL)`,
			enlace.Code, enlace.URL, enlace.CreatedAt)
		if err != nil {
			return err
		}
	}
	return nil
}

// clicConSQLEmbebido registra una visita con tres sentencias dentro de una
// transacción abierta por la aplicación: cuatro viajes de red contando el COMMIT.
func clicConSQLEmbebido(ctx context.Context, db *sql.DB, codigo string) error {
	transaccion, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = transaccion.Rollback() }()

	if _, err := transaccion.ExecContext(ctx, `UPDATE enlaces SET clics = clics + 1 WHERE codigo = :1`, codigo); err != nil {
		return err
	}
	_, err = transaccion.ExecContext(ctx,
		`INSERT INTO clics (enlace_id, ocurrido_en) SELECT id, :1 FROM enlaces WHERE codigo = :2`,
		time.Now().UTC(), codigo)
	if err != nil {
		return err
	}
	var url string
	var clics int64
	err = transaccion.QueryRowContext(ctx, `SELECT url, clics FROM enlaces WHERE codigo = :1`, codigo).Scan(&url, &clics)
	if err != nil {
		return err
	}
	return transaccion.Commit()
}
