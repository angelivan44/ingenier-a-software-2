package oracledb

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/sijms/go-ora/v2/network"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
)

func entorno(valores map[string]string) func(string) string {
	return func(nombre string) string { return valores[nombre] }
}

func TestConfigCompletaLosValoresPorDefecto(t *testing.T) {
	config := Config{DSN: "oracle://x", MaxAbiertas: 50}.conDefectos()

	if config.MaxAbiertas != 50 {
		t.Errorf("MaxAbiertas = %d, se debe respetar el valor indicado", config.MaxAbiertas)
	}
	if config.MaxInactivas != maxInactivasPorDefecto || config.VidaMaxima != vidaMaximaPorDefecto ||
		config.InactividadMaxima != inactividadPorDefecto {
		t.Errorf("valores por defecto incompletos: %+v", config)
	}
}

func TestConfigNoConservaMasInactivasQueAbiertas(t *testing.T) {
	config := Config{MaxAbiertas: 2}.conDefectos()

	if config.MaxInactivas != 2 {
		t.Errorf("MaxInactivas = %d, no puede superar a MaxAbiertas (2)", config.MaxInactivas)
	}
}

func TestConfigDesdeEntorno(t *testing.T) {
	config, err := ConfigDesdeEntorno(entorno(map[string]string{
		"ORACLE_DSN": "oracle://u:c@db:1521/FREEPDB1", "ORACLE_POOL_MAX": "40", "ORACLE_POOL_INACTIVAS": "8",
	}))
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if config.DSN != "oracle://u:c@db:1521/FREEPDB1" || config.MaxAbiertas != 40 || config.MaxInactivas != 8 {
		t.Errorf("configuración inesperada: %+v", config)
	}
}

func TestConfigDesdeEntornoRechazaValoresInvalidos(t *testing.T) {
	for _, valor := range []string{"cero", "0", "-3", "1.5"} {
		t.Run(valor, func(t *testing.T) {
			if _, err := ConfigDesdeEntorno(entorno(map[string]string{"ORACLE_POOL_MAX": valor})); err == nil {
				t.Error("se esperaba un error")
			}
			if _, err := ConfigDesdeEntorno(entorno(map[string]string{"ORACLE_POOL_INACTIVAS": valor})); err == nil {
				t.Error("se esperaba un error")
			}
		})
	}
}

func TestAbrirExigeLaConexion(t *testing.T) {
	if _, err := Abrir(context.Background(), Config{}); !errors.Is(err, ErrSinConexion) {
		t.Fatalf("error = %v, se esperaba ErrSinConexion", err)
	}
}

func TestAbrirFallaSiLaBaseNoResponde(t *testing.T) {
	// Puerto 1 de localhost: nadie escucha ahí.
	if _, err := Abrir(context.Background(), Config{DSN: "oracle://u:c@127.0.0.1:1/NOEXISTE"}); err == nil {
		t.Fatal("se esperaba un error de conexión")
	}
}

func TestTraducirConvierteLosCodigosDeNegocio(t *testing.T) {
	casos := map[int]error{
		20001: links.ErrCodeExists,
		20002: links.ErrNotFound,
		20003: ErrDatoInvalido,
		20004: links.ErrExpired,
		20005: ErrLoteInvalido,
		20006: ErrProcesoFallido,
	}
	for codigo, esperado := range casos {
		t.Run(fmt.Sprint(codigo), func(t *testing.T) {
			original := &network.OracleError{ErrCode: codigo, ErrMsg: fmt.Sprintf("ORA-%d: detalle", codigo)}

			// También debe reconocerlo si otra capa lo envolvió.
			traducido := traducir(fmt.Errorf("ejecutar: %w", original))

			if !errors.Is(traducido, esperado) {
				t.Errorf("error = %v, se esperaba %v", traducido, esperado)
			}
		})
	}
}

func TestTraducirDejaPasarLosDemasErrores(t *testing.T) {
	if traducir(nil) != nil {
		t.Error("nil debe seguir siendo nil")
	}
	otro := errors.New("sin conexión")
	if traducir(otro) != otro {
		t.Error("un error que no es de Oracle debe devolverse igual")
	}
	// ORA-00942 (tabla inexistente) no es un error de negocio.
	tecnico := &network.OracleError{ErrCode: 942, ErrMsg: "ORA-00942"}
	if traducir(tecnico) != error(tecnico) {
		t.Error("un error de Oracle fuera del catálogo debe devolverse igual")
	}
}

func TestTraducirDejaSoloElMensajeDeNegocio(t *testing.T) {
	original := &network.OracleError{ErrCode: 20003, ErrMsg: "ORA-20003: el tamaño de página debe estar entre 1 y 100\n" +
		"ORA-06512: at \"ACORTADOR.PKG_ERRORES\", line 5\nORA-06512: at line 1\n"}

	mensaje := traducir(original).Error()

	esperado := "la base de datos rechazó un dato: ORA-20003: el tamaño de página debe estar entre 1 y 100"
	if mensaje != esperado {
		t.Errorf("mensaje = %q, se esperaba %q", mensaje, esperado)
	}
}
