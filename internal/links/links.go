// Package links contiene las reglas de negocio de los enlaces cortos.
package links

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	codeLength  = 7
	tokenLength = 32
	maxAttempts = 5
	alphabet    = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

	// Plazo en días que se puede pedir para que un enlace venza. Cero
	// significa que no vence.
	minExpirationDays = 1
	maxExpirationDays = 365

	// Largo permitido para un alias.
	minAliasLength = 3
	maxAliasLength = 30
)

var (
	// ErrInvalidURL indica que la URL recibida no se puede acortar.
	ErrInvalidURL = errors.New("la URL debe ser http o https, incluir un dominio y no llevar usuario ni contraseña")
	// ErrCodeExists indica que el código generado ya está en uso.
	ErrCodeExists = errors.New("el código ya existe")
	// ErrNotFound indica que no hay un enlace con ese código.
	ErrNotFound = errors.New("enlace no encontrado")
	// ErrSelfLink indica que la URL apunta al propio acortador.
	ErrSelfLink = errors.New("la URL no puede apuntar al propio acortador")
	// ErrInvalidAlias indica que el alias pedido no cumple el formato.
	ErrInvalidAlias = fmt.Errorf("el alias debe tener de %d a %d letras, números, guiones o guiones bajos y no ser una ruta reservada",
		minAliasLength, maxAliasLength)
	// ErrAliasTaken indica que otro enlace ya usa el alias pedido.
	ErrAliasTaken = errors.New("el alias ya está en uso")
	// ErrForbidden indica que el token no permite eliminar el enlace.
	ErrForbidden = errors.New("el token no permite eliminar este enlace")
	// ErrInvalidExpiration indica que el plazo de expiración está fuera de rango.
	ErrInvalidExpiration = fmt.Errorf("expires_in_days debe estar entre %d y %d", minExpirationDays, maxExpirationDays)
	// ErrExpired indica que el enlace ya venció.
	ErrExpired = errors.New("el enlace expiró")
)

// aliasPattern define los caracteres y el largo permitidos para un alias.
var aliasPattern = regexp.MustCompile(fmt.Sprintf(`^[a-zA-Z0-9_-]{%d,%d}$`, minAliasLength, maxAliasLength))

// reservedAliases son rutas del servidor: un alias con ese nombre nunca
// llegaría a redirigir.
var reservedAliases = map[string]bool{"api": true, "health": true}

// NewLink son los datos para crear un enlace. Alias es opcional: si está
// vacío se genera un código aleatorio.
type NewLink struct {
	URL   string
	Alias string
	// ExpiresInDays es opcional: 0 significa que el enlace no vence.
	ExpiresInDays int
	// ServiceHost es el dominio del acortador. Una URL hacia ese dominio
	// redirigiría a otro enlace corto, o a sí misma, y se rechaza.
	ServiceHost string
}

// Link es un enlace corto y la URL a la que apunta.
type Link struct {
	Code      string
	URL       string
	Clicks    int64
	CreatedAt time.Time
	// ExpiresAt es el momento en que el enlace deja de redirigir. Si es
	// cero, el enlace no vence.
	ExpiresAt time.Time
	// DeleteTokenHash es el hash del token para eliminar el enlace. Se guarda
	// el hash y no el token, así una filtración de la base no permite borrar.
	DeleteTokenHash string
	// DeleteToken solo se llena al crear el enlace, para entregarlo una vez.
	// No se guarda.
	DeleteToken string
}

// Store guarda los enlaces. Al ser una interfaz, el almacenamiento
// se puede cambiar sin tocar las reglas de negocio.
type Store interface {
	Save(ctx context.Context, link Link) error
	Find(ctx context.Context, code string) (Link, error)
	// IncrementClicks suma un clic y devuelve el enlace actualizado.
	// Es una sola operación para no perder clics simultáneos.
	IncrementClicks(ctx context.Context, code string) (Link, error)
	// Delete borra el enlace o devuelve ErrNotFound si no existe.
	Delete(ctx context.Context, code string) error
}

// Expired indica si el enlace ya venció en el momento indicado. Vence
// justo en ExpiresAt, no un instante después.
func (l Link) Expired(now time.Time) bool {
	return !l.ExpiresAt.IsZero() && !now.Before(l.ExpiresAt)
}

// Service aplica las reglas para crear enlaces.
type Service struct {
	store Store
	now   func() time.Time
}

