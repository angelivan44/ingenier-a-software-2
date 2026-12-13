-- V004: procesos batch y auditoría.
--
-- Estos procedimientos son dueños de su transacción: confirman con COMMIT lo
-- que procesan y deshacen con ROLLBACK lo que falla. Se ejecutan desde un job,
-- no desde una petición web.
CREATE OR REPLACE PACKAGE pkg_mantenimiento AS
    c_lote_maximo  CONSTANT PLS_INTEGER := 10000;

    -- Escribe una fila en la bitácora en una transacción autónoma: queda
    -- registrada aunque la operación que la llama termine en ROLLBACK.
    PROCEDURE auditar(
        p_operacion  IN VARCHAR2,
        p_codigo     IN VARCHAR2,
        p_filas      IN NUMBER,
        p_detalle    IN VARCHAR2
    );

    -- Borra, en lotes de p_tamano_lote, los enlaces que vencieron hace más de
    -- p_dias_retencion días. Confirma cada lote para no retener bloqueos ni
    -- llenar el undo. Lanza -20003 si un parámetro está fuera de rango.
    PROCEDURE purgar_expirados(
        p_ahora           IN  TIMESTAMP WITH TIME ZONE,
        p_dias_retencion  IN  PLS_INTEGER,
        p_tamano_lote     IN  PLS_INTEGER,
        p_eliminados      OUT NUMBER
    );

    -- Consolida en estadisticas_diarias los clics pendientes del día (UTC).
    -- Es todo o nada: si algo falla deshace hasta el SAVEPOINT y lanza -20006.
    -- Se puede repetir: solo toma los clics que llegaron desde el último cierre.
    PROCEDURE cierre_diario(
        p_dia      IN  DATE,
        p_enlaces  OUT NUMBER,
        p_clics    OUT NUMBER
    );

    -- Clics del enlace en ese día (UTC), consolidados o no. Lanza -20002 si el
    -- código no existe.
    FUNCTION clics_del_dia(p_codigo IN VARCHAR2, p_dia IN DATE) RETURN NUMBER;

    -- Los p_limite enlaces con más clics consolidados en el día.
    -- Columnas: codigo, url, clics.
    FUNCTION top_del_dia(p_dia IN DATE, p_limite IN PLS_INTEGER) RETURN SYS_REFCURSOR;
END pkg_mantenimiento;
/

