-- Pruebas automatizadas de los paquetes PL/SQL.
--
-- Cada prueba es un procedimiento público, así se puede ejecutar sola:
--     EXEC pkg_pruebas.clic_suma_y_registra
-- y pkg_pruebas.ejecutar las corre todas y devuelve el reporte.
--
-- Los datos de prueba usan códigos que empiezan con "tst_" y fechas de los años
-- 2000 y 2001, para no tocar datos reales: los procesos batch reciben la fecha
-- como parámetro y solo ven esos registros.
CREATE OR REPLACE PACKAGE pkg_pruebas AS
    -- Corre todas las pruebas. p_reporte trae una línea por prueba.
    PROCEDURE ejecutar(p_total OUT NUMBER, p_fallidas OUT NUMBER, p_reporte OUT CLOB);

    -- pkg_enlaces.crear
    PROCEDURE crear_guarda_y_devuelve_id;
    PROCEDURE crear_rechaza_codigo_duplicado;
    PROCEDURE crear_rechaza_url_invalida;
    PROCEDURE crear_rechaza_expira_antes;
    PROCEDURE crear_limite_de_url;
    PROCEDURE crear_exige_datos;
    -- pkg_enlaces.registrar_clic
    PROCEDURE clic_suma_y_registra;
    PROCEDURE clic_no_encontrado;
    PROCEDURE clic_expirado_no_suma;
    PROCEDURE clic_justo_al_expirar;
    -- pkg_enlaces.eliminar
    PROCEDURE eliminar_borra_en_cascada;
    PROCEDURE eliminar_no_encontrado;
    -- pkg_enlaces.importar_lote
    PROCEDURE importar_lote_valido;
    PROCEDURE importar_reutiliza_lote;
    PROCEDURE importar_aparta_rechazados;
    PROCEDURE importar_json_invalido;
    PROCEDURE importar_lote_vacio;
    PROCEDURE importar_se_puede_deshacer;
    -- pkg_enlaces.buscar, listar y contar
    PROCEDURE buscar_sin_resultado;
    PROCEDURE listar_pagina_en_orden;
    PROCEDURE listar_rechaza_parametros;
    PROCEDURE contar_cuenta_todo;
    -- pkg_mantenimiento
    PROCEDURE auditar_sobrevive_al_rollback;
    PROCEDURE purga_respeta_retencion;
    PROCEDURE purga_por_lotes;
    PROCEDURE purga_rechaza_parametros;
    PROCEDURE cierre_consolida;
    PROCEDURE cierre_es_repetible;
    PROCEDURE cierre_exige_dia;
    PROCEDURE cierre_revierte_si_falla;
    PROCEDURE clics_del_dia_suma_todo;
    PROCEDURE clics_del_dia_no_encontrado;
    PROCEDURE top_del_dia_ordena;
END pkg_pruebas;
/

