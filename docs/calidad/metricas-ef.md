# Métricas de calidad de la Evaluación Final

Comparan el cierre del Consolidado 2 (commit `550ebf4`) con el estado que
verificó el pipeline el 13 de diciembre de 2026 en la rama
`integracion/evaluacion-final`.

## Cómo se midió

| Métrica | Herramienta | Dónde queda la evidencia |
|---|---|---|
| Cobertura | `go test -covermode=atomic -coverprofile` | Artefacto `reportes-de-calidad` del pipeline |
| Pruebas | `go test -v` y `cmd/migrar -pruebas` | Registro del pipeline |
| Complejidad ciclomática | Conteo por función sobre el árbol sintáctico (regla de gocyclo: 1 + `if`, `for`, `case`, `&&`, `\|\|`), solo código de producción | Tabla de este documento |
| Duplicación | Bloques de 6 o más líneas efectivas consecutivas repetidos en código de producción | Tabla de este documento |
| Análisis estático | `golangci-lint` 2.15.0 | Registro del pipeline |
| Rendimiento | `cmd/carga` | Artefacto `prueba-de-carga` y `prueba-de-carga.md` |

La complejidad del Consolidado 2 medida con esta regla da 2.50 de promedio y 6
de máxima, lo mismo que reportó `gocyclo` en esa entrega.

## Comparación

| Métrica | Consolidado 2 | Evaluación Final | Variación |
|---|---:|---:|---|
| Líneas de Go de producción | 902 | 2 744 | +1 842 |
| Líneas de pruebas de Go | 1 475 | 2 685 | +1 210 |
| Líneas de SQL y PL/SQL | 0 (una tabla creada desde Go) | 656 de migraciones + 704 de pruebas | nuevo |
| Paquetes de Go con pruebas | 2 | 5 | +3 |
| Pruebas de Go (con subpruebas) | 142 | 224 | +82 |
| Pruebas PL/SQL | 0 | 33 | +33 |
| Cobertura total de sentencias | 91.1 % | 88.3 % | −2.8 pp |
| Complejidad ciclomática máxima | 6 | 7 | +1 |
| Complejidad ciclomática promedio | 2.50 | 2.93 | +0.43 |
| Funciones con complejidad ≥ 8 | 0 | 0 | = |
| Duplicación | 0.0 % | 1.3 % (26 de 2 054 líneas) | +1.3 pp |
| Observaciones de golangci-lint | 0 | 0 | = |
| Defectos registrados | 4 (D-01 a D-04) | 9 (5 nuevos, todos resueltos) | +5 |
| Defectos abiertos | 0 | 0 | = |
| Importar 10 000 enlaces (pipeline) | 7 207 ms fila por fila | 428 ms por lote | 16.9 veces más rápido |

### Cobertura por paquete

| Paquete | Cobertura | Nota |
|---|---:|---|
| `internal/importacion` | 97.5 % | |
| `internal/oracledb` | 94.3 % | Capa de acceso a datos, contra Oracle real |
| `internal/links` | 91.1 % | Sin cambios respecto del Consolidado 2 |
| `internal/server` | 91.1 % | |
| `internal/migraciones` | 71.8 % | Ver lectura |
| **Total** | **88.3 %** | Mínimo exigido por el pipeline: 70 % |

## Lectura

- **La cobertura total bajó 2.8 puntos.** El código nuevo de acceso a datos
  está mejor cubierto que el anterior (94.3 %), pero el runner de migraciones
  queda en 71.8 %: sus pruebas corren contra una base que el pipeline ya migró,
  así que el camino que anota un script recién aplicado (`anotar`) y la espera
  de arranque (`Esperar`) se ejercitan en el pipeline y en Docker Compose, pero
  no dentro de `go test`. Es deuda conocida.
- **La complejidad subió poco con el triple de código.** Seis funciones nuevas
  nacieron con complejidad entre 8 y 10 y se dividieron antes de integrar
  (defecto D-09). La máxima queda en 7.
- **La duplicación de 1.3 %** son 26 líneas repetidas entre los tres comandos
  (`cmd/carga`, `cmd/lote`, `cmd/migrar`): la función `escribir` y el arranque
  de `main`. No se extrajo un paquete común para tres programas pequeños.
- **Los `cmd/*` no entran en la cobertura.** Se verifican de otra forma: el
  pipeline ejecuta `migrar`, `carga` y `lote` de verdad en cada integración.

## ISO/IEC 25010

| Característica | Subcaracterística | Evidencia | Resultado |
|---|---|---|---|
| Adecuación funcional | Corrección | 224 pruebas de Go y 33 PL/SQL | 0 fallidas |
| Eficiencia de desempeño | Comportamiento temporal | Importar 10 000 enlaces | 428 ms; 23 386 enlaces por segundo |
| Eficiencia de desempeño | Utilización de recursos | 400 lecturas de cursor seguidas | 0 conexiones retenidas en el pool |
| Fiabilidad | Tolerancia a fallos | Fila inválida dentro de un lote | Se aparta y se cuenta; el resto se guarda |
| Fiabilidad | Capacidad de recuperación | Cierre diario que falla a mitad | `ROLLBACK TO SAVEPOINT`; clics de nuevo pendientes |
| Fiabilidad | Madurez | 50 clics simultáneos a un enlace | 50 contados, ninguno perdido |
| Seguridad | Integridad | Restricciones `CHECK` y parámetros enlazados | Sin SQL concatenado; la base rechaza datos inválidos |
| Seguridad | Responsabilidad | Tabla `auditoria` con transacción autónoma | El registro sobrevive al `ROLLBACK` |
| Mantenibilidad | Modularidad | `internal/oracledb` es el único que importa el driver | 1 paquete acoplado a Oracle |
| Mantenibilidad | Capacidad de ser modificado | Complejidad máxima 7; migraciones versionadas | Cambio de esquema = script nuevo |
| Mantenibilidad | Capacidad de ser probado | Interfaz `links.Store`; datos de prueba aislados | Suite completa en 3 min 11 s |
| Portabilidad | Capacidad de instalación | `docker compose up --wait` | Entorno listo en 93 s en el pipeline |
| Portabilidad | Capacidad de ser reemplazado | El servidor elige Oracle, Postgres o memoria | Una variable de entorno |
