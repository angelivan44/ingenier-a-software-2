# Registro de defectos

Cada defecto se registra como Issue en GitHub con la plantilla `.github/ISSUE_TEMPLATE/defecto.md` y se corrige en una rama `fix/`. La rama tiene dos commits: una prueba que reproduce el defecto y falla, y la corrección que la hace pasar. El pull request cierra el Issue con `Closes #N`.

Severidad:

- **Alta:** expone datos o permite un uso indebido.
- **Media:** produce un comportamiento incorrecto visible para el usuario.
- **Baja:** inconsistencia que no rompe el uso normal.

| ID | Título | Severidad | Rama | Estado |
|---|---|---|---|---|
| D-01 | Se aceptan URLs con usuario y contraseña | Alta | `fix/url-con-credenciales` | Resuelto |
| D-02 | Se aceptan enlaces que apuntan al propio acortador | Media | `fix/enlace-al-propio-acortador` | Resuelto |
| D-03 | Se aceptan datos después del JSON | Baja | `fix/json-con-datos-extra` | Resuelto |
| D-04 | Rutas y métodos desconocidos responden texto plano | Baja | `fix/errores-en-json` | Resuelto |
| D-05 | `cierre_diario` responde ORA-01086 en vez del error de negocio | Media | `feature/pruebas-plsql` | Resuelto |
| D-06 | La importación entra en pánico con una fila CSV mal formada | Media | `feature/procesos-por-lotes` | Resuelto |
| D-07 | Los comandos no revisan errores de escritura (5 observaciones del linter) | Baja | `feature/ci-cd-oracle` | Resuelto |
| D-08 | El pipeline renombró el check obligatorio y bloqueaba la integración | Media | `feature/ci-cd-oracle` | Resuelto |
| D-09 | Cuatro funciones nuevas con complejidad ciclomática entre 8 y 10 | Baja | `feature/calidad-y-documentacion` | Resuelto |

Los defectos D-05 a D-09 aparecieron durante la Evaluación Final, antes de integrar en `develop`. Se corrigieron en la misma rama donde se detectaron y no tienen Issue propio.

---

## D-01 · Se aceptan URLs con usuario y contraseña

**Descripción:** `POST /api/links` acepta URLs con credenciales, como `https://usuario:clave@example.com`. La URL de destino se muestra a cualquiera en `GET /api/links/{code}`, así que las credenciales quedan públicas.

**Pasos para reproducir:**

1. `curl -X POST http://localhost:3000/api/links -d '{"url":"https://usuario:clave@example.com"}'`
2. `curl http://localhost:3000/api/links/<code>`

**Resultado esperado:** `400 Bad Request` en el paso 1.

**Resultado obtenido:** `201 Created`, y el paso 2 muestra `usuario:clave`.

**Severidad:** Alta. Expone credenciales a cualquier persona que conozca el código.

**Prueba que lo detecta:** `TestCreateRechazaURLInvalida`, casos "con usuario y contraseña" y "con usuario" (`internal/links/links_test.go`).

```
--- FAIL: TestCreateRechazaURLInvalida/con_usuario_y_contraseña
    links_test.go:172: error = <nil>, se esperaba ErrInvalidURL
--- FAIL: TestCreateRechazaURLInvalida/con_usuario
    links_test.go:172: error = <nil>, se esperaba ErrInvalidURL
```

**Corrección:** `validateURL` rechaza las URLs con `User` definido.

---

## D-02 · Se aceptan enlaces que apuntan al propio acortador

**Descripción:** Se puede acortar una URL del mismo dominio del acortador, como otro enlace corto. Así se forman redirecciones en cadena, y dos alias que se apuntan entre sí forman un bucle que el navegador corta con un error.

**Pasos para reproducir:**

1. Crear un enlace y anotar su `short_url`.
2. `curl -X POST http://localhost:3000/api/links -d '{"url":"<short_url del paso 1>"}'`

