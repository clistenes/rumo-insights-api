#!/usr/bin/env bash
set -Eeuo pipefail
cd -- "$(dirname -- "${BASH_SOURCE[0]}")"

fail() { printf 'Erro: %s\n' "$*" >&2; exit 1; }
usage() {
  echo 'Uso: ./deploy-production.sh [--health-only]'
  echo '  Sem opções, publica a API com login OIDC.'
  echo '  --health-only inicia somente /healthz e /readyz para o primeiro teste da infraestrutura.'
}
health_only=false
case "$#" in
  0) ;;
  1) case "$1" in
       --health-only) health_only=true ;;
       -h|--help) usage; exit 0 ;;
       *) usage >&2; exit 2 ;;
     esac ;;
  *) usage >&2; exit 2 ;;
esac

exec 9<deploy-production.sh
flock -n 9 || fail 'Já existe um deploy da API em andamento.'
export RUMO_PROD_NETWORK=${RUMO_PROD_NETWORK:-rumo-insights-prod}
[[ $RUMO_PROD_NETWORK =~ ^[a-zA-Z0-9][a-zA-Z0-9_.-]+$ && $RUMO_PROD_NETWORK != rumo-insights-dev ]] ||
  fail 'Nome de rede de produção inválido.'
origin() {
  [[ ${!1:-} =~ ^https://[a-zA-Z0-9.-]+(:[0-9]+)?$ ]] ||
    fail "Defina $1 como origem HTTPS sem caminho ou barra final."
}
secret() {
  local file=${!1:-}
  [[ $file = /* && -f $file && -s $file ]] ||
    fail "Defina $1 com caminho absoluto para um arquivo não vazio."
}

origin RUMO_FRONTEND_ORIGIN
secret RUMO_API_DATABASE_URL_FILE
compose=(docker compose --env-file /dev/null -p rumo-api-prod -f compose.prod.yml)
if [[ $health_only = false ]]; then
  origin RUMO_API_ORIGIN
  [[ ${RUMO_OIDC_ISSUER:-} == https://* && -n ${RUMO_OIDC_CLIENT_ID:-} ]] ||
    fail 'Configure RUMO_OIDC_ISSUER e RUMO_OIDC_CLIENT_ID.'
  secret RUMO_OIDC_CLIENT_SECRET_FILE
  compose+=(-f compose.oidc.yml)
  if [[ -n ${RUMO_SMTP_ADDRESS:-}${RUMO_SMTP_FROM:-}${RUMO_SMTP_USER:-}${RUMO_SMTP_PASSWORD_FILE:-}${RUMO_SMTP_TLS:-} ]]; then
    secret RUMO_SMTP_PASSWORD_FILE
    compose+=(-f compose.smtp.yml)
  fi
  if [[ -n ${RUMO_PORTABILITY_SIGNING_KEY_FILE:-} ]]; then
    secret RUMO_PORTABILITY_SIGNING_KEY_FILE
    [[ $(stat -Lc %s "$RUMO_PORTABILITY_SIGNING_KEY_FILE") = 32 ]] ||
      fail 'A identidade de portabilidade deve ter 32 bytes binários.'
    compose+=(-f compose.portability.yml)
  fi
else
  printf '%s\n' 'Atenção: modo de verificação, sem login ou rotas de negócio.' >&2
fi

build=false
if [[ -z ${RUMO_API_IMAGE:-} ]]; then
  build=true
  revision=$(git rev-parse --short=12 HEAD 2>/dev/null || date -u +%Y%m%d%H%M%S)
  export RUMO_API_IMAGE="rumo-api:$revision"
elif [[ ${RUMO_API_IMAGE##*/} != *:* || $RUMO_API_IMAGE = *:latest ]]; then
  fail 'Use uma versão explícita ou um digest para RUMO_API_IMAGE.'
fi

"${compose[@]}" config --quiet
[[ $(docker network inspect -f '{{.Internal}}' "$RUMO_PROD_NETWORK" 2>/dev/null) = true ]] ||
  fail 'Rede interna indisponível. Faça primeiro o deploy do banco e confira RUMO_PROD_NETWORK.'
if [[ $build = true ]]; then
  docker build --target production -t "$RUMO_API_IMAGE" .
elif ! docker image inspect "$RUMO_API_IMAGE" >/dev/null 2>&1; then
  docker pull "$RUMO_API_IMAGE"
fi

# Compose mounts local secret files with their original permissions.
# Check them as the image user before replacing a running API.
"${compose[@]}" run --rm --no-deps -T --entrypoint /bin/sh api -ec '
  for file in /run/secrets/*; do
    if [ ! -r "$file" ] || [ ! -s "$file" ]; then
      echo "Segredo vazio ou sem leitura pelo usuário do container: $file" >&2
      exit 1
    fi
  done
'
"${compose[@]}" up -d --no-deps --force-recreate --wait --wait-timeout 180 api
printf 'API saudável em 127.0.0.1:%s com a imagem %s\n' "${RUMO_API_PORT:-8080}" "$RUMO_API_IMAGE"
