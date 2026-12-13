-- V005: operaciones en línea sobre los enlaces.
--
-- Estos procedimientos no hacen COMMIT: participan en la transacción de quien
-- los llama. La aplicación confirma cada operación suelta y agrupa las
-- importaciones masivas en una transacción propia.
CREATE OR REPLACE PACKAGE pkg_enlaces AS
    c_url_maxima     CONSTANT PLS_INTEGER := 2048;
    c_lote_maximo    CONSTANT PLS_INTEGER := 50000;
    c_pagina_maxima  CONSTANT PLS_INTEGER := 100;

    -- Guarda un enlace nuevo y devuelve su id.
    -- Lanza -20001 si el código ya existe y -20003 si un dato no es válido.
    PROCEDURE crear(
        p_codigo      IN  VARCHAR2,
        p_url         IN  VARCHAR2,
        p_creado_en   IN  TIMESTAMP WITH TIME ZONE,
        p_expira_en   IN  TIMESTAMP WITH TIME ZONE,
        p_token_hash  IN  VARCHAR2,
        p_id          OUT NUMBER
    );

    -- Suma un clic, lo anota para el cierre diario y devuelve el enlace ya
    -- actualizado (mismas columnas que buscar). El contador y la bitácora de
    -- clics cambian juntos o no cambian.
    -- Lanza -20002 si el código no existe y -20004 si el enlace ya venció.
    PROCEDURE registrar_clic(
        p_codigo  IN  VARCHAR2,
        p_ahora   IN  TIMESTAMP WITH TIME ZONE,
        p_enlace  OUT SYS_REFCURSOR
    );

    -- Borra el enlace y sus clics. Lanza -20002 si el código no existe.
    PROCEDURE eliminar(p_codigo IN VARCHAR2);

    -- Inserta de una vez un lote de enlaces recibido como arreglo JSON:
    --   [{"codigo": "...", "url": "...", "creado_en": "2026-12-13T10:00:00.000000+00:00",
    --     "expira_en": null, "token_hash": null}, ...]
    -- Las filas inválidas o repetidas se cuentan en p_rechazados y no impiden
    -- guardar las demás. p_lote_id es de entrada y salida: si llega NULL se
    -- asigna el siguiente número de lote; si llega con valor, se reutiliza para
    -- enviar un mismo lote en varios trozos.
    -- Lanza -20005 si el JSON no se puede leer, está vacío o supera el máximo.
    PROCEDURE importar_lote(
        p_enlaces     IN     CLOB,
        p_lote_id     IN OUT NUMBER,
        p_insertados  OUT    NUMBER,
        p_rechazados  OUT    NUMBER
    );

    -- Devuelve el enlace en un cursor de cero o una fila.
    -- Columnas: codigo, url, clics, creado_en, expira_en, token_hash.
    FUNCTION buscar(p_codigo IN VARCHAR2) RETURN SYS_REFCURSOR;

    -- Página de enlaces, del más reciente al más antiguo (mismas columnas que
    -- buscar). Lanza -20003 si la página es menor a 1 o el tamaño no está
    -- entre 1 y 100.
    FUNCTION listar(p_pagina IN PLS_INTEGER, p_tamano IN PLS_INTEGER) RETURN SYS_REFCURSOR;

    -- Total de enlaces, para calcular cuántas páginas hay.
    FUNCTION contar RETURN NUMBER;
END pkg_enlaces;
/

