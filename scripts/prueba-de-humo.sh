#!/usr/bin/env bash
# Prueba de humo del despliegue: recorre el flujo completo contra un servidor
# ya levantado y falla en el primer paso que no responda lo esperado.
#
#   scripts/prueba-de-humo.sh http://localhost:3000
set -euo pipefail

BASE="${1:-http://localhost:3000}"

paso() { printf '%-55s' "$1"; }
bien() { echo "OK"; }
mal() { echo "FALLA: $1"; exit 1; }

paso "El servidor responde en /health"
curl -fsS "$BASE/health" > /dev/null || mal "sin respuesta"
bien

paso "Crea un enlace (201)"
respuesta="$(curl -fsS -X POST "$BASE/api/links" -H 'Content-Type: application/json' \
  -d '{"url":"https://example.com/prueba-de-humo","expires_in_days":1}')" || mal "no se pudo crear"
codigo="$(printf '%s' "$respuesta" | sed -n 's/.*"code":"\([^"]*\)".*/\1/p')"
token="$(printf '%s' "$respuesta" | sed -n 's/.*"delete_token":"\([^"]*\)".*/\1/p')"
[ -n "$codigo" ] && [ -n "$token" ] || mal "respuesta sin código o token: $respuesta"
bien

paso "Redirige al destino (302)"
estado="$(curl -s -o /dev/null -w '%{http_code}' "$BASE/$codigo")"
[ "$estado" = "302" ] || mal "respondió $estado"
bien

paso "La visita quedó contada en Oracle (clicks = 1)"
curl -fsS "$BASE/api/links/$codigo" | grep -q '"clicks":1' || mal "el contador no es 1"
bien

paso "Un código repetido responde 409"
estado="$(curl -s -o /dev/null -w '%{http_code}' -X POST "$BASE/api/links" -H 'Content-Type: application/json' \
  -d "{\"url\":\"https://example.com/otro\",\"alias\":\"$codigo\"}")"
[ "$estado" = "409" ] || mal "respondió $estado"
bien

paso "Elimina el enlace con su token (204)"
estado="$(curl -s -o /dev/null -w '%{http_code}' -X DELETE "$BASE/api/links/$codigo" -H "Authorization: Bearer $token")"
[ "$estado" = "204" ] || mal "respondió $estado"
bien

paso "El enlace eliminado ya no existe (404)"
estado="$(curl -s -o /dev/null -w '%{http_code}' "$BASE/api/links/$codigo")"
[ "$estado" = "404" ] || mal "respondió $estado"
bien

echo "Prueba de humo superada."