CREATE OR REPLACE PACKAGE BODY pkg_pruebas AS

    c_url     CONSTANT VARCHAR2(40) := 'https://example.com/articulo';
    c_creado  CONSTANT TIMESTAMP WITH TIME ZONE := TIMESTAMP '2000-01-01 00:00:00 +00:00';
    c_dia     CONSTANT DATE := DATE '2001-03-03';
    c_mediodia CONSTANT TIMESTAMP WITH TIME ZONE := TIMESTAMP '2001-03-03 12:00:00 +00:00';

    -- ---------------------------------------------------------------- utilidades

    PROCEDURE fallar(p_mensaje IN VARCHAR2) IS
    BEGIN
        RAISE_APPLICATION_ERROR(-20999, p_mensaje);
    END fallar;

    PROCEDURE afirmar(p_condicion IN BOOLEAN, p_mensaje IN VARCHAR2) IS
    BEGIN
        IF p_condicion IS NULL OR NOT p_condicion THEN
            fallar(p_mensaje);
        END IF;
    END afirmar;

    PROCEDURE igual(p_obtenido IN NUMBER, p_esperado IN NUMBER, p_que IN VARCHAR2) IS
    BEGIN
        afirmar(p_obtenido = p_esperado, p_que || ': se obtuvo ' || NVL(TO_CHAR(p_obtenido), 'NULL')
            || ' y se esperaba ' || p_esperado);
    END igual;

    -- Borra lo que dejan las pruebas. Los clics y estadísticas se van en cascada.
    PROCEDURE limpiar IS
    BEGIN
        ROLLBACK;
        DELETE FROM enlaces WHERE codigo LIKE 'tst\_%' ESCAPE '\';
        -- La purga y el cierre no anotan códigos: se reconocen por las fechas
        -- de prueba (años 2000 a 2009) que quedan en el detalle.
        DELETE FROM auditoria WHERE codigo LIKE 'tst\_%' ESCAPE '\'
            OR detalle LIKE '%tst\_%' ESCAPE '\' OR detalle LIKE '%200_-__-__%';
        COMMIT;
    END limpiar;

    FUNCTION nuevo(p_codigo IN VARCHAR2, p_expira IN TIMESTAMP WITH TIME ZONE DEFAULT NULL) RETURN NUMBER IS
        v_id  NUMBER;
    BEGIN
        pkg_enlaces.crear(p_codigo, c_url, c_creado, p_expira, NULL, v_id);
        RETURN v_id;
    END nuevo;

    -- Registra p_veces clics en el instante indicado y cierra el cursor devuelto.
    PROCEDURE visitar(p_codigo IN VARCHAR2, p_ahora IN TIMESTAMP WITH TIME ZONE, p_veces IN PLS_INTEGER DEFAULT 1) IS
        v_cursor  SYS_REFCURSOR;
    BEGIN
        FOR i IN 1 .. p_veces LOOP
            pkg_enlaces.registrar_clic(p_codigo, p_ahora, v_cursor);
            CLOSE v_cursor;
        END LOOP;
    END visitar;

    FUNCTION clics_de(p_codigo IN VARCHAR2) RETURN NUMBER IS
        v_clics  NUMBER;
    BEGIN
        SELECT clics INTO v_clics FROM enlaces WHERE codigo = p_codigo;
        RETURN v_clics;
    END clics_de;

    FUNCTION existentes(p_patron IN VARCHAR2) RETURN NUMBER IS
        v_total  NUMBER;
    BEGIN
        SELECT COUNT(*) INTO v_total FROM enlaces WHERE codigo LIKE p_patron ESCAPE '\';
        RETURN v_total;
    END existentes;

    FUNCTION auditados(p_operacion IN VARCHAR2, p_detalle IN VARCHAR2) RETURN NUMBER IS
        v_total  NUMBER;
    BEGIN
        SELECT COUNT(*) INTO v_total FROM auditoria
         WHERE operacion = p_operacion
           AND (detalle LIKE p_detalle ESCAPE '\' OR codigo LIKE p_detalle ESCAPE '\');
        RETURN v_total;
    END auditados;

    -- ---------------------------------------------------------------- crear

    PROCEDURE crear_guarda_y_devuelve_id IS
        v_id     NUMBER;
        v_clics  NUMBER;
    BEGIN
        v_id := nuevo('tst_crear');
        afirmar(v_id > 0, 'crear debe devolver el id generado');
        SELECT clics INTO v_clics FROM enlaces WHERE id = v_id AND codigo = 'tst_crear' AND token_hash IS NULL;
        igual(v_clics, 0, 'clics iniciales');
    END crear_guarda_y_devuelve_id;

    PROCEDURE crear_rechaza_codigo_duplicado IS
        v_id  NUMBER;
    BEGIN
        v_id := nuevo('tst_dup');
        BEGIN
            v_id := nuevo('tst_dup');
            fallar('se esperaba -20001 por código duplicado');
        EXCEPTION
            WHEN pkg_errores.e_codigo_duplicado THEN NULL;
        END;
        igual(existentes('tst\_dup'), 1, 'enlaces con el código repetido');
    END crear_rechaza_codigo_duplicado;

    PROCEDURE crear_rechaza_url_invalida IS
        v_id  NUMBER;
    BEGIN
        pkg_enlaces.crear('tst_url', 'ftp://example.com/archivo', c_creado, NULL, NULL, v_id);
        fallar('se esperaba -20003 por URL que no es http ni https');
    EXCEPTION
        WHEN pkg_errores.e_dato_invalido THEN
            igual(existentes('tst\_url'), 0, 'enlaces guardados con URL inválida');
    END crear_rechaza_url_invalida;

    PROCEDURE crear_rechaza_expira_antes IS
        v_id  NUMBER;
    BEGIN
        pkg_enlaces.crear('tst_exp', c_url, c_creado, c_creado, NULL, v_id);
        fallar('se esperaba -20003: no puede expirar en el mismo instante en que se crea');
    EXCEPTION
        WHEN pkg_errores.e_dato_invalido THEN NULL;
    END crear_rechaza_expira_antes;

    PROCEDURE crear_limite_de_url IS
        v_id    NUMBER;
        v_base  VARCHAR2(20) := 'https://example.com/';
    BEGIN
        -- Borde: exactamente 2048 caracteres se acepta, 2049 no.
        pkg_enlaces.crear('tst_url_max', RPAD(v_base, 2048, 'a'), c_creado, NULL, NULL, v_id);
        afirmar(v_id > 0, 'una URL de 2048 caracteres debe aceptarse');
        BEGIN
            pkg_enlaces.crear('tst_url_larga', RPAD(v_base, 2049, 'a'), c_creado, NULL, NULL, v_id);
            fallar('se esperaba -20003 por URL de 2049 caracteres');
        EXCEPTION
            WHEN pkg_errores.e_dato_invalido THEN NULL;
        END;
    END crear_limite_de_url;

    PROCEDURE crear_exige_datos IS
        v_id  NUMBER;
    BEGIN
        pkg_enlaces.crear('tst_nulo', NULL, c_creado, NULL, NULL, v_id);
        fallar('se esperaba -20003 por URL nula');
    EXCEPTION
        WHEN pkg_errores.e_dato_invalido THEN NULL;
    END crear_exige_datos;

    -- ---------------------------------------------------------------- registrar_clic

    PROCEDURE clic_suma_y_registra IS
        v_id       NUMBER;
        v_cursor   SYS_REFCURSOR;
        v_codigo   enlaces.codigo%TYPE;
        v_url      enlaces.url%TYPE;
        v_clics    NUMBER;
        v_creado   TIMESTAMP WITH TIME ZONE;
        v_expira   TIMESTAMP WITH TIME ZONE;
        v_hash     enlaces.token_hash%TYPE;
        v_filas    NUMBER;
    BEGIN
        v_id := nuevo('tst_clic');
        visitar('tst_clic', c_mediodia);
        pkg_enlaces.registrar_clic('tst_clic', c_mediodia, v_cursor);
        FETCH v_cursor INTO v_codigo, v_url, v_clics, v_creado, v_expira, v_hash;
        CLOSE v_cursor;

        igual(v_clics, 2, 'clics devueltos en el cursor');
        afirmar(v_url = c_url, 'el cursor debe devolver la URL de destino');
        SELECT COUNT(*) INTO v_filas FROM clics WHERE enlace_id = v_id AND consolidado = 'N';
        igual(v_filas, 2, 'filas en la bitácora de clics');
    END clic_suma_y_registra;

    PROCEDURE clic_no_encontrado IS
    BEGIN
        visitar('tst_no_existe', c_mediodia);
        fallar('se esperaba -20002');
    EXCEPTION
        WHEN pkg_errores.e_no_encontrado THEN NULL;
    END clic_no_encontrado;

    PROCEDURE clic_expirado_no_suma IS
        v_id     NUMBER;
        v_filas  NUMBER;
    BEGIN
        v_id := nuevo('tst_vencido', TIMESTAMP '2000-06-01 00:00:00 +00:00');
        BEGIN
            visitar('tst_vencido', c_mediodia);
            fallar('se esperaba -20004 por enlace vencido');
        EXCEPTION
            WHEN pkg_errores.e_expirado THEN NULL;
        END;
        igual(clics_de('tst_vencido'), 0, 'clics de un enlace vencido');
        SELECT COUNT(*) INTO v_filas FROM clics WHERE enlace_id = v_id;
        igual(v_filas, 0, 'bitácora de un enlace vencido');
    END clic_expirado_no_suma;

    PROCEDURE clic_justo_al_expirar IS
        v_id  NUMBER;
    BEGIN
        -- Borde: un microsegundo antes aún redirige; en el instante exacto, ya no.
        v_id := nuevo('tst_borde', c_mediodia);
        visitar('tst_borde', c_mediodia - INTERVAL '0.000001' SECOND);
        igual(clics_de('tst_borde'), 1, 'clics un microsegundo antes de vencer');
        BEGIN
            visitar('tst_borde', c_mediodia);
            fallar('se esperaba -20004 en el instante exacto de expiración');
        EXCEPTION
            WHEN pkg_errores.e_expirado THEN NULL;
        END;
    END clic_justo_al_expirar;

    -- ---------------------------------------------------------------- eliminar

    PROCEDURE eliminar_borra_en_cascada IS
        v_id     NUMBER;
        v_filas  NUMBER;
    BEGIN
        v_id := nuevo('tst_borrar');
        visitar('tst_borrar', c_mediodia, 3);
        pkg_enlaces.eliminar('tst_borrar');

        igual(existentes('tst\_borrar'), 0, 'enlaces tras eliminar');
        SELECT COUNT(*) INTO v_filas FROM clics WHERE enlace_id = v_id;
        igual(v_filas, 0, 'clics huérfanos tras eliminar');
        igual(auditados('ELIMINAR', 'tst\_borrar'), 1, 'filas de auditoría de la eliminación');
    END eliminar_borra_en_cascada;

    PROCEDURE eliminar_no_encontrado IS
    BEGIN
        pkg_enlaces.eliminar('tst_no_existe');
        fallar('se esperaba -20002');
    EXCEPTION
        WHEN pkg_errores.e_no_encontrado THEN NULL;
    END eliminar_no_encontrado;

    -- ---------------------------------------------------------------- importar_lote

    FUNCTION fila_json(p_codigo IN VARCHAR2, p_url IN VARCHAR2 DEFAULT c_url) RETURN VARCHAR2 IS
    BEGIN
        RETURN '{"codigo":"' || p_codigo || '","url":"' || p_url
            || '","creado_en":"2000-01-01T00:00:00.000000+00:00","expira_en":null,"token_hash":null}';
    END fila_json;

    PROCEDURE importar_lote_valido IS
        v_lote        NUMBER;
        v_insertados  NUMBER;
        v_rechazados  NUMBER;
        v_con_lote    NUMBER;
    BEGIN
        pkg_enlaces.importar_lote(
            '[' || fila_json('tst_imp_1') || ',' || fila_json('tst_imp_2') || ',' || fila_json('tst_imp_3') || ']',
            v_lote, v_insertados, v_rechazados);

        igual(v_insertados, 3, 'insertados');
        igual(v_rechazados, 0, 'rechazados');
        afirmar(v_lote > 0, 'p_lote_id debe salir con el número asignado');
        SELECT COUNT(*) INTO v_con_lote FROM enlaces WHERE lote_id = v_lote AND codigo LIKE 'tst\_imp\_%' ESCAPE '\';
        igual(v_con_lote, 3, 'enlaces marcados con el lote');
    END importar_lote_valido;

    PROCEDURE importar_reutiliza_lote IS
        v_lote        NUMBER;
        v_primero     NUMBER;
        v_insertados  NUMBER;
        v_rechazados  NUMBER;
    BEGIN
        pkg_enlaces.importar_lote('[' || fila_json('tst_trozo_1') || ']', v_lote, v_insertados, v_rechazados);
        v_primero := v_lote;
        pkg_enlaces.importar_lote('[' || fila_json('tst_trozo_2') || ']', v_lote, v_insertados, v_rechazados);
        igual(v_lote, v_primero, 'el segundo trozo debe conservar el número de lote');
    END importar_reutiliza_lote;

    PROCEDURE importar_aparta_rechazados IS
        v_lote        NUMBER;
        v_insertados  NUMBER;
        v_rechazados  NUMBER;
        v_id          NUMBER;
    BEGIN
        v_id := nuevo('tst_ya_existe');
        pkg_enlaces.importar_lote(
            '[' || fila_json('tst_bueno') || ',' || fila_json('tst_ya_existe') || ','
                || fila_json('tst_mala_url', 'sin-esquema') || ']',
            v_lote, v_insertados, v_rechazados);

        igual(v_insertados, 1, 'insertados');
        igual(v_rechazados, 2, 'rechazados');
        igual(existentes('tst\_bueno'), 1, 'la fila válida debe guardarse');
        igual(existentes('tst\_mala\_url'), 0, 'la fila con URL inválida no debe guardarse');
        igual(auditados('IMPORTAR_LOTE', '%fila 2 (tst\_ya\_existe): ORA-00001%'), 1,
            'la auditoría debe anotar la fila repetida y su motivo');
    END importar_aparta_rechazados;

    PROCEDURE importar_json_invalido IS
        v_lote        NUMBER;
        v_insertados  NUMBER;
        v_rechazados  NUMBER;
    BEGIN
        pkg_enlaces.importar_lote('[{"codigo": "tst_roto"', v_lote, v_insertados, v_rechazados);
        fallar('se esperaba -20005 por JSON mal formado');
    EXCEPTION
        WHEN pkg_errores.e_lote_invalido THEN NULL;
    END importar_json_invalido;

    PROCEDURE importar_lote_vacio IS
        v_lote        NUMBER;
        v_insertados  NUMBER;
        v_rechazados  NUMBER;
    BEGIN
        pkg_enlaces.importar_lote('[]', v_lote, v_insertados, v_rechazados);
        fallar('se esperaba -20005 por lote vacío');
    EXCEPTION
        WHEN pkg_errores.e_lote_invalido THEN
            afirmar(v_lote IS NULL, 'un lote rechazado no debe consumir número de lote');
    END importar_lote_vacio;

    PROCEDURE importar_se_puede_deshacer IS
        v_lote        NUMBER;
        v_insertados  NUMBER;
        v_rechazados  NUMBER;
    BEGIN
        -- importar_lote no confirma: quien llama decide. Tras un ROLLBACK no
        -- debe quedar ninguna fila del lote.
        pkg_enlaces.importar_lote('[' || fila_json('tst_rb_1') || ',' || fila_json('tst_rb_2') || ']',
            v_lote, v_insertados, v_rechazados);
        igual(existentes('tst\_rb\_%'), 2, 'filas visibles antes del ROLLBACK');
        ROLLBACK;
        igual(existentes('tst\_rb\_%'), 0, 'filas tras el ROLLBACK');
    END importar_se_puede_deshacer;

    -- ---------------------------------------------------------------- buscar, listar, contar

    PROCEDURE buscar_sin_resultado IS
        v_cursor  SYS_REFCURSOR;
        v_codigo  enlaces.codigo%TYPE;
        v_url     enlaces.url%TYPE;
        v_clics   NUMBER;
        v_creado  TIMESTAMP WITH TIME ZONE;
        v_expira  TIMESTAMP WITH TIME ZONE;
        v_hash    enlaces.token_hash%TYPE;
    BEGIN
        v_cursor := pkg_enlaces.buscar('tst_no_existe');
        FETCH v_cursor INTO v_codigo, v_url, v_clics, v_creado, v_expira, v_hash;
        afirmar(v_cursor%NOTFOUND, 'buscar un código inexistente debe devolver un cursor vacío');
        CLOSE v_cursor;
    END buscar_sin_resultado;

    PROCEDURE listar_pagina_en_orden IS
        v_cursor  SYS_REFCURSOR;
        v_codigo  enlaces.codigo%TYPE;
        v_url     enlaces.url%TYPE;
        v_clics   NUMBER;
        v_creado  TIMESTAMP WITH TIME ZONE;
        v_expira  TIMESTAMP WITH TIME ZONE;
        v_hash    enlaces.token_hash%TYPE;
        v_id      NUMBER;
        v_leidos  PLS_INTEGER := 0;
    BEGIN
        -- Cinco enlaces con fecha futura: quedan primeros en el listado, así la
        -- prueba no depende de los datos que ya existan.
        FOR i IN 1 .. 5 LOOP
            pkg_enlaces.crear('tst_lista_' || i, c_url,
                TIMESTAMP '2999-01-01 00:00:00 +00:00' + NUMTODSINTERVAL(i, 'MINUTE'), NULL, NULL, v_id);
        END LOOP;

        v_cursor := pkg_enlaces.listar(1, 2);
        FETCH v_cursor INTO v_codigo, v_url, v_clics, v_creado, v_expira, v_hash;
        afirmar(v_codigo = 'tst_lista_5', 'la página 1 empieza por el más reciente y llegó ' || v_codigo);
        FETCH v_cursor INTO v_codigo, v_url, v_clics, v_creado, v_expira, v_hash;
        afirmar(v_codigo = 'tst_lista_4', 'el segundo de la página 1 debe ser tst_lista_4 y llegó ' || v_codigo);
        FETCH v_cursor INTO v_codigo, v_url, v_clics, v_creado, v_expira, v_hash;
        afirmar(v_cursor%NOTFOUND, 'una página de tamaño 2 no debe traer una tercera fila');
        CLOSE v_cursor;

        v_cursor := pkg_enlaces.listar(3, 2);
        LOOP
            FETCH v_cursor INTO v_codigo, v_url, v_clics, v_creado, v_expira, v_hash;
            EXIT WHEN v_cursor%NOTFOUND OR v_leidos = 1;
            v_leidos := v_leidos + 1;
            afirmar(v_codigo = 'tst_lista_1', 'la página 3 empieza por tst_lista_1 y llegó ' || v_codigo);
        END LOOP;
        CLOSE v_cursor;
        igual(v_leidos, 1, 'filas leídas de la página 3');
    END listar_pagina_en_orden;

    PROCEDURE listar_rechaza_parametros IS
        v_cursor  SYS_REFCURSOR;
    BEGIN
        BEGIN
            v_cursor := pkg_enlaces.listar(0, 10);
            fallar('se esperaba -20003 por página 0');
        EXCEPTION
            WHEN pkg_errores.e_dato_invalido THEN NULL;
        END;
        BEGIN
            v_cursor := pkg_enlaces.listar(1, 101);
            fallar('se esperaba -20003 por tamaño 101');
        EXCEPTION
            WHEN pkg_errores.e_dato_invalido THEN NULL;
        END;
        -- Borde: 100 es el tamaño máximo permitido.
        v_cursor := pkg_enlaces.listar(1, 100);
        CLOSE v_cursor;
    END listar_rechaza_parametros;

    PROCEDURE contar_cuenta_todo IS
        v_antes  NUMBER;
        v_id     NUMBER;
    BEGIN
        v_antes := pkg_enlaces.contar;
        v_id := nuevo('tst_contar_1');
        v_id := nuevo('tst_contar_2');
        igual(pkg_enlaces.contar, v_antes + 2, 'total tras crear dos enlaces');
    END contar_cuenta_todo;

    -- ---------------------------------------------------------------- mantenimiento

    PROCEDURE auditar_sobrevive_al_rollback IS
        v_id  NUMBER;
    BEGIN
        v_id := nuevo('tst_auditoria');
        pkg_mantenimiento.auditar('PRUEBA', 'tst_auditoria', 1, 'tst_ transacción autónoma');
        ROLLBACK;
        igual(existentes('tst\_auditoria'), 0, 'el enlace debe deshacerse con el ROLLBACK');
        igual(auditados('PRUEBA', 'tst\_auditoria'), 1, 'la auditoría debe quedar tras el ROLLBACK');
    END auditar_sobrevive_al_rollback;

    PROCEDURE purga_respeta_retencion IS
        v_id          NUMBER;
        v_eliminados  NUMBER;
    BEGIN
        -- Venció el 10 de enero. El 1 de febrero lleva 22 días vencido.
        v_id := nuevo('tst_purga', TIMESTAMP '2000-01-10 00:00:00 +00:00');
        COMMIT;
        pkg_mantenimiento.purgar_expirados(TIMESTAMP '2000-02-01 00:00:00 +00:00', 30, 100, v_eliminados);
        igual(v_eliminados, 0, 'eliminados con 30 días de retención');
        pkg_mantenimiento.purgar_expirados(TIMESTAMP '2000-02-01 00:00:00 +00:00', 22, 100, v_eliminados);
        igual(v_eliminados, 1, 'eliminados con 22 días de retención');
        igual(existentes('tst\_purga'), 0, 'enlaces vencidos tras la purga');
    END purga_respeta_retencion;

    PROCEDURE purga_por_lotes IS
        v_id          NUMBER;
        v_eliminados  NUMBER;
    BEGIN
        FOR i IN 1 .. 5 LOOP
            v_id := nuevo('tst_lote_' || i, TIMESTAMP '2000-01-10 00:00:00 +00:00');
        END LOOP;
        v_id := nuevo('tst_lote_vigente');
        COMMIT;
        -- Lote de 2: obliga a tres vueltas (2 + 2 + 1).
        pkg_mantenimiento.purgar_expirados(TIMESTAMP '2000-03-01 00:00:00 +00:00', 0, 2, v_eliminados);
        igual(v_eliminados, 5, 'eliminados en lotes de 2');
        igual(existentes('tst\_lote\_vigente'), 1, 'un enlace sin vencimiento no se purga');
        igual(auditados('PURGAR', '%2000-03-01%'), 1, 'filas de auditoría de la purga');
    END purga_por_lotes;

    PROCEDURE purga_rechaza_parametros IS
        v_eliminados  NUMBER;
    BEGIN
        BEGIN
            pkg_mantenimiento.purgar_expirados(c_creado, 0, 0, v_eliminados);
            fallar('se esperaba -20003 por lote 0');
        EXCEPTION
            WHEN pkg_errores.e_dato_invalido THEN NULL;
        END;
        BEGIN
            pkg_mantenimiento.purgar_expirados(c_creado, 0, 10001, v_eliminados);
            fallar('se esperaba -20003 por lote 10001');
        EXCEPTION
            WHEN pkg_errores.e_dato_invalido THEN NULL;
        END;
        BEGIN
            pkg_mantenimiento.purgar_expirados(c_creado, -1, 100, v_eliminados);
            fallar('se esperaba -20003 por retención negativa');
        EXCEPTION
            WHEN pkg_errores.e_dato_invalido THEN NULL;
        END;
    END purga_rechaza_parametros;

    PROCEDURE cierre_consolida IS
        v_a        NUMBER;
        v_b        NUMBER;
        v_enlaces  NUMBER;
        v_clics    NUMBER;
        v_total    NUMBER;
    BEGIN
        v_a := nuevo('tst_cierre_a');
        v_b := nuevo('tst_cierre_b');
        visitar('tst_cierre_a', c_mediodia, 3);
        visitar('tst_cierre_b', c_mediodia, 1);
        -- Un clic del día siguiente no entra en este cierre.
        visitar('tst_cierre_b', c_mediodia + INTERVAL '1' DAY, 1);
        COMMIT;

        pkg_mantenimiento.cierre_diario(c_dia, v_enlaces, v_clics);
        igual(v_enlaces, 2, 'enlaces consolidados');
        igual(v_clics, 4, 'clics consolidados');
        SELECT clics INTO v_total FROM estadisticas_diarias WHERE enlace_id = v_a AND dia = c_dia;
        igual(v_total, 3, 'estadística del enlace A');
        SELECT COUNT(*) INTO v_total FROM clics WHERE enlace_id IN (v_a, v_b) AND consolidado = 'S';
        igual(v_total, 4, 'clics marcados como consolidados');
        SELECT COUNT(*) INTO v_total FROM clics WHERE enlace_id = v_b AND consolidado = 'N';
        igual(v_total, 1, 'clics del día siguiente que siguen pendientes');
    END cierre_consolida;

    PROCEDURE cierre_es_repetible IS
        v_a        NUMBER;
        v_enlaces  NUMBER;
        v_clics    NUMBER;
        v_total    NUMBER;
    BEGIN
        v_a := nuevo('tst_repite');
        visitar('tst_repite', c_mediodia, 2);
        COMMIT;
        pkg_mantenimiento.cierre_diario(c_dia, v_enlaces, v_clics);
        pkg_mantenimiento.cierre_diario(c_dia, v_enlaces, v_clics);
        igual(v_clics, 0, 'clics del segundo cierre sin visitas nuevas');

        visitar('tst_repite', c_mediodia, 1);
        COMMIT;
        pkg_mantenimiento.cierre_diario(c_dia, v_enlaces, v_clics);
        igual(v_clics, 1, 'clics del tercer cierre');
        SELECT clics INTO v_total FROM estadisticas_diarias WHERE enlace_id = v_a AND dia = c_dia;
        igual(v_total, 3, 'la estadística acumula sin duplicar');
    END cierre_es_repetible;

    PROCEDURE cierre_exige_dia IS
        v_enlaces  NUMBER;
        v_clics    NUMBER;
    BEGIN
        pkg_mantenimiento.cierre_diario(NULL, v_enlaces, v_clics);
        fallar('se esperaba -20003 por día nulo');
    EXCEPTION
        WHEN pkg_errores.e_dato_invalido THEN NULL;
    END cierre_exige_dia;

    PROCEDURE cierre_revierte_si_falla IS
        v_a        NUMBER;
        v_enlaces  NUMBER;
        v_clics    NUMBER;
        v_total    NUMBER;
        v_fallo    BOOLEAN := FALSE;
    BEGIN
        v_a := nuevo('tst_falla');
        visitar('tst_falla', c_mediodia, 2);
        COMMIT;
        -- La estadística del día ya está en el máximo de NUMBER(19): al sumarle
        -- los clics nuevos el MERGE falla con ORA-01438 a mitad del cierre.
        INSERT INTO estadisticas_diarias (enlace_id, dia, clics) VALUES (v_a, c_dia, 9999999999999999999);
        COMMIT;
        BEGIN
            pkg_mantenimiento.cierre_diario(c_dia, v_enlaces, v_clics);
        EXCEPTION
            WHEN pkg_errores.e_proceso_fallido THEN
                v_fallo := TRUE;
        END;

        afirmar(v_fallo, 'se esperaba -20006 cuando falla la consolidación');
        SELECT COUNT(*) INTO v_total FROM clics WHERE enlace_id = v_a AND consolidado = 'N';
        igual(v_total, 2, 'clics que deben volver a quedar pendientes');
        SELECT clics INTO v_total FROM estadisticas_diarias WHERE enlace_id = v_a;
        igual(v_total, 9999999999999999999, 'la estadística no debe cambiar si el cierre falla');
        igual(auditados('CIERRE_FALLIDO', '2001-03-03%'), 1, 'auditoría del cierre fallido');
    END cierre_revierte_si_falla;

    PROCEDURE clics_del_dia_suma_todo IS
        v_id       NUMBER;
        v_enlaces  NUMBER;
        v_clics    NUMBER;
    BEGIN
        v_id := nuevo('tst_del_dia');
        visitar('tst_del_dia', c_mediodia, 2);
        COMMIT;
        pkg_mantenimiento.cierre_diario(c_dia, v_enlaces, v_clics);
        visitar('tst_del_dia', c_mediodia, 1);
        igual(pkg_mantenimiento.clics_del_dia('tst_del_dia', c_dia), 3, 'dos consolidados más uno pendiente');
        igual(pkg_mantenimiento.clics_del_dia('tst_del_dia', c_dia + 1), 0, 'clics de un día sin visitas');
    END clics_del_dia_suma_todo;

    PROCEDURE clics_del_dia_no_encontrado IS
        v_total  NUMBER;
    BEGIN
        v_total := pkg_mantenimiento.clics_del_dia('tst_no_existe', c_dia);
        fallar('se esperaba -20002');
    EXCEPTION
        WHEN pkg_errores.e_no_encontrado THEN NULL;
    END clics_del_dia_no_encontrado;

    PROCEDURE top_del_dia_ordena IS
        v_id       NUMBER;
        v_enlaces  NUMBER;
        v_clics    NUMBER;
        v_cursor   SYS_REFCURSOR;
        v_codigo   enlaces.codigo%TYPE;
        v_url      enlaces.url%TYPE;
        v_total    NUMBER;
    BEGIN
        v_id := nuevo('tst_top_poco');
        v_id := nuevo('tst_top_mucho');
        visitar('tst_top_poco', c_mediodia, 1);
        visitar('tst_top_mucho', c_mediodia, 4);
        COMMIT;
        pkg_mantenimiento.cierre_diario(c_dia, v_enlaces, v_clics);

        v_cursor := pkg_mantenimiento.top_del_dia(c_dia, 1);
        FETCH v_cursor INTO v_codigo, v_url, v_total;
        afirmar(v_codigo = 'tst_top_mucho', 'el primero debe ser el más visitado y llegó ' || v_codigo);
        igual(v_total, 4, 'clics del más visitado');
        FETCH v_cursor INTO v_codigo, v_url, v_total;
        afirmar(v_cursor%NOTFOUND, 'con límite 1 solo debe venir una fila');
        CLOSE v_cursor;
    END top_del_dia_ordena;

    -- ---------------------------------------------------------------- ejecución

    PROCEDURE ejecutar(p_total OUT NUMBER, p_fallidas OUT NUMBER, p_reporte OUT CLOB) IS
        TYPE t_nombres IS TABLE OF VARCHAR2(40);
        v_pruebas  t_nombres := t_nombres(
            'crear_guarda_y_devuelve_id', 'crear_rechaza_codigo_duplicado', 'crear_rechaza_url_invalida',
            'crear_rechaza_expira_antes', 'crear_limite_de_url', 'crear_exige_datos',
            'clic_suma_y_registra', 'clic_no_encontrado', 'clic_expirado_no_suma', 'clic_justo_al_expirar',
            'eliminar_borra_en_cascada', 'eliminar_no_encontrado',
            'importar_lote_valido', 'importar_reutiliza_lote', 'importar_aparta_rechazados',
            'importar_json_invalido', 'importar_lote_vacio', 'importar_se_puede_deshacer',
            'buscar_sin_resultado', 'listar_pagina_en_orden', 'listar_rechaza_parametros', 'contar_cuenta_todo',
            'auditar_sobrevive_al_rollback', 'purga_respeta_retencion', 'purga_por_lotes',
            'purga_rechaza_parametros', 'cierre_consolida', 'cierre_es_repetible', 'cierre_exige_dia',
            'cierre_revierte_si_falla', 'clics_del_dia_suma_todo', 'clics_del_dia_no_encontrado',
            'top_del_dia_ordena');
    BEGIN
        p_total := v_pruebas.COUNT;
        p_fallidas := 0;
        p_reporte := NULL;
        FOR i IN 1 .. v_pruebas.COUNT LOOP
            limpiar;
            BEGIN
                EXECUTE IMMEDIATE 'BEGIN pkg_pruebas.' || v_pruebas(i) || '; END;';
                p_reporte := p_reporte || 'PASA   ' || v_pruebas(i) || CHR(10);
            EXCEPTION
                WHEN OTHERS THEN
                    p_fallidas := p_fallidas + 1;
                    p_reporte := p_reporte || 'FALLA  ' || v_pruebas(i) || ': ' || SQLERRM || CHR(10);
            END;
        END LOOP;
        limpiar;
    END ejecutar;

END pkg_pruebas;
/