**Resultado esperado:** `400 Bad Request`.

**Resultado obtenido:** `201 Created`. Lo mismo con el dominio en mayúsculas o con el puerto explícito.

**Severidad:** Media. El usuario final ve un error del navegador y los clics se cuentan en enlaces que no son el destino real.

**Prueba que lo detecta:** `TestCreateLinkRechazaURLDelPropioAcortador` (`internal/server/server_test.go`).

```
--- FAIL: TestCreateLinkRechazaURLDelPropioAcortador
    server_test.go:453: http://example.com/b9Iepq2: código = 201, se esperaba 400
    server_test.go:453: https://example.com/b9Iepq2: código = 201, se esperaba 400
    server_test.go:453: http://EXAMPLE.com/otro: código = 201, se esperaba 400
    server_test.go:453: http://example.com:80/otro: código = 201, se esperaba 400
```

**Corrección:** el servidor envía su dominio en `NewLink.ServiceHost`, y `Create` rechaza con `ErrSelfLink` una URL hacia ese dominio, sin importar el puerto ni las mayúsculas.

---

## D-03 · Se aceptan datos después del JSON

**Descripción:** `POST /api/links` lee solo el primer objeto JSON del cuerpo e ignora lo que viene después. Una petición mal formada se acepta en silencio y el cliente no se entera de su error.

**Pasos para reproducir:**

1. `curl -X POST http://localhost:3000/api/links -d '{"url":"https://example.com"} basura'`

**Resultado esperado:** `400 Bad Request`.

**Resultado obtenido:** `201 Created`.

**Severidad:** Baja. No rompe el uso normal, pero oculta errores de los clientes.

**Prueba que lo detecta:** `TestCreateLinkRechazaDatosDespuesDelJSON` (`internal/server/server_test.go`).

```
--- FAIL: TestCreateLinkRechazaDatosDespuesDelJSON
    server_test.go:481: {"url":"https://example.com"} basura: código = 201, se esperaba 400
    server_test.go:481: {"url":"https://example.com"}{"url":"https://otro.com"}: código = 201, se esperaba 400
```

**Corrección:** `decodeJSON` exige el fin del cuerpo después del objeto. Se siguen permitiendo espacios y saltos de línea al final.

---

## D-04 · Rutas y métodos desconocidos responden texto plano

**Descripción:** Las rutas que no existen y los métodos no permitidos responden el texto plano del enrutador (`404 page not found`, `Method Not Allowed`). El resto de la API responde JSON con el campo `error`, y la página principal lee la respuesta como JSON, así que muestra un error de lectura en vez del mensaje.

**Pasos para reproducir:**

1. `curl -i http://localhost:3000/abc1234/`
2. `curl -i -X PUT http://localhost:3000/api/links/abc1234`

**Resultado esperado:** `404` y `405` con `Content-Type: application/json` y cuerpo `{"error":"..."}`.

**Resultado obtenido:** `Content-Type: text/plain` y cuerpo `404 page not found` o `Method Not Allowed`.

**Severidad:** Baja. Afecta solo a peticiones incorrectas, pero rompe el contrato de la API.

**Prueba que lo detecta:** `TestRutasDesconocidasRespondenJSON` (`internal/server/server_test.go`).

```
--- FAIL: TestRutasDesconocidasRespondenJSON/GET_/abc1234/
    server_test.go:516: Content-Type = "text/plain; charset=utf-8", se esperaba application/json
    server_test.go:520: cuerpo = "404 page not found\n", se esperaba JSON con el campo error
```

**Corrección:** `jsonErrors` envuelve el enrutador. Cuando ninguna ruta coincide, responde el mismo código en JSON y conserva la cabecera `Allow`.

---

## D-05 · `cierre_diario` responde ORA-01086 en vez del error de negocio

