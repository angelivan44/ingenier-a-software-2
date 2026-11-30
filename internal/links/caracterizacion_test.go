package links

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// Caracterización: los mensajes que ve el usuario deben seguir indicando los
// mismos límites que aplica el código.
func TestMensajesDeErrorIndicanLosLimites(t *testing.T) {
	casos := map[error]string{
		ErrInvalidExpiration: "expires_in_days debe estar entre 1 y 365",
		ErrInvalidAlias:      "el alias debe tener de 3 a 30 letras, números, guiones o guiones bajos y no ser una ruta reservada",
	}
	for err, esperado := range casos {
		if err.Error() != esperado {
			t.Errorf("mensaje = %q, se esperaba %q", err.Error(), esperado)
		}
	}
}

// Caracterización del orden de validación de Create: la URL, después el
// dominio propio, después la expiración y por último el alias.
func TestCreateOrdenDeValidacion(t *testing.T) {
	service := NewService(NewMemoryStore())
	casos := []struct {
		nombre   string
		input    NewLink
		esperado error
	}{
		{"URL antes que todo", NewLink{URL: "nada", Alias: "a", ExpiresInDays: -1, ServiceHost: "corto.test"}, ErrInvalidURL},
		{"dominio propio antes que expiración", NewLink{URL: "https://corto.test/x", ExpiresInDays: -1, ServiceHost: "corto.test"}, ErrSelfLink},
		{"expiración antes que alias", NewLink{URL: "https://example.com", Alias: "a", ExpiresInDays: 400}, ErrInvalidExpiration},
		{"alias al final", NewLink{URL: "https://example.com", Alias: "a"}, ErrInvalidAlias},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			if _, err := service.Create(context.Background(), c.input); !errors.Is(err, c.esperado) {
				t.Fatalf("error = %v, se esperaba %v", err, c.esperado)
			}
		})
	}
}

// El enlace creado con código aleatorio y con alias se arma igual: mismo
// largo de token, hora truncada a microsegundos y expiración opcional.
func TestCreateArmaElEnlaceIgualConYSinAlias(t *testing.T) {
	ahora := time.Date(2026, 11, 15, 12, 0, 0, 123456789, time.UTC)
	service := NewServiceWithClock(NewMemoryStore(), func() time.Time { return ahora })

	for _, alias := range []string{"", "mi-alias"} {
		link, err := service.Create(context.Background(), NewLink{URL: " https://example.com ", Alias: alias, ExpiresInDays: 3})
		if err != nil {
			t.Fatalf("alias %q: error inesperado: %v", alias, err)
		}
		if link.URL != "https://example.com" {
			t.Errorf("alias %q: URL = %q, se esperaba sin espacios", alias, link.URL)
		}
		if len(link.DeleteToken) != tokenLength || link.DeleteTokenHash != hashToken(link.DeleteToken) {
			t.Errorf("alias %q: token mal armado", alias)
		}
		creado := ahora.Truncate(time.Microsecond)
		if !link.CreatedAt.Equal(creado) || !link.ExpiresAt.Equal(creado.AddDate(0, 0, 3)) {
			t.Errorf("alias %q: fechas = %v / %v", alias, link.CreatedAt, link.ExpiresAt)
		}
		if alias != "" && link.Code != alias {
			t.Errorf("código = %q, se esperaba el alias", link.Code)
		}
	}
}

// Guarda un enlace con todos sus campos llenos y comprueba que se lee igual.
// Fija las columnas del INSERT antes de reorganizar las consultas.
func TestPostgresConservaTodosLosCampos(t *testing.T) {
	store := newTestPostgres(t)

	code, err := generateCode()
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	creado := time.Date(2026, 11, 20, 8, 30, 0, 0, time.UTC)
	link := Link{
		Code:            code,
		URL:             "https://example.com/" + strings.Repeat("x", 10),
		Clicks:          5,
		CreatedAt:       creado,
		ExpiresAt:       creado.AddDate(0, 0, 10),
		DeleteTokenHash: hashToken("token"),
	}
	if err := store.Save(context.Background(), link); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Delete(context.Background(), code); err != nil {
			t.Errorf("no se pudo limpiar: %v", err)
		}
	})

	found, err := store.Find(context.Background(), code)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if found != link {
		t.Errorf("enlace = %+v, se esperaba %+v", found, link)
	}
}
