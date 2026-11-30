package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/angelivan44/ingenier-a-software-2/internal/links"
)

// errorBody lee el mensaje de error de una respuesta JSON.
func errorBody(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("respuesta no es JSON: %v: %s", err, rec.Body)
	}
	return body["error"]
}

// Caracterización: fija el código y el mensaje de cada error de la API antes
// de reorganizar cómo se traducen los errores a respuestas HTTP.
func TestRespuestasDeErrorAlCrear(t *testing.T) {
	handler := newTestHandler()
	postLink(handler, `{"url":"https://example.com","alias":"ocupado"}`)

	casos := []struct {
		nombre  string
		handler http.Handler
		body    string
		codigo  int
		mensaje string
	}{
		{"URL inválida", handler, `{"url":"ftp://example.com"}`, http.StatusBadRequest,
			"la URL debe ser http o https, incluir un dominio y no llevar usuario ni contraseña"},
		{"alias inválido", handler, `{"url":"https://example.com","alias":"a"}`, http.StatusBadRequest,
			"el alias debe tener de 3 a 30 letras, números, guiones o guiones bajos y no ser una ruta reservada"},
		{"expiración fuera de rango", handler, `{"url":"https://example.com","expires_in_days":400}`, http.StatusBadRequest,
			"expires_in_days debe estar entre 1 y 365"},
		{"enlace al acortador", handler, `{"url":"https://corto.test/abc"}`, http.StatusBadRequest,
			"la URL no puede apuntar al propio acortador"},
		{"alias ocupado", handler, `{"url":"https://example.com","alias":"ocupado"}`, http.StatusConflict,
			"el alias ya está en uso"},
		{"falla interna", New(links.NewService(failingStore{})), `{"url":"https://example.com"}`, http.StatusInternalServerError,
			"no se pudo crear el enlace"},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			rec := postLink(c.handler, c.body)
			if rec.Code != c.codigo {
				t.Fatalf("código = %d, se esperaba %d", rec.Code, c.codigo)
			}
			if got := errorBody(t, rec); got != c.mensaje {
				t.Errorf("mensaje = %q, se esperaba %q", got, c.mensaje)
			}
		})
	}
}

func TestRespuestasDeErrorAlBuscarYEliminar(t *testing.T) {
	ahora := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	handler := New(links.NewServiceWithClock(links.NewMemoryStore(), func() time.Time { return ahora }))
	postLink(handler, `{"url":"https://example.com","alias":"vence","expires_in_days":1}`)
	ahora = ahora.AddDate(0, 0, 2)
	caido := New(links.NewService(failingStore{}))

	casos := []struct {
		nombre  string
		rec     *httptest.ResponseRecorder
		codigo  int
		mensaje string
	}{
		{"redirección inexistente", get(handler, "/noexiste"), http.StatusNotFound, "enlace no encontrado"},
		{"redirección vencida", get(handler, "/vence"), http.StatusGone, "el enlace expiró"},
		{"consulta con falla interna", get(caido, "/api/links/abc1234"), http.StatusInternalServerError, "no se pudo obtener el enlace"},
		{"eliminar sin token", deleteLink(handler, "vence", ""), http.StatusUnauthorized, "falta el token para eliminar el enlace"},
		{"eliminar con otro token", deleteLink(handler, "vence", "Bearer otro"), http.StatusForbidden, "el token no permite eliminar este enlace"},
		{"eliminar inexistente", deleteLink(handler, "noexiste", "Bearer otro"), http.StatusNotFound, "enlace no encontrado"},
		{"eliminar con falla interna", deleteLink(caido, "abc1234", "Bearer otro"), http.StatusInternalServerError, "no se pudo obtener el enlace"},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			if c.rec.Code != c.codigo {
				t.Fatalf("código = %d, se esperaba %d", c.rec.Code, c.codigo)
			}
			if got := errorBody(t, c.rec); got != c.mensaje {
				t.Errorf("mensaje = %q, se esperaba %q", got, c.mensaje)
			}
		})
	}
}
