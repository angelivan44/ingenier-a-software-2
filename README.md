# Acortador de enlaces

Servicio web en Go para crear enlaces cortos, redirigir a la URL original y consultar cuántos clics recibió cada enlace. Guarda los datos en Oracle Database, en Postgres o en memoria.

Proyecto del curso Ingeniería de Software 2, Universidad Continental.

**Aplicación en producción:** https://acortador-enlaces-hazel.vercel.app

## Requisitos

- Go 1.25 o superior
- Docker, para levantar Oracle Database y el entorno completo
- Postgres, opcional

## Instalación

```bash
git clone https://github.com/angelivan44/ingenier-a-software-2.git
cd ingenier-a-software-2
```

## Ejecución

```bash
go run ./cmd/api
```

El servidor queda disponible en `http://localhost:3000`. Para comprobarlo:

```bash
curl http://localhost:3000/health
```

## Uso

La página principal permite crear enlaces, copiarlos y consultar sus clics desde el navegador. También se puede usar la API.

Crear un enlace corto:

```bash
curl -X POST http://localhost:3000/api/links \
  -H "Content-Type: application/json" \
  -d '{"url":"https://example.com/articulo"}'
```

Respuesta (`201 Created`):

```json
{"code":"aZ3kP9q","url":"https://example.com/articulo","short_url":"http://localhost:3000/aZ3kP9q","clicks":0,"created_at":"2026-11-01T19:00:00Z","delete_token":"Xq8...k2"}
```

`delete_token` solo se entrega en esta respuesta: guárdalo si quieres eliminar el enlace después.

Si la URL no es `http` o `https`, no incluye dominio o lleva usuario y contraseña (`https://usuario:clave@...`), responde `400 Bad Request`. También se rechaza una URL hacia el mismo dominio del acortador, porque crearía redirecciones en cadena.

Para elegir el código, envía un `alias` opcional:

```bash
curl -X POST http://localhost:3000/api/links \
  -H "Content-Type: application/json" \
  -d '{"url":"https://example.com/articulo","alias":"mi-promo"}'
```

El alias debe tener de 3 a 30 letras, números, guiones o guiones bajos, y no puede ser `api` ni `health`. Si no cumple, responde `400 Bad Request`; si otro enlace ya lo usa, `409 Conflict`.

Para que el enlace venza, envía `expires_in_days` entre 1 y 365. La respuesta incluye `expires_at`; desde ese momento abrir el enlace responde `410 Gone`, aunque la consulta de clics sigue disponible. Si no se envía, o es `0`, el enlace no vence. Fuera de rango responde `400 Bad Request`:

```bash
curl -X POST http://localhost:3000/api/links \
  -H "Content-Type: application/json" \
  -d '{"url":"https://example.com/oferta","expires_in_days":7}'
```

Abrir un enlace corto redirige a la URL original (`302 Found`). Si el código no existe, responde `404 Not Found`:

```bash
curl -i http://localhost:3000/aZ3kP9q
```

Consultar los datos y los clics de un enlace. Esta consulta no suma clics, y tampoco las peticiones `HEAD`. Si el código no existe, responde `404 Not Found`:

```bash
curl http://localhost:3000/api/links/aZ3kP9q
```

Eliminar un enlace con el token que se recibió al crearlo. Responde `204 No Content`. Sin token responde `401 Unauthorized`, con un token incorrecto `403 Forbidden` y si el código no existe `404 Not Found`:

```bash
curl -i -X DELETE http://localhost:3000/api/links/aZ3kP9q \
  -H "Authorization: Bearer Xq8...k2"
```

Los enlaces creados antes de esta función no tienen token y no se pueden eliminar.

## Almacenamiento

El servidor elige dónde guardar según las variables de entorno:

| Variable definida | Almacenamiento | Uso |
|---|---|---|
| `ORACLE_DSN` | Oracle Database, mediante los paquetes PL/SQL | Escalamiento: importación masiva, bitácora de clics y cierre diario |
| `DATABASE_URL` | Postgres | Producción actual en Vercel |
| ninguna | Memoria | Desarrollo rápido; se pierde al reiniciar |

```bash
ORACLE_DSN="oracle://acortador:acortador@localhost:1521/FREEPDB1" go run ./cmd/api
```

Con Oracle, la aplicación no contiene SQL de negocio: cada operación es una llamada a un procedimiento de `pkg_enlaces` o `pkg_mantenimiento`. El paquete `internal/oracledb` es el único que conoce el driver; el resto trabaja con la interfaz `links.Store`.