// NewService crea un Service que usa el almacenamiento indicado.
func NewService(store Store) *Service {
	return NewServiceWithClock(store, time.Now)
}

// NewServiceWithClock permite fijar la hora actual, así las pruebas pueden
// comprobar la expiración sin esperar días.
func NewServiceWithClock(store Store, now func() time.Time) *Service {
	return &Service{store: store, now: now}
}

// Create valida los datos y guarda un enlace con el alias pedido o con un
// código nuevo.
func (s *Service) Create(ctx context.Context, input NewLink) (Link, error) {
	target, err := validateNewLink(input)
	if err != nil {
		return Link{}, err
	}
	if input.Alias != "" {
		return s.createWithAlias(ctx, target, input)
	}
	return s.createWithRandomCode(ctx, target, input.ExpiresInDays)
}

// Prepare valida los datos y arma el enlace sin guardarlo, con las mismas
// reglas que Create. Sirve para importar muchos enlaces de una vez: quien
// llama los junta y los guarda en un solo lote.
func (s *Service) Prepare(input NewLink) (Link, error) {
	target, err := validateNewLink(input)
	if err != nil {
		return Link{}, err
	}
	code := input.Alias
	if code != "" {
		if err := validateAlias(code); err != nil {
			return Link{}, err
		}
	} else if code, err = generateCode(); err != nil {
		return Link{}, fmt.Errorf("generar código: %w", err)
	}
	return s.newLink(code, target, input.ExpiresInDays)
}

// validateNewLink revisa la URL, que no apunte al acortador y el plazo de
// expiración. Devuelve la URL sin espacios.
func validateNewLink(input NewLink) (string, error) {
	target, err := validateURL(input.URL)
	if err != nil {
		return "", err
	}
	if pointsTo(target, input.ServiceHost) {
		return "", ErrSelfLink
	}
	if !validExpiration(input.ExpiresInDays) {
		return "", ErrInvalidExpiration
	}
	return target, nil
}

// validExpiration acepta cero, que significa sin vencimiento, o un plazo
// dentro del rango permitido.
func validExpiration(days int) bool {
	return days == 0 || (days >= minExpirationDays && days <= maxExpirationDays)
}

// createWithRandomCode guarda el enlace con un código aleatorio. Una colisión
// es muy improbable, pero se reintenta con otro código.
func (s *Service) createWithRandomCode(ctx context.Context, target string, expiresInDays int) (Link, error) {
	for range maxAttempts {
		code, err := generateCode()
		if err != nil {
			return Link{}, fmt.Errorf("generar código: %w", err)
		}
		link, err := s.saveNew(ctx, code, target, expiresInDays)
		if !errors.Is(err, ErrCodeExists) {
			return link, err
		}
	}
	return Link{}, fmt.Errorf("sin código libre tras %d intentos: %w", maxAttempts, ErrCodeExists)
}

// createWithAlias guarda el enlace con el código que eligió el usuario.
// No se reintenta: si el alias está ocupado, el usuario debe elegir otro.
func (s *Service) createWithAlias(ctx context.Context, target string, input NewLink) (Link, error) {
	if err := validateAlias(input.Alias); err != nil {
		return Link{}, err
	}
	link, err := s.saveNew(ctx, input.Alias, target, input.ExpiresInDays)
	if errors.Is(err, ErrCodeExists) {
		return Link{}, ErrAliasTaken
	}
	return link, err
}

// saveNew arma el enlace y lo guarda. Si el código ya existe devuelve el
// error tal cual, para que quien llama decida si reintenta.
func (s *Service) saveNew(ctx context.Context, code, target string, expiresInDays int) (Link, error) {
	link, err := s.newLink(code, target, expiresInDays)
	if err != nil {
		return Link{}, err
	}
	err = s.store.Save(ctx, link)
	if errors.Is(err, ErrCodeExists) {
		return Link{}, err
	}
	if err != nil {
		return Link{}, fmt.Errorf("guardar enlace: %w", err)
	}
	return link, nil
}

