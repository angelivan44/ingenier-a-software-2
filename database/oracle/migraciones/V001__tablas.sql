-- V001: tablas del acortador en Oracle Database.
--
-- Cada sentencia termina con una línea que solo contiene "/", así el mismo
-- archivo se puede ejecutar con sqlplus o con el runner (cmd/migrar).
-- Solo se usan funciones disponibles desde Oracle 19c.

-- Enlaces cortos. La clave es un número interno (IDENTITY) y el código público
-- queda como clave alterna: así los clics referencian 8 bytes y no un texto.
CREATE TABLE enlaces (
    id          NUMBER GENERATED ALWAYS AS IDENTITY,
    codigo      VARCHAR2(30 CHAR)             NOT NULL,
    url         VARCHAR2(2048 CHAR)           NOT NULL,
    clics       NUMBER(19) DEFAULT 0          NOT NULL,
    creado_en   TIMESTAMP(6) WITH TIME ZONE   NOT NULL,
    -- NULL significa que el enlace no vence.
    expira_en   TIMESTAMP(6) WITH TIME ZONE,
    -- SHA-256 en hexadecimal del token para eliminar. NULL en enlaces
    -- importados sin token: Oracle guarda la cadena vacía como NULL.
    token_hash  VARCHAR2(64 CHAR),
    -- Lote de importación masiva que creó el enlace, si vino de uno.
    lote_id     NUMBER,
    CONSTRAINT pk_enlaces        PRIMARY KEY (id),
    CONSTRAINT uq_enlaces_codigo UNIQUE (codigo),
    CONSTRAINT ck_enlaces_codigo CHECK (REGEXP_LIKE(codigo, '^[A-Za-z0-9_-]{3,30}$')),
    CONSTRAINT ck_enlaces_url    CHECK (REGEXP_LIKE(url, '^https?://[^/[:space:]]')),
    CONSTRAINT ck_enlaces_clics  CHECK (clics >= 0),
    CONSTRAINT ck_enlaces_expira CHECK (expira_en IS NULL OR expira_en > creado_en),
    CONSTRAINT ck_enlaces_token  CHECK (token_hash IS NULL OR REGEXP_LIKE(token_hash, '^[0-9a-f]{64}$'))
)
/

-- Un registro por visita. Es la tabla que más crece: solo guarda lo necesario
-- para consolidar las estadísticas del día.
CREATE TABLE clics (
    id           NUMBER GENERATED ALWAYS AS IDENTITY,
    enlace_id    NUMBER                       NOT NULL,
    ocurrido_en  TIMESTAMP(6) WITH TIME ZONE  NOT NULL,
    -- N: pendiente, P: tomado por un cierre en curso, S: ya consolidado.
    consolidado  CHAR(1) DEFAULT 'N'          NOT NULL,
    CONSTRAINT pk_clics             PRIMARY KEY (id),
    CONSTRAINT fk_clics_enlace      FOREIGN KEY (enlace_id) REFERENCES enlaces (id) ON DELETE CASCADE,
    CONSTRAINT ck_clics_consolidado CHECK (consolidado IN ('N', 'P', 'S'))
)
/

-- Clics por enlace y día (UTC), calculados por el cierre diario.
CREATE TABLE estadisticas_diarias (
    enlace_id  NUMBER      NOT NULL,
    dia        DATE        NOT NULL,
    clics      NUMBER(19)  NOT NULL,
    CONSTRAINT pk_estadisticas        PRIMARY KEY (enlace_id, dia),
    CONSTRAINT fk_estadisticas_enlace FOREIGN KEY (enlace_id) REFERENCES enlaces (id) ON DELETE CASCADE,
    CONSTRAINT ck_estadisticas_dia    CHECK (dia = TRUNC(dia)),
    CONSTRAINT ck_estadisticas_clics  CHECK (clics > 0)
)
/

-- Bitácora de las operaciones sensibles o masivas.
CREATE TABLE auditoria (
    id           NUMBER GENERATED ALWAYS AS IDENTITY,
    operacion    VARCHAR2(30 CHAR)   NOT NULL,
    codigo       VARCHAR2(30 CHAR),
    filas        NUMBER DEFAULT 0    NOT NULL,
    detalle      VARCHAR2(1000 CHAR),
    usuario      VARCHAR2(128 CHAR) DEFAULT USER NOT NULL,
    ocurrido_en  TIMESTAMP(6) WITH TIME ZONE DEFAULT SYSTIMESTAMP NOT NULL,
    CONSTRAINT pk_auditoria PRIMARY KEY (id)
)
/

-- Numera los lotes de importación masiva.
CREATE SEQUENCE seq_lotes START WITH 1 INCREMENT BY 1 CACHE 20
/