**Descripción:** `pkg_mantenimiento.cierre_diario` validaba el parámetro antes de crear el `SAVEPOINT sp_cierre`. Con un día nulo lanzaba `-20003`, el manejador de errores hacía `ROLLBACK TO SAVEPOINT sp_cierre` y, como el savepoint aún no existía, Oracle respondía `ORA-01086`. La aplicación recibía un error técnico que no está en el catálogo. `pkg_enlaces.importar_lote` tenía el mismo orden.

**Resultado esperado:** `ORA-20003: falta el día a cerrar`.

**Resultado obtenido:** `ORA-01086: savepoint 'SP_CIERRE' never established in this session or is invalid`.

**Severidad:** Media. No daña datos, pero rompe el contrato de errores con la aplicación.

**Prueba que lo detecta:** `pkg_pruebas.cierre_exige_dia`.

```
FALLA  cierre_exige_dia: ORA-01086: savepoint 'SP_CIERRE' never established in this session or is invalid
pruebas PL/SQL: 33 ejecutadas, 1 fallidas
```

**Corrección:** el `SAVEPOINT` pasa a ser la primera sentencia de los dos procedimientos (commit `fix: crea el SAVEPOINT antes de validar en cierre_diario e importar_lote`).

## D-06 · La importación entra en pánico con una fila CSV mal formada

**Descripción:** `importacion.LeerCSV` pedía la posición de la fila (`FieldPos`) antes de revisar si la lectura había fallado. Con una comilla sin cerrar, la biblioteca `encoding/csv` no devuelve campos y `FieldPos` entra en pánico: el proceso de importación se caía en vez de informar la línea.

**Resultado esperado:** la fila aparece como rechazada con su número de línea y la lectura continúa.

**Resultado obtenido:** `panic: out of range index passed to FieldPos`.

**Severidad:** Media. Un archivo mal exportado tumbaba el proceso por lotes.

**Prueba que lo detecta:** `TestLeerCSVRechazaComillasMalCerradas` (`internal/importacion/importacion_test.go`).

**Corrección:** `FieldPos` se llama solo después de una lectura correcta.

## D-07 · Los comandos no revisan errores de escritura

**Descripción:** `golangci-lint` reportó cinco observaciones en `cmd/carga`, `cmd/lote` y `cmd/migrar`: cuatro de `errcheck` por llamadas a `fmt.Fprintf` sin revisar el error y una de `staticcheck` (ST1023) por un tipo redundante.

**Severidad:** Baja. No cambia el comportamiento, pero el pipeline exige cero observaciones.

**Cómo se detectó:** análisis estático, antes del primer push.

**Corrección:** las escrituras se centralizan en una función `escribir` (commit `fix: corrige las observaciones de golangci-lint en los comandos`).

## D-08 · El pipeline renombró el check obligatorio

**Descripción:** al ampliar el pipeline, el job `Verificar código` pasó a llamarse `Verificar código y base de datos`. La protección de `develop` y `main` exige un check con el nombre original: con el nombre nuevo el check nunca se reportaba y ningún pull request se habría podido fusionar.

**Severidad:** Media. Bloqueaba la integración.

**Cómo se detectó:** GitHub rechazó el push a `develop` con `Required status check "Verificar código" is expected`.

**Corrección:** el job conserva su nombre y un comentario explica por qué (commit `ci: conserva el nombre del check obligatorio "Verificar código"`).

## D-09 · Funciones nuevas con complejidad alta

**Descripción:** la medición de complejidad ciclomática del código nuevo mostró `Aplicar` y `medirClics` con 10, `ejecutar` (migrar) y `medirImportacion` con 9, e `importar` y `LeerCSV` con 8. El Consolidado 2 había dejado el máximo en 6.

**Severidad:** Baja. Funcionan y están probadas, pero son las más difíciles de modificar.

**Cómo se detectó:** métrica de complejidad, al preparar el cuadro comparativo.

**Corrección:** Extract Function en las seis; la máxima baja a 7 (commit `refactor: reduce la complejidad del runner, la importación y los comandos`).
