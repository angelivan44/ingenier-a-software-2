# Prueba de carga y volumen contra Oracle

Compara el mismo trabajo hecho de dos formas: con SQL escrito en la aplicación
(como en la primera versión del almacenamiento Oracle) y con los procedimientos
almacenados de `pkg_enlaces`.

## Cómo se ejecuta

```bash
docker compose up -d oracle migrar
ORACLE_DSN="oracle://acortador:acortador@localhost:1521/FREEPDB1" \
  go run ./cmd/carga -registros 10000 -clics 2000 -concurrencia 20 -repeticiones 3
```

El programa crea sus propios datos, comprueba el resultado y los borra al
terminar. Falla si una de las dos formas deja menos filas de las esperadas, si
se pierde un clic o si la importación por lote no alcanza la mejora mínima
(`-mejora-minima`, que en el pipeline es 2).

## Qué mide

| Escenario | Antes | Después |
|---|---|---|
| Importar 10 000 enlaces | Un `INSERT` por enlace, cada uno con su viaje de red y su `COMMIT` | Una llamada a `importar_lote` por cada 5 000 enlaces: `JSON_TABLE` + `BULK COLLECT` + `FORALL`, un solo `COMMIT` |
| Registrar 2 000 clics con 20 visitas simultáneas | Transacción abierta por la aplicación: `UPDATE`, `INSERT`, `SELECT` y `COMMIT` (4 viajes) | Una llamada a `registrar_clic` (1 viaje más la lectura del cursor) |

## Resultado en la máquina de desarrollo

MacBook con Apple Silicon, Docker Desktop con 4 CPU y 4 GB, Oracle Database
Free 23.26 en contenedor, 13 de diciembre de 2026. Mediana de 3 repeticiones.

| Escenario | Forma | Operaciones | Tiempo total | Operaciones/s | p50 | p95 |
|---|---|---:|---:|---:|---:|---:|
| Importar 10000 enlaces | Antes: INSERT fila por fila | 10000 | 6174.3 ms | 1620 | — | — |
| Importar 10000 enlaces | Después: pkg_enlaces.importar_lote | 10000 | 284.4 ms | 35166 | — | — |
| 2000 clics, 20 simultáneos | Antes: 3 sentencias + COMMIT | 2000 | 628.2 ms | 3184 | 4.7 ms | 8.5 ms |
| 2000 clics, 20 simultáneos | Después: pkg_enlaces.registrar_clic | 2000 | 509.7 ms | 3924 | 4.0 ms | 11.2 ms |

Tiempo total de cada repetición:

- Importar, antes: 6029.0 ms, 6174.3 ms, 6585.1 ms
- Importar, después: 284.4 ms, 300.3 ms, 177.6 ms
- Clics, antes: 994.8 ms, 521.9 ms, 628.2 ms
- Clics, después: 509.7 ms, 549.1 ms, 451.5 ms

Una corrida anterior del mismo día dio 6460.0 ms contra 303.1 ms en la
importación y 675.5 ms contra 559.3 ms en los clics.

## Resultado en el pipeline

Runner `ubuntu-latest` de GitHub Actions (4 CPU compartidas), Oracle Database
Free como contenedor de servicio, ejecución 49187983354 del 13 de diciembre de
2026. Mediana de 3 repeticiones.

| Escenario | Forma | Operaciones | Tiempo total | Operaciones/s | p50 | p95 |
|---|---|---:|---:|---:|---:|---:|
| Importar 10000 enlaces | Antes: INSERT fila por fila | 10000 | 7207.0 ms | 1388 | — | — |
| Importar 10000 enlaces | Después: pkg_enlaces.importar_lote | 10000 | 427.6 ms | 23386 | — | — |
| 2000 clics, 20 simultáneos | Antes: 3 sentencias + COMMIT | 2000 | 948.2 ms | 2109 | 8.8 ms | 15.4 ms |
| 2000 clics, 20 simultáneos | Después: pkg_enlaces.registrar_clic | 2000 | 926.7 ms | 2158 | 7.6 ms | 14.7 ms |

En el pipeline la importación fue 16.9 veces más rápida y los clics quedaron
prácticamente iguales (1.02 veces).

## Lectura de los resultados

Las cifras de esta sección son las de la máquina de desarrollo.


- **Importación: 21.7 veces más rápida.** La diferencia no está en el `INSERT`
  sino en los 10 000 viajes de red y los 10 000 `COMMIT`. Con el lote, la base
  recibe todo en dos llamadas y escribe el redo una vez.
- **Clics: entre 1.0 y 1.2 veces.** La mejora es modesta en local y nula en el
  pipeline. El
  procedimiento ahorra viajes de red, pero el costo que domina es el `COMMIT`
  de cada visita, que es igual en las dos formas. La mediana baja de 4.7 a
  4.0 ms; el p95 no mejora (8.5 contra 11.2 ms) porque con 20 visitas
  simultáneas sobre 50 enlaces las esperas por el bloqueo de fila pesan más que
  la red. La ganancia real de `registrar_clic` es de consistencia: el contador y
  la bitácora cambian juntos dentro del motor.
- **Ningún registro perdido.** Las dos formas dejaron 10 000 enlaces por
  repetición y 4 000 clics entre contador y bitácora.

## Limitaciones

- La base y el programa corren en la misma máquina: la latencia de red es casi
  cero. Con la base en otro servidor, la forma fila por fila empeora en
  proporción al tiempo de ida y vuelta, y la mejora del lote sería mayor.
- Durante las cargas el registro de Oracle mostró `Checkpoint not complete`:
  los redo logs de la imagen Free son pequeños y la base se detiene un momento
  cuando se llenan. En producción hay que dimensionarlos antes de importar
  volúmenes grandes.
- Oracle Database Free limita la CPU y la memoria que usa: los números sirven
  para comparar las dos formas entre sí, no como capacidad de producción.