## Base de datos Oracle

Los scripts están en [`database/oracle`](database/oracle) y se describen en su [README](database/oracle/README.md).

| Script | Contenido |
|---|---|
| `V001__tablas.sql` | `enlaces`, `clics`, `estadisticas_diarias`, `auditoria` y la secuencia `seq_lotes` |
| `V002__indices.sql` | Índices compuestos para el listado, la purga y el cierre diario |
| `V003__pkg_errores.sql` | Catálogo de errores de negocio (`-20001` a `-20006`) |
| `V004__pkg_mantenimiento.sql` | `auditar`, `purgar_expirados`, `cierre_diario`, `clics_del_dia`, `top_del_dia` |
| `V005__pkg_enlaces.sql` | `crear`, `registrar_clic`, `eliminar`, `importar_lote`, `buscar`, `listar`, `contar` |

El runner aplica los que falten, en orden, y anota cada uno con su checksum en `historial_esquema`. Si un script ya aplicado cambió, o si deja un paquete sin compilar, se detiene:

```bash
ORACLE_DSN="oracle://acortador:acortador@localhost:1521/FREEPDB1" go run ./cmd/migrar -esperar 3m
```

Los scripts usan solo sintaxis disponible desde Oracle 19c. Se validan en Oracle Database Free (imagen `gvenzl/oracle-free`), porque la imagen oficial de 19c exige una cuenta de Oracle y aceptar su licencia.

## Procesos por lotes

`cmd/lote` ejecuta los procesos masivos. Están pensados para un job programado, no para la API:

```bash
export ORACLE_DSN="oracle://acortador:acortador@localhost:1521/FREEPDB1"

go run ./cmd/lote importar -archivo enlaces.csv    # url[,alias[,días de vigencia]]
go run ./cmd/lote listar -pagina 1 -tamano 20
go run ./cmd/lote cierre -dia 2026-12-13            # consolida los clics del día (UTC)
go run ./cmd/lote top -dia 2026-12-13 -limite 10
go run ./cmd/lote purgar -retencion 30              # borra los vencidos hace más de 30 días
```

La importación valida cada fila con las mismas reglas de la API, informa las rechazadas con su número de línea y guarda el resto en una sola transacción. Los enlaces importados no tienen token y no se pueden eliminar por la API.

## Docker

Levanta Oracle, aplica las migraciones y arranca el servidor, sin instalar Go:

```bash
docker compose up --build --wait
scripts/prueba-de-humo.sh http://localhost:3000
```

El servidor arranca solo si las migraciones terminaron bien. La misma imagen incluye `/server`, `/migrar` y `/lote`:

```bash
docker compose exec app /lote listar
```

## Entornos

| Entorno | Dónde se ejecuta | Base de datos | Quién accede |
|---|---|---|---|
| Desarrollo | Máquina local, con `go run` o Docker Compose | Memoria, Postgres u Oracle en contenedor | El desarrollador |
| Prueba (CI) | GitHub Actions | Postgres y Oracle temporales | El desarrollador |
| QA | GitHub Actions, con Docker Compose | Oracle en contenedor, migrado desde cero | El desarrollador |
| Producción | Vercel, desde `main` | Neon (Postgres) | Cualquier usuario |

Las variables están descritas en `.env.example`. En Vercel, `DATABASE_URL` la define la integración con Neon y no se guarda en el repositorio.

## Despliegue

El proyecto usa el preset de Go de Vercel, configurado en `vercel.json`:

- Un push a `main` despliega a producción.
- Un push a otra rama crea una vista previa con su propia URL.

Para un despliegue propio, crea un proyecto en Vercel desde este repositorio y define `DATABASE_URL`. El runtime de Go en Vercel está en Beta; `Dockerfile` permite ejecutar el proyecto en cualquier otro servicio.

Producción sigue en Postgres: el plan gratuito de Vercel no ofrece Oracle. El despliegue con Oracle es el de Docker Compose, que el pipeline levanta y prueba en cada integración. Cada versión de `main` se publica además como imagen en `ghcr.io/angelivan44/ingenier-a-software-2`.

## Pruebas

```bash
go test ./...
```

Sin variables de entorno corren las pruebas que no necesitan base de datos. Para la suite completa:

```bash
docker compose up -d oracle migrar
export TEST_ORACLE_DSN="oracle://acortador:acortador@localhost:1521/FREEPDB1"
export TEST_DATABASE_URL="postgres://usuario:clave@localhost:5432/acortador_test"
go test -p 1 ./...
```

