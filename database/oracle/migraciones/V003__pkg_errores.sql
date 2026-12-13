-- V003: catálogo único de errores de negocio.
--
-- La aplicación no interpreta mensajes: solo el número. Cada código tiene su
-- excepción con nombre para capturarla en PL/SQL sin repetir el número.
CREATE OR REPLACE PACKAGE pkg_errores AS
    c_codigo_duplicado  CONSTANT PLS_INTEGER := -20001;
    c_no_encontrado     CONSTANT PLS_INTEGER := -20002;
    c_dato_invalido     CONSTANT PLS_INTEGER := -20003;
    c_expirado          CONSTANT PLS_INTEGER := -20004;
    c_lote_invalido     CONSTANT PLS_INTEGER := -20005;
    c_proceso_fallido   CONSTANT PLS_INTEGER := -20006;

    e_codigo_duplicado  EXCEPTION;
    e_no_encontrado     EXCEPTION;
    e_dato_invalido     EXCEPTION;
    e_expirado          EXCEPTION;
    e_lote_invalido     EXCEPTION;
    e_proceso_fallido   EXCEPTION;

    PRAGMA EXCEPTION_INIT(e_codigo_duplicado, -20001);
    PRAGMA EXCEPTION_INIT(e_no_encontrado,    -20002);
    PRAGMA EXCEPTION_INIT(e_dato_invalido,    -20003);
    PRAGMA EXCEPTION_INIT(e_expirado,         -20004);
    PRAGMA EXCEPTION_INIT(e_lote_invalido,    -20005);
    PRAGMA EXCEPTION_INIT(e_proceso_fallido,  -20006);

    -- Lanza el error de negocio indicado. Es el único lugar que llama a
    -- RAISE_APPLICATION_ERROR.
    PROCEDURE lanzar(p_codigo IN PLS_INTEGER, p_mensaje IN VARCHAR2);

    -- Indica si el número es uno de los errores de negocio del catálogo.
    FUNCTION es_de_negocio(p_sqlcode IN PLS_INTEGER) RETURN BOOLEAN;
END pkg_errores;
/

CREATE OR REPLACE PACKAGE BODY pkg_errores AS

    PROCEDURE lanzar(p_codigo IN PLS_INTEGER, p_mensaje IN VARCHAR2) IS
    BEGIN
        RAISE_APPLICATION_ERROR(p_codigo, p_mensaje);
    END lanzar;

    FUNCTION es_de_negocio(p_sqlcode IN PLS_INTEGER) RETURN BOOLEAN IS
    BEGIN
        RETURN p_sqlcode BETWEEN c_proceso_fallido AND c_codigo_duplicado;
    END es_de_negocio;

END pkg_errores;
/
