# Base de datos Oracle

Scripts de la capa de persistencia del acortador para Oracle Database. Usan solo
sintaxis disponible desde 19c y se validan en Oracle Database Free.

```
database/oracle
├── migraciones/     scripts versionados: se aplican en orden y una sola vez
│   ├── V001__tablas.sql
│   ├── V002__indices.sql
│   ├── V003__pkg_errores.sql
│   ├── V004__pkg_mantenimiento.sql
│   └── V005__pkg_enlaces.sql
├── pruebas/         pruebas PL/SQL: se reinstalan en cada corrida
│   └── pkg_pruebas.sql
└── scripts.go       incluye los scripts dentro de los binarios de Go
```

## Cómo se ejecutan

Con el runner, que anota cada script en `historial_esquema`:

```bash
ORACLE_DSN="oracle://acortador:acortador@localhost:1521/FREEPDB1" go run ./cmd/migrar -esperar 3m
ORACLE_DSN="oracle://acortador:acortador@localhost:1521/FREEPDB1" go run ./cmd/migrar -pruebas
```

O a mano con `sqlplus`: cada sentencia termina con una línea que solo tiene `/`.

```bash
sqlplus acortador/acortador@//localhost:1521/FREEPDB1 @migraciones/V001__tablas.sql
```

Reglas de los scripts versionados:

- El nombre es `V<número>__<descripción>.sql` y los números son consecutivos.
- Un script ya aplicado no se edita: el runner compara su checksum y se detiene
  si cambió. Un cambio al esquema es un script nuevo.
- Después de cada script el runner consulta `USER_ERRORS`. Oracle crea un
  paquete aunque no compile, así que un `CREATE` sin error no alcanza.

## De Postgres a Oracle

El esquema anterior era una sola tabla que la aplicación creaba al arrancar:

```sql
CREATE TABLE links (
    code              TEXT PRIMARY KEY,
    url               TEXT NOT NULL,
    clicks            BIGINT NOT NULL DEFAULT 0,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    delete_token_hash TEXT NOT NULL DEFAULT '',
    expires_at        TIMESTAMPTZ
);
```

| Postgres | Oracle | Motivo |
|---|---|---|
| `links.code TEXT PRIMARY KEY` | `enlaces.id NUMBER GENERATED ALWAYS AS IDENTITY` como clave y `codigo VARCHAR2(30 CHAR) UNIQUE` | Las tablas hijas referencian un número y no un texto de hasta 30 caracteres |
| `TEXT` | `VARCHAR2(n CHAR)` | Oracle no tiene `TEXT`; el largo se cuenta en caracteres, no en bytes |
| `BIGINT` | `NUMBER(19)` | Mismo rango |
| `TIMESTAMPTZ` | `TIMESTAMP(6) WITH TIME ZONE` | Guarda el instante sin depender de la zona de la sesión |
| `delete_token_hash NOT NULL DEFAULT ''` | `token_hash` que acepta `NULL` | En Oracle la cadena vacía es `NULL`: un `NOT NULL` rechazaría los enlaces sin token |
| Sin reglas en la base | `CHECK` de formato de código, URL, clics, expiración y hash | Las importaciones masivas no pasan por la API: la base es la última barrera |
| `ON CONFLICT DO NOTHING` | `DUP_VAL_ON_INDEX` → `-20001` | Oracle no tiene `ON CONFLICT` |
| `UPDATE ... RETURNING` (fila completa) | `registrar_clic` devuelve un `SYS_REFCURSOR` | El contrato es un cursor con las mismas columnas en todas las lecturas |

## Modelo

```
enlaces (1) ──< (N) clics                  una fila por visita
enlaces (1) ──< (N) estadisticas_diarias   una fila por enlace y día
auditoria                                  bitácora, sin claves foráneas
historial_esquema                          scripts aplicados (la crea el runner)
```