CREATE OR REPLACE PACKAGE BODY pkg_enlaces AS

    c_formato_fecha  CONSTANT VARCHAR2(40) := 'YYYY-MM-DD"T"HH24:MI:SS.FF6TZH:TZM';

    TYPE t_codigos  IS TABLE OF enlaces.codigo%TYPE;
    TYPE t_urls     IS TABLE OF enlaces.url%TYPE;
    TYPE t_fechas   IS TABLE OF VARCHAR2(40);
    TYPE t_hashes   IS TABLE OF enlaces.token_hash%TYPE;

    -- ORA-02290: se violó una restricción CHECK.
    e_restriccion  EXCEPTION;
    PRAGMA EXCEPTION_INIT(e_restriccion, -2290);
    -- ORA-24381: una o más filas de un FORALL ... SAVE EXCEPTIONS fallaron.
    e_filas_rechazadas  EXCEPTION;
    PRAGMA EXCEPTION_INIT(e_filas_rechazadas, -24381);

    PROCEDURE crear(
        p_codigo      IN  VARCHAR2,
        p_url         IN  VARCHAR2,
        p_creado_en   IN  TIMESTAMP WITH TIME ZONE,
        p_expira_en   IN  TIMESTAMP WITH TIME ZONE,
        p_token_hash  IN  VARCHAR2,
        p_id          OUT NUMBER
    ) IS
    BEGIN
        IF p_codigo IS NULL OR p_url IS NULL OR p_creado_en IS NULL THEN
            pkg_errores.lanzar(pkg_errores.c_dato_invalido, 'código, URL y fecha de creación son obligatorios');
        END IF;
        IF LENGTH(p_url) > c_url_maxima THEN
            pkg_errores.lanzar(pkg_errores.c_dato_invalido,
                'la URL supera los ' || c_url_maxima || ' caracteres');
        END IF;

        INSERT INTO enlaces (codigo, url, creado_en, expira_en, token_hash)
        VALUES (p_codigo, p_url, p_creado_en, p_expira_en, p_token_hash)
        RETURNING id INTO p_id;
    EXCEPTION
        WHEN DUP_VAL_ON_INDEX THEN
            pkg_errores.lanzar(pkg_errores.c_codigo_duplicado, 'el código ' || p_codigo || ' ya existe');
        WHEN e_restriccion THEN
            pkg_errores.lanzar(pkg_errores.c_dato_invalido, 'el enlace no cumple las reglas: ' || SQLERRM);
    END crear;

    PROCEDURE registrar_clic(
        p_codigo  IN  VARCHAR2,
        p_ahora   IN  TIMESTAMP WITH TIME ZONE,
        p_enlace  OUT SYS_REFCURSOR
    ) IS
        v_ahora   TIMESTAMP WITH TIME ZONE := NVL(p_ahora, SYSTIMESTAMP);
        v_id      enlaces.id%TYPE;
        v_existe  PLS_INTEGER;
    BEGIN
        -- Un solo UPDATE: Oracle bloquea la fila, así dos visitas simultáneas
        -- no pierden clics, y un enlace vencido no se llega a tocar.
        UPDATE enlaces
           SET clics = clics + 1
         WHERE codigo = p_codigo AND (expira_en IS NULL OR expira_en > v_ahora)
        RETURNING id INTO v_id;

        IF SQL%ROWCOUNT = 0 THEN
            SELECT COUNT(*) INTO v_existe FROM enlaces WHERE codigo = p_codigo;
            IF v_existe = 0 THEN
                pkg_errores.lanzar(pkg_errores.c_no_encontrado, 'no existe el enlace ' || p_codigo);
            END IF;
            pkg_errores.lanzar(pkg_errores.c_expirado, 'el enlace ' || p_codigo || ' expiró');
        END IF;

        INSERT INTO clics (enlace_id, ocurrido_en) VALUES (v_id, v_ahora);

        OPEN p_enlace FOR
            SELECT codigo, url, clics, creado_en, expira_en, token_hash
              FROM enlaces
             WHERE id = v_id;
    END registrar_clic;

    PROCEDURE eliminar(p_codigo IN VARCHAR2) IS
    BEGIN
        DELETE FROM enlaces WHERE codigo = p_codigo;
        IF SQL%ROWCOUNT = 0 THEN
            pkg_errores.lanzar(pkg_errores.c_no_encontrado, 'no existe el enlace ' || p_codigo);
        END IF;
        pkg_mantenimiento.auditar('ELIMINAR', p_codigo, 1, NULL);
    END eliminar;

    PROCEDURE importar_lote(
        p_enlaces     IN     CLOB,
        p_lote_id     IN OUT NUMBER,
        p_insertados  OUT    NUMBER,
        p_rechazados  OUT    NUMBER
    ) IS
        v_codigos  t_codigos;
        v_urls     t_urls;
        v_creados  t_fechas;
        v_expiran  t_fechas;
        v_hashes   t_hashes;
        v_detalle  VARCHAR2(1000);
        v_fila     PLS_INTEGER;
    BEGIN
        -- Va primero porque el manejador de errores vuelve a este punto.
        SAVEPOINT sp_lote;
        p_insertados := 0;
        p_rechazados := 0;

        -- 1. Lee todo el JSON a colecciones en memoria, en una sola consulta.
        BEGIN
            SELECT codigo, url, creado_en, expira_en, token_hash
              BULK COLLECT INTO v_codigos, v_urls, v_creados, v_expiran, v_hashes
              FROM JSON_TABLE(p_enlaces, '$[*]' ERROR ON ERROR
                   COLUMNS (
                       codigo      VARCHAR2(30 CHAR)   PATH '$.codigo',
                       url         VARCHAR2(2048 CHAR) PATH '$.url',
                       creado_en   VARCHAR2(40)        PATH '$.creado_en',
                       expira_en   VARCHAR2(40)        PATH '$.expira_en',
                       token_hash  VARCHAR2(64 CHAR)   PATH '$.token_hash'
                   ));
        EXCEPTION
            WHEN OTHERS THEN
                pkg_errores.lanzar(pkg_errores.c_lote_invalido, 'el lote no es un arreglo JSON válido: ' || SQLERRM);
        END;

        IF v_codigos.COUNT = 0 THEN
            pkg_errores.lanzar(pkg_errores.c_lote_invalido, 'el lote está vacío');
        END IF;
        IF v_codigos.COUNT > c_lote_maximo THEN
            pkg_errores.lanzar(pkg_errores.c_lote_invalido,
                'el lote tiene ' || v_codigos.COUNT || ' enlaces y el máximo es ' || c_lote_maximo);
        END IF;

        IF p_lote_id IS NULL THEN
            p_lote_id := seq_lotes.NEXTVAL;
        END IF;

        -- 2. Inserta todas las filas en una sola ida al motor. SAVE EXCEPTIONS
        --    aparta las que fallan (código repetido, URL inválida, fecha mal
        --    escrita) y sigue con las demás.
        BEGIN
            FORALL i IN 1 .. v_codigos.COUNT SAVE EXCEPTIONS
                INSERT INTO enlaces (codigo, url, creado_en, expira_en, token_hash, lote_id)
                VALUES (v_codigos(i), v_urls(i),
                        TO_TIMESTAMP_TZ(v_creados(i), c_formato_fecha),
                        TO_TIMESTAMP_TZ(v_expiran(i), c_formato_fecha),
                        v_hashes(i), p_lote_id);
        EXCEPTION
            WHEN e_filas_rechazadas THEN
                p_rechazados := SQL%BULK_EXCEPTIONS.COUNT;
                -- Deja en la bitácora las primeras filas rechazadas y su motivo.
                FOR j IN 1 .. LEAST(p_rechazados, 5) LOOP
                    v_fila := SQL%BULK_EXCEPTIONS(j).ERROR_INDEX;
                    v_detalle := SUBSTR(v_detalle || 'fila ' || v_fila || ' (' || v_codigos(v_fila) || '): ORA-'
                        || LPAD(SQL%BULK_EXCEPTIONS(j).ERROR_CODE, 5, '0') || '; ', 1, 1000);
                END LOOP;
        END;
        p_insertados := v_codigos.COUNT - p_rechazados;

        pkg_mantenimiento.auditar('IMPORTAR_LOTE', NULL, p_insertados,
            'lote ' || p_lote_id || ': ' || p_rechazados || ' rechazados. ' || v_detalle);
    EXCEPTION
        WHEN pkg_errores.e_lote_invalido THEN
            RAISE;
        WHEN OTHERS THEN
            -- Fallo inesperado: se deshace solo lo que insertó este lote.
            ROLLBACK TO SAVEPOINT sp_lote;
            p_insertados := 0;
            pkg_mantenimiento.auditar('IMPORTAR_FALLIDO', NULL, 0, 'lote ' || p_lote_id || ': ' || SQLERRM);
            pkg_errores.lanzar(pkg_errores.c_proceso_fallido, 'no se pudo importar el lote: ' || SQLERRM);
    END importar_lote;

    FUNCTION buscar(p_codigo IN VARCHAR2) RETURN SYS_REFCURSOR IS
        v_cursor  SYS_REFCURSOR;
    BEGIN
        OPEN v_cursor FOR
            SELECT codigo, url, clics, creado_en, expira_en, token_hash
              FROM enlaces
             WHERE codigo = p_codigo;
        RETURN v_cursor;
    END buscar;

    FUNCTION listar(p_pagina IN PLS_INTEGER, p_tamano IN PLS_INTEGER) RETURN SYS_REFCURSOR IS
        v_cursor  SYS_REFCURSOR;
        v_saltar  NUMBER;
    BEGIN
        IF p_pagina IS NULL OR p_pagina < 1 THEN
            pkg_errores.lanzar(pkg_errores.c_dato_invalido, 'la página debe ser 1 o mayor');
        END IF;
        IF p_tamano IS NULL OR p_tamano NOT BETWEEN 1 AND c_pagina_maxima THEN
            pkg_errores.lanzar(pkg_errores.c_dato_invalido,
                'el tamaño de página debe estar entre 1 y ' || c_pagina_maxima);
        END IF;

        v_saltar := (p_pagina - 1) * p_tamano;
        OPEN v_cursor FOR
            SELECT codigo, url, clics, creado_en, expira_en, token_hash
              FROM enlaces
             ORDER BY creado_en DESC, id DESC
            OFFSET v_saltar ROWS FETCH NEXT p_tamano ROWS ONLY;
        RETURN v_cursor;
    END listar;

    FUNCTION contar RETURN NUMBER IS
        v_total  NUMBER;
    BEGIN
        SELECT COUNT(*) INTO v_total FROM enlaces;
        RETURN v_total;
    END contar;

END pkg_enlaces;
/