// newLink arma un enlace nuevo con su token para eliminarlo y, si se pidió,
// su fecha de expiración.
func (s *Service) newLink(code, target string, expiresInDays int) (Link, error) {
	token, err := randomString(tokenLength)
	if err != nil {
		return Link{}, fmt.Errorf("generar token: %w", err)
	}

	// Postgres guarda microsegundos: se trunca para que el enlace devuelto
	// coincida con el guardado.
	now := s.now().UTC().Truncate(time.Microsecond)
	link := Link{
		Code:            code,
		URL:             target,
		CreatedAt:       now,
		DeleteTokenHash: hashToken(token),
		DeleteToken:     token,
	}
	if expiresInDays > 0 {
		link.ExpiresAt = now.AddDate(0, 0, expiresInDays)
	}
	return link, nil
}

// Delete elimina el enlace si el token coincide con el que se entregó al
// crearlo.
func (s *Service) Delete(ctx context.Context, code, token string) error {
	link, err := s.store.Find(ctx, code)
	if err != nil {
		return fmt.Errorf("buscar enlace: %w", err)
	}

	if !link.acceptsDeleteToken(token) {
		return ErrForbidden
	}

	if err := s.store.Delete(ctx, code); err != nil {
		return fmt.Errorf("eliminar enlace: %w", err)
	}
	return nil
}

// acceptsDeleteToken indica si el token permite eliminar el enlace. Los
// enlaces creados antes de poder eliminarlos no tienen hash: nadie puede
// borrarlos. La comparación en tiempo constante evita deducir el hash
// midiendo cuánto tarda la respuesta.
func (l Link) acceptsDeleteToken(token string) bool {
	if token == "" || l.DeleteTokenHash == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(l.DeleteTokenHash)) == 1
}

// hashToken devuelve el SHA-256 del token en hexadecimal.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Resolve busca el enlace asociado a un código sin contar un clic.
func (s *Service) Resolve(ctx context.Context, code string) (Link, error) {
	link, err := s.store.Find(ctx, code)
	if err != nil {
		return Link{}, fmt.Errorf("buscar enlace: %w", err)
	}
	return link, nil
}

// Check busca el enlace para redirigir sin contar un clic. Devuelve
// ErrExpired si ya venció.
func (s *Service) Check(ctx context.Context, code string) (Link, error) {
	link, err := s.Resolve(ctx, code)
	if err != nil {
		return Link{}, err
	}
	if link.Expired(s.now()) {
		return Link{}, ErrExpired
	}
	return link, nil
}

// Visit registra un clic y devuelve el enlace visitado. Un enlace vencido
// devuelve ErrExpired y no suma el clic.
func (s *Service) Visit(ctx context.Context, code string) (Link, error) {
	if _, err := s.Check(ctx, code); err != nil {
		return Link{}, err
	}

	link, err := s.store.IncrementClicks(ctx, code)
	if err != nil {
		return Link{}, fmt.Errorf("registrar clic: %w", err)
	}
	return link, nil
}

// validateURL acepta solo URLs absolutas http o https con dominio y sin
// credenciales: la URL de destino es pública en la consulta del enlace.
func validateURL(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	parsed, err := url.ParseRequestURI(trimmed)
	if err != nil {
		return "", ErrInvalidURL
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", ErrInvalidURL
	}
	if parsed.Hostname() == "" || parsed.User != nil {
		return "", ErrInvalidURL
	}
	return trimmed, nil
}

// pointsTo indica si la URL ya validada apunta al dominio indicado. Compara
// solo el nombre, sin puerto ni mayúsculas: example.com:80 y EXAMPLE.com son
// el mismo sitio.
func pointsTo(target, host string) bool {
	if host == "" {
		return false
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return false
	}
	serviceName := host
	if name, _, err := net.SplitHostPort(host); err == nil {
		serviceName = name
	}
	return strings.EqualFold(parsed.Hostname(), serviceName)
}

// validateAlias acepta solo alias con el formato permitido y que no
// coincidan con una ruta del servidor.
func validateAlias(alias string) error {
	if !aliasPattern.MatchString(alias) || reservedAliases[strings.ToLower(alias)] {
		return ErrInvalidAlias
	}
	return nil
}

// generateCode crea un código aleatorio de letras y números.
func generateCode() (string, error) {
	return randomString(codeLength)
}

// randomString crea una cadena aleatoria de letras y números.
func randomString(length int) (string, error) {
	limit := big.NewInt(int64(len(alphabet)))
	out := make([]byte, length)
	for i := range out {
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", err
		}
		out[i] = alphabet[n.Int64()]
	}
	return string(out), nil
}
