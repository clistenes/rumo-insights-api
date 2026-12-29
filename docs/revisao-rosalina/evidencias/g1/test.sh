#!/bin/bash
# Executar a partir de api/ ou passar o caminho para app/src/app como primeiro argumento.
set -euo pipefail
source_dir=$(dirname "$(realpath "$0")")
here=$(mktemp -d)
trap 'rm -f "$here/test.html" "$here/output.html" "$here/chromium.log" && rmdir "$here"' EXIT
app=$(realpath "${1:-../app/src/app}")
docker run --rm --network none --read-only --cap-drop ALL --security-opt no-new-privileges \
  -v "$app:/app/src/app:ro" -v "$source_dir/bundle.cjs:/app/g1.cjs:ro" \
  rumo-app-dev-frontend:latest node /app/g1.cjs > "$here/test.html"
docker run --rm --network none --read-only --user pwuser --tmpfs /tmp:rw,nosuid,nodev,size=160m \
  -e HOME=/tmp --cap-drop ALL --security-opt no-new-privileges -v "$here/test.html:/tmp/g1.html:ro" \
  mcr.microsoft.com/playwright:v1.66.1-noble sh -c 'exec /ms-playwright/chromium_headless_shell-*/chrome-headless-shell-linux64/chrome-headless-shell --no-sandbox --disable-dev-shm-usage --disable-gpu --disable-background-networking --virtual-time-budget=5000 --dump-dom file:///tmp/g1.html' > "$here/output.html" 2>"$here/chromium.log"
python3 - "$here/output.html" <<'PY'
import sys,json,html,re
doc=open(sys.argv[1]).read()
m=re.search(r'<pre id="results">(.*?)</pre>',doc,flags=re.S)
if not m:raise RuntimeError("Saída ausente")
data=json.loads(html.unescape(m[1]))
print(json.dumps(data,ensure_ascii=False,indent=2))
assert 'cases' in data and len(data['cases'])==3
for case in data['cases']:
    assert case['ciclo']=='B' and not case['previaAnterior']
    assert case['relatorioAtual']==('' if case['revisoes']=='0/0' else 'Original B')
    assert len(case['requisicoesInterceptadas'])==2
    assert 'EXCLUSIVO-A' not in json.dumps(case)
PY
