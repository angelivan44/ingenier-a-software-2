package links

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeStore simula colisiones: falla las primeras veces que se guarda.
type fakeStore struct {
	failures int
	err      error
	calls    int
}

func (f *fakeStore) Save(context.Context, Link) error {
	f.calls++
	if f.calls <= f.failures {
		return f.err
	}
	return nil
}

func (f *fakeStore) Find(context.Context, string) (Link, error) {
	return Link{}, f.err
}

func (f *fakeStore) IncrementClicks(context.Context, string) (Link, error) {
	return Link{}, f.err
}

func (f *fakeStore) Delete(context.Context, string) error {
	return f.err
}

func TestVisitSumaUnClic(t *testing.T) {
	service := NewService(NewMemoryStore())
	creado, err := service.Create(context.Background(), NewLink{URL: "https://example.com"})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	for clics := int64(1); clics <= 2; clics++ {
		visitado, err := service.Visit(context.Background(), creado.Code)
		if err != nil {
			t.Fatalf("error inesperado: %v", err)
		}
		if visitado.Clicks != clics {
			t.Errorf("clics = %d, se esperaban %d", visitado.Clicks, clics)
		}
	}
}

func TestVisitNoPierdeClicsSimultaneos(t *testing.T) {
	const visitas = 100
	service := NewService(NewMemoryStore())
	creado, err := service.Create(context.Background(), NewLink{URL: "https://example.com"})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	var wg sync.WaitGroup
	for range visitas {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := service.Visit(context.Background(), creado.Code); err != nil {
				t.Errorf("error inesperado: %v", err)
			}
		}()
	}
	wg.Wait()

	final, err := service.Resolve(context.Background(), creado.Code)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if final.Clicks != visitas {
		t.Errorf("clics = %d, se esperaban %d", final.Clicks, visitas)
	}
}

func TestVisitFallaSiElCodigoNoExiste(t *testing.T) {
	_, err := NewService(NewMemoryStore()).Visit(context.Background(), "noexiste")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, se esperaba ErrNotFound", err)
	}
}

func TestVisitConservaErroresDelAlmacenamiento(t *testing.T) {
	errBase := errors.New("base de datos caída")

	_, err := NewService(&fakeStore{err: errBase}).Visit(context.Background(), "abc1234")
	if !errors.Is(err, errBase) {
		t.Fatalf("error = %v, se esperaba el error original", err)
	}
}

func TestResolveDevuelveElEnlaceCreado(t *testing.T) {
	service := NewService(NewMemoryStore())
	creado, err := service.Create(context.Background(), NewLink{URL: "https://example.com"})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	encontrado, err := service.Resolve(context.Background(), creado.Code)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if encontrado.URL != "https://example.com" {
		t.Errorf("URL = %q", encontrado.URL)
	}
}

func TestResolveFallaSiElCodigoNoExiste(t *testing.T) {
	_, err := NewService(NewMemoryStore()).Resolve(context.Background(), "noexiste")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, se esperaba ErrNotFound", err)
	}
}

func TestResolveConservaErroresDelAlmacenamiento(t *testing.T) {
	errBase := errors.New("base de datos caída")

	_, err := NewService(&fakeStore{err: errBase}).Resolve(context.Background(), "abc1234")
	if !errors.Is(err, errBase) {
		t.Fatalf("error = %v, se esperaba el error original", err)
	}
}

