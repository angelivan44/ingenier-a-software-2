# Deuda técnica y refactorizaciones (Consolidado 2)

Rama: `refactor/consolidado2`. Métricas medidas con `gocyclo` (sin archivos de prueba) y `go test -cover`.

## Problemas identificados

| # | Tipo | Ubicación | Prioridad | Estado |
|---|------|-----------|-----------|--------|
| P1 | Code smell: método largo con varias responsabilidades y lógica duplicada al guardar | `internal/links/links.go`, `Service.Create` y `createWithAlias` | Alta | Resuelto (Extract Method) |
| P2 | Code smell: condicionales repetidas para traducir errores a HTTP (shotgun surgery) | `internal/server/server.go`, `createLink`, `deleteLink`, `writeLookupError` | Alta | Resuelto (Consolidate Conditional Expression) |
| P3 | Code smell: condición compuesta difícil de leer | `internal/links/links.go`, `Service.Delete` | Media | Resuelto (Decompose Conditional) |
| P4 | Números mágicos y conocimiento duplicado (DRY) | `internal/links/links.go`, mensajes de `ErrInvalidAlias`, `ErrInvalidExpiration` y `aliasPattern` | Media | Resuelto (Replace Magic Number with Symbolic Constant) |
| P5 | Duplicación: lista de columnas repetida en el INSERT | `internal/links/postgres.go`, `PostgresStore.Save` | Media | Resuelto (Extract Constant) |
| P6 | Deuda técnica: migraciones de esquema dentro del código de arranque | `internal/links/postgres.go`, `NewPostgresStore` | Baja | Pendiente |

## Pendiente

- P6: cada arranque ejecuta `CREATE TABLE` y dos `ALTER TABLE`, y el error de cualquiera dice "crear tabla". Resolverlo bien requiere una herramienta de migraciones versionadas y cambiar el despliegue, fuera del alcance de esta entrega.
- `internal/server/index.html` repite los límites del alias (3 a 30) en el atributo `pattern`; la validación real está en el servidor.

## Métricas

| Métrica | Antes | Después |
|---------|-------|---------|
| Complejidad ciclomática de `Service.Create` | 11 | 3 |
| Complejidad ciclomática de `createLink` | 8 | 3 |
| Complejidad ciclomática de `Service.Delete` | 6 | 4 |
| Complejidad promedio (código de producción) | 2.79 | 2.50 |
| Pruebas que pasan | 119 | 142 |
| Cobertura total | 90.9 % | 91.1 % |