CREATE OR REPLACE PACKAGE BODY pkg_mantenimiento AS

    TYPE t_ids       IS TABLE OF NUMBER;
    TYPE t_cantidad  IS TABLE OF NUMBER;

    PROCEDURE auditar(
        p_operacion  IN VARCHAR2,
        p_codigo     IN VARCHAR2,
        p_filas      IN NUMBER,
        p_detalle    IN VARCHAR2
    ) IS
        PRAGMA AUTONOMOUS_TRANSACTION;
    BEGIN
        INSERT INTO auditoria (operacion, codigo, filas, detalle)
        VALUES (p_operacion, p_codigo, NVL(p_filas, 0), SUBSTR(p_detalle, 1, 1000));
        COMMIT;
    END auditar;

    -- Devuelve el primer instante del día en UTC.
    FUNCTION inicio_del_dia(p_dia IN DATE) RETURN TIMESTAMP WITH TIME ZONE IS
    BEGIN
        RETURN FROM_TZ(CAST(TRUNC(p_dia) AS TIMESTAMP), 'UTC');
    END inicio_del_dia;

    PROCEDURE purgar_expirados(
        p_ahora           IN  TIMESTAMP WITH TIME ZONE,
        p_dias_retencion  IN  PLS_INTEGER,
        p_tamano_lote     IN  PLS_INTEGER,
        p_eliminados      OUT NUMBER
    ) IS
        v_limite  TIMESTAMP WITH TIME ZONE;
        v_ids     t_ids;
        CURSOR c_vencidos IS
            SELECT id FROM enlaces WHERE expira_en <= v_limite;
    BEGIN
        p_eliminados := 0;
        IF p_ahora IS NULL OR p_dias_retencion IS NULL OR p_dias_retencion < 0 THEN
            pkg_errores.lanzar(pkg_errores.c_dato_invalido, 'la retención debe ser de cero días o más');
        END IF;
        IF p_tamano_lote IS NULL OR p_tamano_lote NOT BETWEEN 1 AND c_lote_maximo THEN
            pkg_errores.lanzar(pkg_errores.c_dato_invalido,
                'el tamaño de lote debe estar entre 1 y ' || c_lote_maximo);
        END IF;

        v_limite := p_ahora - NUMTODSINTERVAL(p_dias_retencion, 'DAY');
        OPEN c_vencidos;
        LOOP
            FETCH c_vencidos BULK COLLECT INTO v_ids LIMIT p_tamano_lote;
            EXIT WHEN v_ids.COUNT = 0;

            FORALL i IN 1 .. v_ids.COUNT
                DELETE FROM enlaces WHERE id = v_ids(i);
            p_eliminados := p_eliminados + SQL%ROWCOUNT;
            COMMIT;
        END LOOP;
        CLOSE c_vencidos;

        auditar('PURGAR', NULL, p_eliminados,
            'vencidos antes de ' || TO_CHAR(v_limite, 'YYYY-MM-DD"T"HH24:MI:SSTZH:TZM'));
    EXCEPTION
        WHEN OTHERS THEN
            ROLLBACK;
            IF c_vencidos%ISOPEN THEN
                CLOSE c_vencidos;
            END IF;
            IF pkg_errores.es_de_negocio(SQLCODE) THEN
                RAISE;
            END IF;
            auditar('PURGAR_FALLIDA', NULL, p_eliminados, SQLERRM);
            pkg_errores.lanzar(pkg_errores.c_proceso_fallido,
                'la purga se detuvo tras borrar ' || p_eliminados || ' enlaces: ' || SQLERRM);
    END purgar_expirados;

    PROCEDURE cierre_diario(
        p_dia      IN  DATE,
        p_enlaces  OUT NUMBER,
        p_clics    OUT NUMBER
    ) IS
        v_dia        DATE;
        v_inicio     TIMESTAMP WITH TIME ZONE;
        v_fin        TIMESTAMP WITH TIME ZONE;
        v_ids        t_ids;
        v_cantidad   t_cantidad;
        v_sumados    NUMBER := 0;
    BEGIN
        -- El SAVEPOINT va primero: el manejador de errores vuelve a él, y
        -- Oracle da ORA-01086 si se intenta volver a uno que no se creó.
        SAVEPOINT sp_cierre;
        p_enlaces := 0;
        p_clics := 0;
        IF p_dia IS NULL THEN
            pkg_errores.lanzar(pkg_errores.c_dato_invalido, 'falta el día a cerrar');
        END IF;
        v_dia := TRUNC(p_dia);
        v_inicio := inicio_del_dia(v_dia);
        v_fin := v_inicio + INTERVAL '1' DAY;

        -- 1. Aparta los clics a consolidar. Los que entren después quedan en
        --    'N' y los toma el siguiente cierre: ninguno se cuenta dos veces.
        UPDATE clics SET consolidado = 'P'
         WHERE consolidado = 'N' AND ocurrido_en >= v_inicio AND ocurrido_en < v_fin;
        p_clics := SQL%ROWCOUNT;

        -- 2. Los agrupa por enlace en memoria.
        SELECT enlace_id, COUNT(*)
          BULK COLLECT INTO v_ids, v_cantidad
          FROM clics
         WHERE consolidado = 'P' AND ocurrido_en >= v_inicio AND ocurrido_en < v_fin
         GROUP BY enlace_id;
        p_enlaces := v_ids.COUNT;

        -- 3. Suma cada grupo a la estadística del día en una sola ida al motor.
        FORALL i IN 1 .. v_ids.COUNT
            MERGE INTO estadisticas_diarias e
            USING (SELECT v_ids(i) AS enlace_id, v_cantidad(i) AS clics FROM dual) n
               ON (e.enlace_id = n.enlace_id AND e.dia = v_dia)
             WHEN MATCHED THEN UPDATE SET e.clics = e.clics + n.clics
             WHEN NOT MATCHED THEN INSERT (enlace_id, dia, clics) VALUES (n.enlace_id, v_dia, n.clics);

        FOR i IN 1 .. v_cantidad.COUNT LOOP
            v_sumados := v_sumados + v_cantidad(i);
        END LOOP;
        IF v_sumados <> p_clics THEN
            pkg_errores.lanzar(pkg_errores.c_proceso_fallido,
                'se apartaron ' || p_clics || ' clics pero se sumaron ' || v_sumados);
        END IF;

        -- 4. Marca como consolidados los clics apartados.
        UPDATE clics SET consolidado = 'S'
         WHERE consolidado = 'P' AND ocurrido_en >= v_inicio AND ocurrido_en < v_fin;

        COMMIT;
        auditar('CIERRE_DIARIO', NULL, p_clics,
            TO_CHAR(v_dia, 'YYYY-MM-DD') || ': ' || p_enlaces || ' enlaces');
    EXCEPTION
        WHEN OTHERS THEN
            ROLLBACK TO SAVEPOINT sp_cierre;
            p_enlaces := 0;
            p_clics := 0;
            IF SQLCODE = pkg_errores.c_dato_invalido THEN
                RAISE;
            END IF;
            auditar('CIERRE_FALLIDO', NULL, 0, TO_CHAR(v_dia, 'YYYY-MM-DD') || ': ' || SQLERRM);
            pkg_errores.lanzar(pkg_errores.c_proceso_fallido,
                'no se pudo cerrar el día ' || TO_CHAR(v_dia, 'YYYY-MM-DD') || ': ' || SQLERRM);
    END cierre_diario;

    FUNCTION clics_del_dia(p_codigo IN VARCHAR2, p_dia IN DATE) RETURN NUMBER IS
        v_id            enlaces.id%TYPE;
        v_inicio        TIMESTAMP WITH TIME ZONE := inicio_del_dia(p_dia);
        v_consolidados  NUMBER;
        v_pendientes    NUMBER;
    BEGIN
        BEGIN
            SELECT id INTO v_id FROM enlaces WHERE codigo = p_codigo;
        EXCEPTION
            WHEN NO_DATA_FOUND THEN
                pkg_errores.lanzar(pkg_errores.c_no_encontrado, 'no existe el enlace ' || p_codigo);
        END;

        SELECT NVL(SUM(clics), 0) INTO v_consolidados
          FROM estadisticas_diarias
         WHERE enlace_id = v_id AND dia = TRUNC(p_dia);

        SELECT COUNT(*) INTO v_pendientes
          FROM clics
         WHERE enlace_id = v_id AND consolidado <> 'S'
           AND ocurrido_en >= v_inicio AND ocurrido_en < v_inicio + INTERVAL '1' DAY;

        RETURN v_consolidados + v_pendientes;
    END clics_del_dia;

    FUNCTION top_del_dia(p_dia IN DATE, p_limite IN PLS_INTEGER) RETURN SYS_REFCURSOR IS
        v_cursor  SYS_REFCURSOR;
    BEGIN
        IF p_dia IS NULL OR p_limite IS NULL OR p_limite NOT BETWEEN 1 AND 100 THEN
            pkg_errores.lanzar(pkg_errores.c_dato_invalido, 'el límite debe estar entre 1 y 100');
        END IF;

        OPEN v_cursor FOR
            SELECT e.codigo, e.url, d.clics
              FROM estadisticas_diarias d
              JOIN enlaces e ON e.id = d.enlace_id
             WHERE d.dia = TRUNC(p_dia)
             ORDER BY d.clics DESC, e.codigo
             FETCH FIRST p_limite ROWS ONLY;
        RETURN v_cursor;
    END top_del_dia;

END pkg_mantenimiento;
/
