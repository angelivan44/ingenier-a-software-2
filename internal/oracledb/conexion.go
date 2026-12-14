// Package oracledb es la capa de acceso a datos sobre Oracle Database. Es el
// único paquete que conoce el driver y los nombres de los paquetes PL/SQL: el
// resto de la aplicación trabaja con links.Store y con los tipos de aquí.
package oracledb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	// Registra el driver "oracle" en database/sql.
	_ "github.com/sijms/go-ora/v2"
)

// Valores del pool cuando Config no los indica. Están pensados para un
// servidor con muchas peticiones simultáneas y cortas.
const (
	maxAbiertasPorDefecto  = 20
	maxInactivasPorDefecto = 5
	vidaMaximaPorDefecto   = 30 * time.Minute
	inactividadPorDefecto  = 5 * time.Minute
)

// ErrSinConexion indica que no se configuró la conexión a Oracle.
var ErrSinConexion = errors.New("falta la conexión a Oracle (ORACLE_DSN)")

// Config reúne los datos de conexión y del pool. Solo DSN es obligatorio: los
// campos en cero toman el valor por defecto.
type Config struct {
	// DSN tiene la forma oracle://usuario:clave@servidor:1521/servicio.
	DSN string
	// MaxAbiertas es el máximo de conexiones abiertas a la vez. Una petición
	// que no encuentra conexión libre espera en vez de abrir otra.
	MaxAbiertas int
	// MaxInactivas es cuántas conexiones sin uso se conservan listas.
	MaxInactivas int
	// VidaMaxima es cuánto vive una conexión antes de renovarse.
	VidaMaxima time.Duration
	// InactividadMaxima es cuánto puede estar sin uso antes de cerrarse.
	InactividadMaxima time.Duration
}

// ConfigDesdeEntorno arma la configuración con ORACLE_DSN y, si están
// definidas, ORACLE_POOL_MAX y ORACLE_POOL_INACTIVAS.
func ConfigDesdeEntorno(variable func(string) string) (Config, error) {
	config := Config{DSN: variable("ORACLE_DSN")}
	var err error
	if config.MaxAbiertas, err = enteroOpcional(variable, "ORACLE_POOL_MAX"); err != nil {
		return Config{}, err
	}
	if config.MaxInactivas, err = enteroOpcional(variable, "ORACLE_POOL_INACTIVAS"); err != nil {
		return Config{}, err
	}
	return config, nil
}

// enteroOpcional lee un entero positivo; una variable vacía vale cero.
func enteroOpcional(variable func(string) string, nombre string) (int, error) {
	texto := variable(nombre)
	if texto == "" {
		return 0, nil
	}
	valor, err := strconv.Atoi(texto)
	if err != nil || valor < 1 {
		return 0, fmt.Errorf("%s debe ser un entero mayor a cero y es %q", nombre, texto)
	}
	return valor, nil
}

// conDefectos completa los campos que llegaron en cero.
func (c Config) conDefectos() Config {
	if c.MaxAbiertas <= 0 {
		c.MaxAbiertas = maxAbiertasPorDefecto
	}
	if c.MaxInactivas <= 0 {
		c.MaxInactivas = maxInactivasPorDefecto
	}
	if c.MaxInactivas > c.MaxAbiertas {
		c.MaxInactivas = c.MaxAbiertas
	}
	if c.VidaMaxima <= 0 {
		c.VidaMaxima = vidaMaximaPorDefecto
	}
	if c.InactividadMaxima <= 0 {
		c.InactividadMaxima = inactividadPorDefecto
	}
	return c
}

// Abrir crea el pool de conexiones y comprueba que la base responde. Quien
// llama debe cerrarlo con Close al terminar.
func Abrir(ctx context.Context, config Config) (*sql.DB, error) {
	if config.DSN == "" {
		return nil, ErrSinConexion
	}
	config = config.conDefectos()

	db, err := sql.Open("oracle", config.DSN)
	if err != nil {
		return nil, fmt.Errorf("abrir conexión a Oracle: %w", err)
	}
	db.SetMaxOpenConns(config.MaxAbiertas)
	db.SetMaxIdleConns(config.MaxInactivas)
	db.SetConnMaxLifetime(config.VidaMaxima)
	db.SetConnMaxIdleTime(config.InactividadMaxima)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("conectar a Oracle: %w", err)
	}
	return db, nil
}
