# Plan de la Evaluación Final: escalamiento hacia Oracle Database

Este documento fija cómo se organiza el trabajo antes de empezar a migrar: quién
hace qué, cuánto se estima que cuesta, qué puede salir mal y desde qué estado
se parte.

## 1. Equipo y roles

El proyecto lo desarrolla un solo integrante, que asume los cuatro roles que pide
la evaluación. Para que los roles no se confundan, cada uno tiene sus ramas, sus
entregables y un criterio de "terminado" propio.

| Rol | Responsable | Responsabilidades | Ramas | Terminado cuando |
|---|---|---|---|---|
| Líder técnico / Arquitecto BD Oracle | Angel Huayas | Modelo físico, paquetes PL/SQL, contratos de error y decisiones de transacción | `feature/oracle-esquema`, `feature/oracle-plsql-packages` | Los scripts se aplican en una base limpia y los paquetes compilan sin errores |
| Desarrollador backend / Reingeniería | Angel Huayas | Capa de acceso a datos en Go, refactorizaciones, procesos por lotes | `feature/dal-oracle`, `feature/dal-refactoring`, `feature/procesos-por-lotes` | La API se comporta igual que con Postgres y no queda SQL de negocio en Go |
| Ingeniero de calidad / QA | Angel Huayas | Pruebas PL/SQL, pruebas de integración, prueba de carga, métricas | `feature/pruebas-plsql`, `feature/carga-masiva` | Todas las pruebas pasan en el pipeline y la carga de 10 000 registros queda medida |
| Especialista DevOps / CI-CD | Angel Huayas | Runner de migraciones, Docker, pipeline de GitHub Actions | `feature/oracle-esquema` (runner), `feature/ci-cd-oracle` | El pipeline queda en verde y `docker compose up` levanta todo desde cero |

Al no haber un segundo integrante, la revisión entre pares se reemplaza por dos
controles automáticos que no dependen de quien escribe el código: el pipeline
(formato, análisis estático, pruebas y cobertura mínima) y las pruebas PL/SQL,
que se ejecutan contra una base Oracle real en cada integración.

## 2. Estructura de trabajo (WBS) y estimación

La estimación está en horas de una persona que conoce el proyecto y trabaja sin
asistencia. La tarifa de referencia es S/ 40 por hora.

| # | Paquete de trabajo | Rol | Horas | Costo (S/) |
|---|---|---|---:|---:|
| 1 | **Gestión** | | **6** | **240** |
| 1.1 | Plan, roles, riesgos y línea base | Líder | 3 | 120 |
| 1.2 | Seguimiento, costos e informe | Líder | 3 | 120 |
| 2 | **Reingeniería Oracle PL/SQL** | | **16** | **640** |
| 2.1 | Ingeniería inversa del esquema de Postgres | Arquitecto | 1 | 40 |
| 2.2 | Tablas, restricciones, secuencia e índices | Arquitecto | 3 | 120 |
| 2.3 | `pkg_errores`: catálogo de errores | Arquitecto | 1 | 40 |
| 2.4 | `pkg_enlaces`: crear, clic, eliminar, importar, buscar, listar | Arquitecto | 6 | 240 |
| 2.5 | `pkg_mantenimiento`: auditoría, purga, cierre diario, reportes | Arquitecto | 5 | 200 |
| 3 | **Refactoring del backend** | | **10** | **400** |
| 3.1 | Primer almacenamiento Oracle (traducción directa) | Backend | 2 | 80 |
| 3.2 | Cuatro refactorizaciones hacia la capa de acceso a datos | Backend | 5 | 200 |
| 3.3 | Pool de conexiones, cierre de cursores, procesos por lotes | Backend | 3 | 120 |
| 4 | **QA y pruebas** | | **12** | **480** |
| 4.1 | Pruebas PL/SQL (éxito, borde y ROLLBACK) | QA | 5 | 200 |
| 4.2 | Pruebas de integración Go contra Oracle | QA | 3 | 120 |
| 4.3 | Prueba de carga de 10 000 registros, antes y después | QA | 2 | 80 |
| 4.4 | Métricas: cobertura, complejidad, duplicación, defectos | QA | 2 | 80 |
| 5 | **DevOps y CI/CD** | | **8** | **320** |
| 5.1 | Runner de migraciones versionadas | DevOps | 3 | 120 |
| 5.2 | Dockerfile y docker-compose con Oracle | DevOps | 2 | 80 |
| 5.3 | Pipeline: Oracle de servicio, PL/SQL, carga y despliegue a QA | DevOps | 3 | 120 |
| | **Total planificado** | | **52** | **2 080** |