| Tabla | Clave | Columnas principales | Crecimiento |
|---|---|---|---|
| `enlaces` | `id` (IDENTITY); `codigo` única | `url`, `clics`, `creado_en`, `expira_en`, `token_hash`, `lote_id` | Por importaciones; la purga la reduce |
| `clics` | `id` (IDENTITY) | `enlace_id` → `enlaces`, `ocurrido_en`, `consolidado` (N, P, S) | La mayor: una fila por visita |
| `estadisticas_diarias` | (`enlace_id`, `dia`) | `clics` | Una fila por enlace visitado y día |
| `auditoria` | `id` (IDENTITY) | `operacion`, `codigo`, `filas`, `detalle`, `usuario`, `ocurrido_en` | Una fila por operación masiva o sensible |

Las dos claves foráneas son `ON DELETE CASCADE`: borrar un enlace borra sus
clics y estadísticas en la misma sentencia.

### Índices

| Índice | Columnas | Para qué |
|---|---|---|
| `ix_enlaces_listado` | `creado_en DESC, id DESC` | Listado paginado sin ordenar toda la tabla |
| `ix_enlaces_expira` | `expira_en, id` | La purga recorre solo los que vencen |
| `ix_enlaces_lote` | `lote_id, id` | Revisar o deshacer un lote importado |
| `ix_clics_enlace` | `enlace_id, ocurrido_en` | Clics de un enlace en un día; además evita el bloqueo de la tabla hija al borrar un enlace |
| `ix_clics_pendientes` | `consolidado, ocurrido_en, enlace_id` | El cierre lee solo los pendientes del día |
| `ix_auditoria_operacion` | `operacion, ocurrido_en` | Consultar la bitácora por tipo y fecha |

No se usa particionamiento: en 19c es una opción con licencia aparte de la
edición Enterprise. Si `clics` supera el volumen estimado, el paso siguiente es
particionarla por mes en `ocurrido_en`.

## Paquetes

### `pkg_errores`

| Código | Excepción | Significado | Error en Go |
|---|---|---|---|
| `-20001` | `e_codigo_duplicado` | El código del enlace ya existe | `links.ErrCodeExists` |
| `-20002` | `e_no_encontrado` | No existe un enlace con ese código | `links.ErrNotFound` |
| `-20003` | `e_dato_invalido` | Un dato o parámetro no cumple las reglas | `oracledb.ErrDatoInvalido` |
| `-20004` | `e_expirado` | El enlace ya venció | `links.ErrExpired` |
| `-20005` | `e_lote_invalido` | El lote no se puede leer, está vacío o es muy grande | `oracledb.ErrLoteInvalido` |
| `-20006` | `e_proceso_fallido` | Un proceso masivo falló y se deshizo | `oracledb.ErrProcesoFallido` |

`lanzar` es el único procedimiento que llama a `RAISE_APPLICATION_ERROR`. La
aplicación decide por el número, nunca por el texto.

### `pkg_enlaces` — operaciones en línea

No hacen `COMMIT`: participan en la transacción de quien llama.

| Subprograma | Tipo | Parámetros | Qué hace |
|---|---|---|---|
| `crear` | Procedimiento | `p_codigo`, `p_url`, `p_creado_en`, `p_expira_en`, `p_token_hash` IN; `p_id` OUT | Inserta el enlace y devuelve su id |
| `registrar_clic` | Procedimiento | `p_codigo`, `p_ahora` IN; `p_enlace` OUT `SYS_REFCURSOR` | Suma el clic, lo anota y devuelve el enlace actualizado |
| `eliminar` | Procedimiento | `p_codigo` IN | Borra el enlace y lo audita |
| `importar_lote` | Procedimiento | `p_enlaces` IN `CLOB`; `p_lote_id` IN OUT; `p_insertados`, `p_rechazados` OUT | `JSON_TABLE` + `BULK COLLECT` + `FORALL ... SAVE EXCEPTIONS` |
| `buscar` | Función | `p_codigo` IN → `SYS_REFCURSOR` | Cursor de cero o una fila |
| `listar` | Función | `p_pagina`, `p_tamano` IN → `SYS_REFCURSOR` | Página con `OFFSET ... FETCH NEXT` |
| `contar` | Función | → `NUMBER` | Total de enlaces |

