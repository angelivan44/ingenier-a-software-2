-- V002: índices compuestos para las consultas y procesos de mayor volumen.

-- Listado paginado: los más recientes primero. El id desempata dos enlaces
-- creados en el mismo instante, así una página nunca repite ni salta filas.
CREATE INDEX ix_enlaces_listado ON enlaces (creado_en DESC, id DESC)
/

-- Purga de expirados: recorre solo los enlaces con fecha de vencimiento.
CREATE INDEX ix_enlaces_expira ON enlaces (expira_en, id)
/

-- Enlaces de un lote de importación.
CREATE INDEX ix_enlaces_lote ON enlaces (lote_id, id)
/

-- Clave foránea indexada: sin este índice, borrar un enlace bloquea toda la
-- tabla de clics mientras Oracle busca sus hijos.
CREATE INDEX ix_clics_enlace ON clics (enlace_id, ocurrido_en)
/

-- Cierre diario: encuentra los clics pendientes de un día sin leer los ya
-- consolidados, que son la gran mayoría.
CREATE INDEX ix_clics_pendientes ON clics (consolidado, ocurrido_en, enlace_id)
/

CREATE INDEX ix_auditoria_operacion ON auditoria (operacion, ocurrido_en)
/