Orden de trabajo, de izquierda a derecha. Una columna no empieza hasta que la
anterior está integrada en `develop`:

| 1. Base | 2. Datos | 3. Aplicación | 4. Calidad | 5. Entrega |
|---|---|---|---|---|
| Plan y riesgos | Esquema e índices | Almacenamiento Oracle | Pruebas PL/SQL | Docker y compose |
| Línea base | Runner de migraciones | Refactorizaciones | Pruebas de integración | Pipeline CI/CD |
| | Paquetes PL/SQL | Procesos por lotes | Carga masiva y métricas | Release a `main` |

## 3. Matriz de riesgos de la migración

Probabilidad e impacto: 1 (bajo), 2 (medio), 3 (alto). Exposición = probabilidad × impacto.

| # | Riesgo | P | I | Exp. | Cómo se detecta | Mitigación |
|---|---|:-:|:-:|:-:|---|---|
| R1 | **Bloqueos transaccionales.** Cada visita actualiza el contador del enlace; un cierre o una purga que retenga filas mucho tiempo frena las redirecciones. | 2 | 3 | 6 | Prueba con 50 visitas simultáneas al mismo enlace; tiempos de la purga | El clic es un solo `UPDATE` corto. La purga confirma cada lote. El cierre diario aparta sus clics con una marca y no toca la tabla de enlaces. La clave foránea de `clics` está indexada para que borrar un enlace no bloquee la tabla hija. |
| R2 | **Incompatibilidad de tipos de datos.** En Oracle la cadena vacía es `NULL`, no existe `TEXT` ni `BIGINT`, `TIMESTAMPTZ` se comporta distinto y `VARCHAR2` tiene límite. | 3 | 2 | 6 | Pruebas de integración que guardan y leen cada campo, incluidos vacíos y fechas con microsegundos | Tabla de equivalencias Postgres → Oracle. `token_hash` acepta `NULL` y la aplicación lo traduce a cadena vacía. Fechas en `TIMESTAMP WITH TIME ZONE` y siempre en UTC. Límite explícito de 2 048 caracteres para la URL. |
| R3 | **Regresiones funcionales.** Mover reglas al motor puede cambiar una respuesta de la API (por ejemplo, 404 en vez de 410). | 2 | 3 | 6 | Las 142 pruebas heredadas del Consolidado 2 y las mismas pruebas de almacenamiento ejecutadas contra Oracle | La interfaz `links.Store` no cambia. Postgres sigue funcionando: Oracle se activa con una variable de entorno. No se integra nada con pruebas en rojo. |
| R4 | **Latencia de red.** Una importación fila por fila hace un viaje de red por registro; con 10 000 registros el tiempo lo domina la red, no la base. | 3 | 2 | 6 | Prueba de carga que compara fila por fila contra un procedimiento por lote | `importar_lote` recibe el lote completo y lo inserta con `FORALL`. Pool de conexiones para no abrir una conexión por petición. |
| R5 | **Diferencia entre la versión validada y Oracle 19c.** La imagen oficial de 19c exige cuenta y licencia de Oracle; se valida en Oracle Database Free. | 2 | 2 | 4 | Revisión de cada función usada contra la documentación de 19c | Solo se usa sintaxis disponible en 19c (`IDENTITY`, `JSON_TABLE`, `FETCH FIRST`, `FORALL ... SAVE EXCEPTIONS`). Nada de `BOOLEAN` en SQL, `IF NOT EXISTS` ni otras novedades de 23ai. |
| R6 | **Scripts aplicados a medias o fuera de orden.** Un entorno con el esquema distinto al del repositorio. | 2 | 3 | 6 | El runner compara el checksum de cada script aplicado | Scripts versionados e inmutables, historial en `historial_esquema` y verificación de errores de compilación después de cada script. |
| R7 | **Portabilidad.** La lógica en PL/SQL ata el proyecto a Oracle. | 3 | 1 | 3 | Revisión de arquitectura | Los paquetes quedan detrás de la interfaz `links.Store`; Postgres y memoria siguen disponibles. Se evalúa en el análisis costo-beneficio. |