`-p 1` prueba los paquetes de uno en uno, porque comparten la base Oracle. Usa siempre bases de prueba, nunca la de producción.

| Dónde | Qué prueba |
|---|---|
| `internal/links` | Reglas de negocio y almacenamiento en memoria y Postgres |
| `internal/server` | Rutas HTTP y respuestas de la API |
| `internal/oracledb` | Capa de acceso a datos contra Oracle: repositorio, lotes, mantenimiento, pool y cursores |
| `internal/migraciones` | Runner de migraciones; además instala y ejecuta las pruebas PL/SQL |
| `internal/importacion` | Lectura del CSV de importación |
| `database/oracle/pruebas` | 33 pruebas PL/SQL de los paquetes (éxito, borde y ROLLBACK) |

Las pruebas PL/SQL también se pueden ejecutar solas:

```bash
ORACLE_DSN="$TEST_ORACLE_DSN" go run ./cmd/migrar -pruebas
```

La prueba de carga importa 10 000 enlaces y registra 2 000 clics simultáneos, con SQL en la aplicación y con procedimientos almacenados, y compara los tiempos. El resultado está en [`docs/calidad/prueba-de-carga.md`](docs/calidad/prueba-de-carga.md):

```bash
ORACLE_DSN="$TEST_ORACLE_DSN" go run ./cmd/carga -registros 10000
```

El plan de pruebas está en [`docs/calidad/plan-de-pruebas.md`](docs/calidad/plan-de-pruebas.md), los defectos en [`docs/calidad/defectos.md`](docs/calidad/defectos.md) y las métricas de la Evaluación Final en [`docs/calidad/metricas-ef.md`](docs/calidad/metricas-ef.md).

Para ver la cobertura por función y un reporte en el navegador:

```bash
go test -p 1 -coverprofile=coverage.out ./internal/...
go tool cover -func=coverage.out
go tool cover -html=coverage.out
```

## Integración y despliegue continuos

El workflow `.github/workflows/ci.yml` se ejecuta con cada push a `main`, `develop` y a las ramas `integracion/**` y `release/**`, y con cada pull request hacia `main` o `develop`. Tiene cuatro etapas:

| Etapa | Qué hace | Falla si |
|---|---|---|
| **Verificar código** | Formato, `go vet`, `golangci-lint` y compilación. Aplica las migraciones sobre un Oracle temporal, comprueba que son repetibles y corre las pruebas PL/SQL y las de Go con detector de carreras | Hay una observación, un script no aplica, un paquete no compila, una prueba falla o la cobertura baja de 70 % |
| **Prueba de carga masiva** | Importa 10 000 enlaces y registra 2 000 clics de las dos formas | Se pierde un registro o el procedimiento no es al menos el doble de rápido |
| **Desplegar en QA con Docker** | `docker compose up --build --wait`, prueba de humo y un proceso por lotes | Un servicio no arranca sano o un paso de la prueba de humo falla |
| **Publicar la imagen** | Sube la imagen a GitHub Container Registry | Solo corre en `main`, después de las tres anteriores |

El resumen de cada ejecución muestra las pruebas PL/SQL, la cobertura, la tabla de la prueba de carga y el tiempo del despliegue. Los reportes quedan como artefactos.

`main` y `develop` están protegidas: solo reciben cambios por pull request y exigen que pase **Verificar código**.

## Flujo de ramas

Gitflow: cada tarea se desarrolla en una rama `feature/*` que sale de `develop` y vuelve a ella con un merge propio (`--no-ff`). Las versiones pasan de `develop` a `main`.

| Rama de la Evaluación Final | Contenido |
|---|---|
| `feature/gestion-linea-base` | Plan, roles, riesgos y línea base |
| `feature/oracle-esquema` | Tablas, índices y runner de migraciones |
| `feature/oracle-plsql-packages` | Paquetes PL/SQL |
| `feature/pruebas-plsql` | Pruebas PL/SQL y corrección del `SAVEPOINT` |
| `feature/dal-oracle` | Primer almacenamiento Oracle |
| `feature/dal-refactoring` | Cuatro refactorizaciones hacia `internal/oracledb` |
| `feature/procesos-por-lotes` | Listado, mantenimiento, importación y `cmd/lote` |
| `feature/carga-masiva` | Prueba de carga |
| `feature/ci-cd-oracle` | Docker Compose y pipeline |
| `feature/calidad-y-documentacion` | Métricas, defectos y documentación |

El plan del proyecto, con roles, estimación y riesgos, está en [`docs/gestion/plan-ef.md`](docs/gestion/plan-ef.md).