### `pkg_mantenimiento` — procesos por lotes

Son dueños de su transacción.

| Subprograma | Tipo | Parámetros | Qué hace |
|---|---|---|---|
| `auditar` | Procedimiento | `p_operacion`, `p_codigo`, `p_filas`, `p_detalle` IN | Inserta en la bitácora con `PRAGMA AUTONOMOUS_TRANSACTION` |
| `purgar_expirados` | Procedimiento | `p_ahora`, `p_dias_retencion`, `p_tamano_lote` IN; `p_eliminados` OUT | `BULK COLLECT ... LIMIT` + `FORALL DELETE`, con `COMMIT` por lote |
| `cierre_diario` | Procedimiento | `p_dia` IN; `p_enlaces`, `p_clics` OUT | Consolida los clics del día con `SAVEPOINT`, `FORALL MERGE` y `COMMIT` |
| `clics_del_dia` | Función | `p_codigo`, `p_dia` IN → `NUMBER` | Clics consolidados más pendientes |
| `top_del_dia` | Función | `p_dia`, `p_limite` IN → `SYS_REFCURSOR` | Enlaces más visitados del día |

## Manejo de transacciones

| Operación | Quién confirma | Qué pasa si falla |
|---|---|---|
| `crear`, `registrar_clic`, `eliminar` | La aplicación, al terminar la llamada | La sentencia se deshace sola; no queda un clic contado sin anotar |
| `importar_lote` | La aplicación: un `COMMIT` después del último trozo | Las filas inválidas se apartan y se cuentan. Un fallo inesperado vuelve al `SAVEPOINT sp_lote` y lanza `-20006`; la aplicación hace `ROLLBACK` de todo el lote |
| `purgar_expirados` | El procedimiento: `COMMIT` por cada lote borrado | `ROLLBACK` del lote en curso; los anteriores quedan borrados (son enlaces vencidos) y se audita |
| `cierre_diario` | El procedimiento: un `COMMIT` al final | `ROLLBACK TO SAVEPOINT sp_cierre`: los clics vuelven a pendientes, la estadística no cambia y se audita el fallo |
| `auditar` | El procedimiento, en transacción autónoma | La bitácora queda aunque la operación principal se deshaga |

El cierre diario no cuenta dos veces: primero marca con `P` los clics que va a
tomar, los agrupa, hace el `MERGE` y recién entonces los marca con `S`. Un clic
que llega durante el cierre queda en `N` y lo toma el siguiente.

## Pruebas PL/SQL

`pkg_pruebas` tiene 33 pruebas, una por procedimiento público, y `ejecutar` las
corre todas. Usan códigos que empiezan con `tst_` y fechas de 2000 y 2001, así
no tocan datos reales.

| Grupo | Pruebas | Ejemplos de borde y de reversión |
|---|---:|---|
| `crear` | 6 | URL de exactamente 2 048 caracteres se acepta y de 2 049 no; expiración igual a la creación |
| `registrar_clic` | 4 | Un microsegundo antes de vencer cuenta; en el instante exacto, no |
| `eliminar` | 2 | Borra los clics en cascada y deja auditoría |
| `importar_lote` | 6 | Aparta la fila repetida y la de URL inválida; un `ROLLBACK` de quien llama no deja nada |
| `buscar`, `listar`, `contar` | 4 | Tamaño de página 100 se acepta y 101 no |
| `pkg_mantenimiento` | 11 | La auditoría sobrevive al `ROLLBACK`; un cierre que falla a mitad deja los clics pendientes y la estadística intacta |