func TestCreateGuardaEnlaceConCodigoValido(t *testing.T) {
	service := NewService(NewMemoryStore())

	link, err := service.Create(context.Background(), NewLink{URL: "  https://example.com/ruta?a=1  "})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if link.URL != "https://example.com/ruta?a=1" {
		t.Errorf("URL = %q, se esperaba sin espacios", link.URL)
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9]{7}$`).MatchString(link.Code) {
		t.Errorf("código con formato inválido: %q", link.Code)
	}
	if link.CreatedAt.IsZero() {
		t.Error("CreatedAt no debería estar vacío")
	}
}

func TestCreateRechazaURLInvalida(t *testing.T) {
	casos := map[string]string{
		"vacía":        "",
		"sin esquema":  "example.com",
		"esquema ftp":  "ftp://example.com",
		"javascript":   "javascript:alert(1)",
		"sin dominio":  "https://",
		"solo puerto":  "http://:8080",
		"solo espacio": "   ",
		// Defecto: las credenciales quedarían visibles en la consulta pública.
		"con usuario y contraseña": "https://usuario:clave@example.com",
		"con usuario":              "https://usuario@example.com",
	}

	for nombre, url := range casos {
		t.Run(nombre, func(t *testing.T) {
			service := NewService(NewMemoryStore())
			if _, err := service.Create(context.Background(), NewLink{URL: url}); !errors.Is(err, ErrInvalidURL) {
				t.Fatalf("error = %v, se esperaba ErrInvalidURL", err)
			}
		})
	}
}

func TestCreateReintentaSiElCodigoExiste(t *testing.T) {
	store := &fakeStore{failures: 2, err: ErrCodeExists}

	if _, err := NewService(store).Create(context.Background(), NewLink{URL: "https://example.com"}); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if store.calls != 3 {
		t.Errorf("intentos = %d, se esperaban 3", store.calls)
	}
}

func TestCreateFallaAlAgotarIntentos(t *testing.T) {
	store := &fakeStore{failures: maxAttempts, err: ErrCodeExists}

	_, err := NewService(store).Create(context.Background(), NewLink{URL: "https://example.com"})
	if !errors.Is(err, ErrCodeExists) {
		t.Fatalf("error = %v, se esperaba ErrCodeExists", err)
	}
	if store.calls != maxAttempts {
		t.Errorf("intentos = %d, se esperaban %d", store.calls, maxAttempts)
	}
}

func TestCreateNoReintentaOtrosErrores(t *testing.T) {
	errBase := errors.New("base de datos caída")
	store := &fakeStore{failures: 1, err: errBase}

	_, err := NewService(store).Create(context.Background(), NewLink{URL: "https://example.com"})
	if !errors.Is(err, errBase) {
		t.Fatalf("error = %v, se esperaba el error original", err)
	}
	if store.calls != 1 {
		t.Errorf("intentos = %d, se esperaba 1", store.calls)
	}
}

func TestMemoryStoreRechazaCodigoDuplicado(t *testing.T) {
	store := NewMemoryStore()
	link := Link{Code: "abc1234", URL: "https://example.com"}

	if err := store.Save(context.Background(), link); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if err := store.Save(context.Background(), link); !errors.Is(err, ErrCodeExists) {
		t.Fatalf("error = %v, se esperaba ErrCodeExists", err)
	}
}

func TestCreateUsaElAliasPedido(t *testing.T) {
	service := NewService(NewMemoryStore())

	link, err := service.Create(context.Background(), NewLink{URL: "https://example.com", Alias: "mi-promo_2026"})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if link.Code != "mi-promo_2026" {
		t.Errorf("código = %q, se esperaba el alias", link.Code)
	}

	encontrado, err := service.Resolve(context.Background(), "mi-promo_2026")
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if encontrado.URL != "https://example.com" {
		t.Errorf("URL = %q", encontrado.URL)
	}
}

// Valores límite del largo del alias: el mínimo es 3 y el máximo 30.
func TestCreateAliasLimitesDeLargo(t *testing.T) {
	casos := []struct {
		nombre string
		alias  string
		valido bool
	}{
		{"2 caracteres", "ab", false},
		{"3 caracteres", "abc", true},
		{"30 caracteres", strings.Repeat("a", 30), true},
		{"31 caracteres", strings.Repeat("a", 31), false},
	}

	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			_, err := NewService(NewMemoryStore()).Create(context.Background(), NewLink{URL: "https://example.com", Alias: c.alias})
			if c.valido && err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			if !c.valido && !errors.Is(err, ErrInvalidAlias) {
				t.Fatalf("error = %v, se esperaba ErrInvalidAlias", err)
			}
		})
	}
}

func TestCreateRechazaAliasInvalido(t *testing.T) {
	casos := map[string]string{
		"con espacio":        "mi promo",
		"con barra":          "mi/promo",
		"con tilde":          "promoción",
		"con punto":          "mi.promo",
		"ruta api":           "api",
		"ruta health":        "health",
		"ruta en mayúsculas": "HEALTH",
	}

	for nombre, alias := range casos {
		t.Run(nombre, func(t *testing.T) {
			_, err := NewService(NewMemoryStore()).Create(context.Background(), NewLink{URL: "https://example.com", Alias: alias})
			if !errors.Is(err, ErrInvalidAlias) {
				t.Fatalf("error = %v, se esperaba ErrInvalidAlias", err)
			}
		})
	}
}

func TestCreateValidaLaURLAntesQueElAlias(t *testing.T) {
	_, err := NewService(NewMemoryStore()).Create(context.Background(), NewLink{URL: "ftp://example.com", Alias: "x"})
	if !errors.Is(err, ErrInvalidURL) {
		t.Fatalf("error = %v, se esperaba ErrInvalidURL", err)
	}
}

func TestCreateRechazaAliasOcupadoSinReintentar(t *testing.T) {
	store := &fakeStore{failures: 1, err: ErrCodeExists}

	_, err := NewService(store).Create(context.Background(), NewLink{URL: "https://example.com", Alias: "ocupado"})
	if !errors.Is(err, ErrAliasTaken) {
		t.Fatalf("error = %v, se esperaba ErrAliasTaken", err)
	}
	if store.calls != 1 {
		t.Errorf("intentos = %d, se esperaba 1", store.calls)
	}
}

func TestCreateConAliasConservaErroresDelAlmacenamiento(t *testing.T) {
	errBase := errors.New("base de datos caída")
	store := &fakeStore{failures: 1, err: errBase}

	_, err := NewService(store).Create(context.Background(), NewLink{URL: "https://example.com", Alias: "promo"})
	if !errors.Is(err, errBase) {
		t.Fatalf("error = %v, se esperaba el error original", err)
	}
}

// createForDelete crea un enlace y devuelve su código y su token.
func createForDelete(t *testing.T, service *Service) Link {
	t.Helper()

	link, err := service.Create(context.Background(), NewLink{URL: "https://example.com"})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	return link
}

func TestCreateEntregaTokenYGuardaSoloElHash(t *testing.T) {
	store := NewMemoryStore()
	link := createForDelete(t, NewService(store))

	if len(link.DeleteToken) != tokenLength {
		t.Fatalf("token = %q, se esperaban %d caracteres", link.DeleteToken, tokenLength)
	}
	guardado, err := store.Find(context.Background(), link.Code)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if guardado.DeleteToken != "" {
		t.Error("el token en claro no debería guardarse")
	}
	if guardado.DeleteTokenHash != hashToken(link.DeleteToken) {
		t.Error("el hash guardado no corresponde al token entregado")
	}
}

func TestDeleteConTokenCorrecto(t *testing.T) {
	service := NewService(NewMemoryStore())
	link := createForDelete(t, service)

	if err := service.Delete(context.Background(), link.Code, link.DeleteToken); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if _, err := service.Resolve(context.Background(), link.Code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, el enlace sigue guardado", err)
	}
}

// Caja blanca: cubre cada condición que rechaza el token en Delete.
func TestDeleteRechazaTokenInvalido(t *testing.T) {
	service := NewService(NewMemoryStore())
	link := createForDelete(t, service)
	otro := createForDelete(t, service)

	casos := map[string]string{
		"vacío":            "",
		"incorrecto":       "no-es-el-token",
		"de otro enlace":   otro.DeleteToken,
		"el hash guardado": hashToken(link.DeleteToken),
	}
	for nombre, token := range casos {
		t.Run(nombre, func(t *testing.T) {
			if err := service.Delete(context.Background(), link.Code, token); !errors.Is(err, ErrForbidden) {
				t.Fatalf("error = %v, se esperaba ErrForbidden", err)
			}
		})
	}

	if _, err := service.Resolve(context.Background(), link.Code); err != nil {
		t.Fatalf("el enlace no debería eliminarse: %v", err)
	}
}

func TestDeleteRechazaEnlacesSinToken(t *testing.T) {
	// Un enlace creado antes de esta función tiene el hash vacío.
	store := NewMemoryStore()
	if err := store.Save(context.Background(), Link{Code: "antiguo", URL: "https://example.com"}); err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	err := NewService(store).Delete(context.Background(), "antiguo", "cualquiera")
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("error = %v, se esperaba ErrForbidden", err)
	}
}

func TestDeleteFallaSiElCodigoNoExiste(t *testing.T) {
	err := NewService(NewMemoryStore()).Delete(context.Background(), "noexiste", "token")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, se esperaba ErrNotFound", err)
	}
}

func TestDeleteConservaErroresDelAlmacenamiento(t *testing.T) {
	errBase := errors.New("base de datos caída")

	err := NewService(&fakeStore{err: errBase}).Delete(context.Background(), "abc1234", "token")
	if !errors.Is(err, errBase) {
		t.Fatalf("error = %v, se esperaba el error original", err)
	}
}

// clock es un reloj que la prueba puede adelantar.
type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func newClock() *clock {
	return &clock{now: time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)}
}

// Valores límite del plazo: 0 no vence, de 1 a 365 días es válido.
func TestCreateExpiracionLimites(t *testing.T) {
	casos := []struct {
		dias   int
		valido bool
	}{
		{-1, false},
		{0, true},
		{1, true},
		{365, true},
		{366, false},
	}

	for _, c := range casos {
		t.Run(strconv.Itoa(c.dias)+" días", func(t *testing.T) {
			reloj := newClock()
			service := NewServiceWithClock(NewMemoryStore(), reloj.Now)

			link, err := service.Create(context.Background(), NewLink{URL: "https://example.com", ExpiresInDays: c.dias})
			if !c.valido {
				if !errors.Is(err, ErrInvalidExpiration) {
					t.Fatalf("error = %v, se esperaba ErrInvalidExpiration", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			esperado := time.Time{}
			if c.dias > 0 {
				esperado = reloj.now.AddDate(0, 0, c.dias)
			}
			if !link.ExpiresAt.Equal(esperado) {
				t.Errorf("ExpiresAt = %v, se esperaba %v", link.ExpiresAt, esperado)
			}
		})
	}
}

// Caja blanca: Expired compara con !Before, así el enlace vence justo en
// ExpiresAt. Se prueba un instante antes, el instante exacto y uno después.
func TestLinkExpiredEnElLimite(t *testing.T) {
	vence := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	link := Link{ExpiresAt: vence}

	casos := []struct {
		nombre  string
		ahora   time.Time
		vencido bool
	}{
		{"un nanosegundo antes", vence.Add(-time.Nanosecond), false},
		{"en el instante exacto", vence, true},
		{"un nanosegundo después", vence.Add(time.Nanosecond), true},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			if got := link.Expired(c.ahora); got != c.vencido {
				t.Errorf("Expired = %v, se esperaba %v", got, c.vencido)
			}
		})
	}

	if (Link{}).Expired(vence.AddDate(100, 0, 0)) {
		t.Error("un enlace sin expiración nunca debería vencer")
	}
}

func TestVisitRechazaEnlaceVencidoSinContarClic(t *testing.T) {
	reloj := newClock()
	service := NewServiceWithClock(NewMemoryStore(), reloj.Now)
	link, err := service.Create(context.Background(), NewLink{URL: "https://example.com", ExpiresInDays: 1})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if _, err := service.Visit(context.Background(), link.Code); err != nil {
		t.Fatalf("antes de vencer: error inesperado: %v", err)
	}

	reloj.now = reloj.now.AddDate(0, 0, 1)
	if _, err := service.Visit(context.Background(), link.Code); !errors.Is(err, ErrExpired) {
		t.Fatalf("error = %v, se esperaba ErrExpired", err)
	}
	if _, err := service.Check(context.Background(), link.Code); !errors.Is(err, ErrExpired) {
		t.Fatalf("Check: error = %v, se esperaba ErrExpired", err)
	}

	// Resolve sigue devolviendo el enlace para consultar sus clics.
	final, err := service.Resolve(context.Background(), link.Code)
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if final.Clicks != 1 {
		t.Errorf("clics = %d, se esperaba 1: la visita vencida no debe contar", final.Clicks)
	}
}

func TestCreateConAliasYExpiracion(t *testing.T) {
	reloj := newClock()
	service := NewServiceWithClock(NewMemoryStore(), reloj.Now)

	link, err := service.Create(context.Background(), NewLink{URL: "https://example.com", Alias: "oferta", ExpiresInDays: 7})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if link.Code != "oferta" || !link.ExpiresAt.Equal(reloj.now.AddDate(0, 0, 7)) {
		t.Errorf("enlace inesperado: %+v", link)
	}
}

// Caja blanca: cubre las ramas de pointsTo (sin host, con puerto, mayúsculas
// y subdominio).
func TestCreateRechazaURLDelPropioAcortador(t *testing.T) {
	casos := []struct {
		nombre    string
		url, host string
		rechazada bool
	}{
		{"sin host conocido", "https://corto.pe/abc", "", false},
		{"mismo dominio", "https://corto.pe/abc", "corto.pe", true},
		{"host con puerto", "http://localhost:3000/abc", "localhost:3000", true},
		{"URL con otro puerto", "http://localhost:8080/abc", "localhost:3000", true},
		{"mayúsculas", "https://CORTO.pe/abc", "corto.pe", true},
		{"subdominio", "https://blog.corto.pe/abc", "corto.pe", false},
		{"otro dominio", "https://example.com", "corto.pe", false},
	}
	for _, c := range casos {
		t.Run(c.nombre, func(t *testing.T) {
			_, err := NewService(NewMemoryStore()).Create(context.Background(), NewLink{URL: c.url, ServiceHost: c.host})
			if c.rechazada && !errors.Is(err, ErrSelfLink) {
				t.Fatalf("error = %v, se esperaba ErrSelfLink", err)
			}
			if !c.rechazada && err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
		})
	}
}

func TestPrepareArmaElEnlaceSinGuardarlo(t *testing.T) {
	store := NewMemoryStore()
	ahora := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	service := NewServiceWithClock(store, func() time.Time { return ahora })

	link, err := service.Prepare(NewLink{URL: " https://example.com/campana ", Alias: "campana", ExpiresInDays: 7})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}

	if link.Code != "campana" || link.URL != "https://example.com/campana" || !link.CreatedAt.Equal(ahora) ||
		!link.ExpiresAt.Equal(ahora.AddDate(0, 0, 7)) || link.DeleteToken == "" {
		t.Errorf("enlace inesperado: %+v", link)
	}
	if _, err := store.Find(context.Background(), "campana"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Prepare no debe guardar el enlace: %v", err)
	}
}

func TestPrepareGeneraCodigoSiNoHayAlias(t *testing.T) {
	service := NewService(NewMemoryStore())

	link, err := service.Prepare(NewLink{URL: "https://example.com"})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if len(link.Code) != codeLength {
		t.Errorf("código = %q, se esperaban %d caracteres", link.Code, codeLength)
	}
}

func TestPrepareAplicaLasMismasReglasQueCreate(t *testing.T) {
	service := NewService(NewMemoryStore())
	casos := map[string]struct {
		input    NewLink
		esperado error
	}{
		"URL inválida":          {NewLink{URL: "ftp://example.com"}, ErrInvalidURL},
		"enlace al acortador":   {NewLink{URL: "https://corto.pe/x", ServiceHost: "corto.pe"}, ErrSelfLink},
		"expiración fuera":      {NewLink{URL: "https://example.com", ExpiresInDays: 366}, ErrInvalidExpiration},
		"alias reservado":       {NewLink{URL: "https://example.com", Alias: "api"}, ErrInvalidAlias},
		"alias demasiado corto": {NewLink{URL: "https://example.com", Alias: "ab"}, ErrInvalidAlias},
	}
	for nombre, caso := range casos {
		t.Run(nombre, func(t *testing.T) {
			if _, err := service.Prepare(caso.input); !errors.Is(err, caso.esperado) {
				t.Errorf("error = %v, se esperaba %v", err, caso.esperado)
			}
		})
	}
}