## 4. Línea base (estado heredado del Consolidado 2)

Estado de la rama `refactor/consolidado2` (commit `550ebf4`), integrada en
`develop` como punto de partida.

| Aspecto | Estado antes del escalamiento |
|---|---|
| Aplicación | Acortador de enlaces en Go 1.25, `net/http` de la biblioteca estándar |
| Arquitectura | `cmd/api` (arranque), `internal/links` (reglas y almacenamiento), `internal/server` (HTTP y página) |
| Motor de base de datos | PostgreSQL 17 (Neon en producción), driver `pgx/v5` |
| Modelo de datos | Una tabla, `links`, con seis columnas. La crea la aplicación al arrancar con `CREATE TABLE IF NOT EXISTS` y dos `ALTER TABLE` |
| Lógica en la base | Ninguna: sin procedimientos, funciones ni disparadores |
| SQL en la aplicación | 5 sentencias escritas dentro de `internal/links/postgres.go` |
| Operaciones masivas | No existen: los enlaces se crean de uno en uno por la API |
| Estadísticas | Solo un contador total por enlace; no se sabe cuándo ocurrió cada clic |
| Migraciones | Sin herramienta ni historial (deuda P6 del Consolidado 2) |
| Pruebas | 142 automatizadas: unitarias, de integración con Postgres y HTTP |
| Cobertura | 91.1 % de sentencias |
| Complejidad ciclomática | Máxima 6, promedio 2.50 |
| Análisis estático | `gofmt`, `go vet` y `golangci-lint` sin observaciones |
| CI/CD | GitHub Actions con Postgres de servicio y cobertura mínima de 70 %. Despliegue en Vercel |
| Docker | `Dockerfile` y `compose.yaml` con la aplicación y Postgres |

### Volumen de carga estimado

El escenario de escalamiento supone que el acortador pasa de uso personal a uso
de una organización que publica campañas. Son supuestos de diseño, no mediciones:

| Dato | Hoy | Escenario objetivo |
|---|---:|---:|
| Enlaces almacenados | decenas | 2 000 000 |
| Enlaces nuevos por campaña (importación) | 1 a la vez | 10 000 a 50 000 por lote |
| Clics por día | decenas | 1 500 000 |
| Filas nuevas en `clics` por mes | no existe | ≈ 45 000 000 |
| Redirecciones simultáneas en hora pico | 1 | 200 |

De estos números salen las tres decisiones del rediseño: una importación por
lotes dentro de la base, una bitácora de clics que se consolida cada día para no
contar 45 millones de filas en cada consulta, y una purga por lotes de los
enlaces vencidos.

## 5. Uso de IA en esta etapa

Se usó Claude Code (Anthropic) para proponer el desglose de tareas y la primera
lista de riesgos. De la propuesta se conservaron los cuatro riesgos que nombra la
evaluación y se agregaron tres propios del proyecto: R5 apareció al comprobar que
la imagen de Oracle 19c no se puede descargar sin cuenta, R6 viene de la deuda P6
que quedó pendiente en el Consolidado 2, y R7 es la contracara de la decisión
principal. Las horas se ajustaron tomando como referencia lo que costaron las
refactorizaciones del Consolidado 2.
